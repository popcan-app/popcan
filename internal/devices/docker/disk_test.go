package docker

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

func TestDiskUsage(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, func(c *Config) { c.Self = "popcan-server" })
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dsize", Name: "Size", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	device := f.idOf("ghcr.io/popcan-app/device:16")
	server := f.idOf("ghcr.io/popcan-app/popcan:test")
	agents := f.idOf("ghcr.io/popcan-app/agents:test")
	f.images["ghcr.io/popcan-app/agents:test"] = true
	f.images["example.test/unrelated:1"] = true
	unrelated := f.idOf("example.test/unrelated:1")
	f.containers["popcan-server"] = &fakeContainer{ID: "cserver", Name: "popcan-server", Image: server, Status: "running"}
	f.containers["runner"] = &fakeContainer{ID: "crunner", Name: "runner", Image: agents, Config: containerConfig{Labels: map[string]string{labelRunner: "owner"}}}
	f.imageSize[device] = 2600
	f.imageLayers[device] = []string{"sha256:base", "sha256:android"}
	f.imageHistory[device] = []int64{2000, 500}
	f.imageSize[server] = 650
	f.imageLayers[server] = []string{"sha256:base", "sha256:popcan"}
	f.imageHistory[server] = []int64{100, 0, 500}
	f.imageSize[agents] = 7000
	f.imageLayers[agents] = []string{"sha256:a"}
	f.imageHistory[agents] = []int64{1, 2, 3}
	f.imageSize[unrelated] = 99999
	f.content["popcan-dsize-data"] = map[string]string{"a": "1", "b": "2", "c": "3"}
	f.volumes["popcan-dsize-snap-s1"] = map[string]string{}
	f.content["popcan-dsize-snap-s1"] = map[string]string{"a": "1", "b": "2"}
	for _, v := range []string{"other-vol", "popcan-Bad-data", "popcan--data"} {
		f.volumes[v] = map[string]string{}
		f.content[v] = map[string]string{"x": "1"}
	}
	f.sizeRw["popcan-dsize"] = 4096
	f.sizeRw["popcan-server"] = 1 << 30
	f.volumes["popcan-agent-a1-home"] = map[string]string{labelAgent: "a1"}
	f.content["popcan-agent-a1-home"] = map[string]string{"a": "1", "b": "2"}
	f.volumes["popcan-agent-a2-program"] = map[string]string{}
	f.content["popcan-agent-a2-program"] = map[string]string{"a": "1"}
	f.volumes["labelled-elsewhere"] = map[string]string{labelAgent: "a3"}
	f.content["labelled-elsewhere"] = map[string]string{"a": "1"}
	f.containers["agent"] = &fakeContainer{ID: "cagent", Name: "agent", Image: agents, Config: containerConfig{Labels: map[string]string{labelAgent: "a1"}}}
	f.sizeRw["agent"] = 500
	f.sizeRw["runner"] = 20
	f.volumes["popcan-empty-data"] = map[string]string{}
	f.volumes["popcan-backup-cache"] = map[string]string{labelBackup: "owner"}
	f.content["popcan-backup-cache"] = map[string]string{"a": "1", "b": "2", "c": "3"}
	f.mu.Unlock()

	u, err := p.DiskUsage(ctx, "dsize")
	if err != nil {
		t.Fatal(err)
	}
	want := devices.DiskUsage{
		Devices: []devices.DeviceDisk{{ID: "dsize", Data: 3072, Snapshots: 2048, Containers: 4096}, {ID: "empty"}},
		Agents:  4*1024 + 500 + 20,
		Backups: 3072,
		Images: []devices.ImageDisk{
			{Role: devices.ImageDevice, Bytes: 2600},
			{Role: devices.ImageServer, Bytes: 109},
			{Role: devices.ImageAgents, Bytes: 7000},
		},
	}
	if !reflect.DeepEqual(u, want) {
		t.Fatalf("got %+v\nwant %+v", u, want)
	}
	if !u.Valid() {
		t.Fatal("invalid")
	}
}

func TestDiskUsageUnavailable(t *testing.T) {
	p := provider("/nonexistent/docker.sock", nil)
	if _, err := p.DiskUsage(t.Context(), ""); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatalf("err %v", err)
	}
}

func TestMatchLayers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		layers  []string
		history []historyEntry
		want    []layerSize
		ok      bool
	}{
		{"one entry per layer", []string{"a", "b"}, []historyEntry{{Size: 0}, {Size: 5}}, []layerSize{{"a", 5}, {"b", 0}}, true},
		{"empty layers skipped", []string{"a", "b"}, []historyEntry{{Size: 7}, {Size: 0}, {Size: 5}}, []layerSize{{"a", 5}, {"b", 7}}, true},
		{"cannot map", []string{"a", "b", "c"}, []historyEntry{{Size: 7}, {Size: 0}}, nil, false},
		{"no layers", nil, []historyEntry{{Size: 7}}, nil, false},
		{"negative size", []string{"a"}, []historyEntry{{Size: -1}}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := matchLayers(tc.layers, tc.history)
			if ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%+v %v", got, ok)
			}
		})
	}
}

func TestVolumeOwner(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		snap, ok bool
	}{
		{"popcan-phone-data", "phone", false, true},
		{"popcan-phone-snap-s1", "phone", true, true},
		{"popcan-phone-run", "", false, false},
		{"popcan-Phone-data", "", false, false},
		{"popcan--data", "", false, false},
		{"other-phone-data", "", false, false},
		{"popcan-a-b-data", "", false, false},
		{"popcan-agent-a1-home", "", false, false},
	} {
		id, snap, ok := volumeOwner(tc.name)
		if id != tc.id || snap != tc.snap || ok != tc.ok {
			t.Errorf("%s: %q %v %v", tc.name, id, snap, ok)
		}
	}
}

func TestDiskUsageScalesLayersUpToTheImageSize(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dsize", Name: "Size", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	device := f.idOf("ghcr.io/popcan-app/device:16")
	server := f.idOf("ghcr.io/popcan-app/popcan:test")
	f.imageSize[device] = 3750
	f.imageLayers[device] = []string{"sha256:base", "sha256:android"}
	f.imageHistory[device] = []int64{2000, 500}
	f.imageSize[server] = 300
	f.imageLayers[server] = []string{"sha256:base", "sha256:popcan"}
	f.imageHistory[server] = []int64{100, 2000}
	f.mu.Unlock()
	u, err := p.DiskUsage(ctx, "dsize")
	if err != nil {
		t.Fatal(err)
	}
	want := []devices.ImageDisk{{Role: devices.ImageDevice, Bytes: 3750}, {Role: devices.ImageServer, Bytes: 100}}
	if !reflect.DeepEqual(u.Images, want) {
		t.Fatalf("%+v", u.Images)
	}
}

func TestDiskUsageHasTheShellsImage(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	f.mu.Lock()
	for ref, size := range map[string]int64{agentsRepo + "@sha256:ab": 170, "example.test/popcan-app/agents@sha256:cd": 9000} {
		f.images[ref] = true
		f.imageSize[f.idOf(ref)] = size
	}
	f.mu.Unlock()
	u, err := p.DiskUsage(t.Context(), "")
	if want := []devices.ImageDisk{{Role: devices.ImageAgents, Bytes: 170}}; err != nil || !reflect.DeepEqual(u.Images, want) {
		t.Fatalf("%+v %v", u.Images, err)
	}
}

func TestDiskUsageCountsImagesPastTheCapWhole(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ctx := t.Context()
	f.mu.Lock()
	for i := range maxDiskImages + 3 {
		ref := fmt.Sprintf("example.test/agent%02d:1", i)
		f.images[ref] = true
		id := f.idOf(ref)
		f.images[id] = true
		f.containers[ref] = &fakeContainer{ID: fmt.Sprintf("c%02d", i), Name: fmt.Sprintf("r%02d", i), Image: id, Config: containerConfig{Labels: map[string]string{labelRunner: "owner"}}}
		f.imageSize[id] = 10
		f.imageLayers[id] = []string{"sha256:shared"}
		f.imageHistory[id] = []int64{10}
	}
	f.mu.Unlock()
	u, err := p.DiskUsage(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []devices.ImageDisk{{Role: devices.ImageAgents, Bytes: 10 + 3*10}}; !reflect.DeepEqual(u.Images, want) {
		t.Fatalf("%+v", u.Images)
	}
}

func TestScaleLayers(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []layerSize
		size int64
		want []layerSize
	}{
		{"image size matches", []layerSize{{"a", 5}, {"b", 7}}, 12, []layerSize{{"a", 5}, {"b", 7}}},
		{"image size below layers", []layerSize{{"a", 5}, {"b", 7}}, 10, []layerSize{{"a", 5}, {"b", 7}}},
		{"blobs beside snapshots", []layerSize{{"a", 1}, {"b", 2}}, 10, []layerSize{{"a", 3}, {"b", 7}}},
		{"empty layers stay empty", []layerSize{{"a", 0}, {"b", 4}}, 9, []layerSize{{"a", 0}, {"b", 9}}},
		{"no sized layer", []layerSize{{"a", 0}}, 9, []layerSize{{"a", 0}}},
		{"huge", []layerSize{{"a", 1 << 40}, {"b", 1 << 40}}, 3 << 40, []layerSize{{"a", 3 << 39}, {"b", 3 << 39}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := scaleLayers(slices.Clone(tc.in), tc.size)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%+v", got)
			}
			var sum int64
			for _, l := range got {
				sum += l.size
			}
			var had int64
			for _, l := range tc.in {
				had += l.size
			}
			if had > 0 && sum != max(had, tc.size) {
				t.Fatalf("sum %d", sum)
			}
		})
	}
}
