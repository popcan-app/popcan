package docker

import (
	"errors"
	"reflect"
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
	f.mu.Unlock()

	u, err := p.DiskUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := devices.DiskUsage{
		Devices: []devices.DeviceDisk{{ID: "dsize", Data: 3072, Snapshots: 2048, Containers: 4096}},
		Images: []devices.ImageDisk{
			{Role: devices.ImageDevice, Bytes: 2500},
			{Role: devices.ImageServer, Bytes: 100},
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
	if _, err := p.DiskUsage(t.Context()); !errors.Is(err, devices.ErrUnavailable) {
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
	} {
		id, snap, ok := volumeOwner(tc.name)
		if id != tc.id || snap != tc.snap || ok != tc.ok {
			t.Errorf("%s: %q %v %v", tc.name, id, snap, ok)
		}
	}
}
