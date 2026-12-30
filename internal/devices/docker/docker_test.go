package docker

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/devicestest"
)

const testToken = "pcs_docker_test_token_abcdefghijklmnopqrstuv"

func provider(hs string, mod func(*Config)) *Provider {
	return New(func(context.Context) Config {
		c := Config{Socket: hs, Image: "ghcr.io/popcan-app/device:16", SidecarImage: "ghcr.io/popcan-app/popcan:test", ProcDevices: "testdata/proc-devices", Proc: "testdata/noswap"}
		if mod != nil {
			mod(&c)
		}
		return c
	}, nil)
}

func TestConformanceAgainstFakeEngine(t *testing.T) {
	devicestest.Run(t, func(t *testing.T) devices.Provider {
		_, hs := startFake(t)
		return provider(hs.URL, nil)
	})
}

func TestContainerSpec(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ctx := t.Context()
	spec := devices.Spec{ID: "dspec", Name: "Spec", Kind: devices.Phone, SidecarToken: testToken, Resources: devices.Resources{CPUMillis: 4000, MemoryMiB: 4096}, Identity: map[string]string{"model": "Pixel Test", "brand": "example"}}
	if _, err := p.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	a := f.containers["popcan-dspec"]
	s := f.containers["popcan-dspec-sidecar"]
	hc := a.Config.HostConfig
	if !slices.Equal(hc.CapDrop, []string{"ALL"}) || !slices.Contains(hc.CapAdd, "SYS_ADMIN") || slices.Contains(hc.CapAdd, "SYS_MODULE") || slices.Contains(hc.CapAdd, "SYS_TIME") {
		t.Fatal("android caps", hc.CapAdd)
	}
	if !slices.Contains(hc.DeviceCgroupRules, "c 511:* rwm") || !slices.Contains(hc.DeviceCgroupRules, "b 7:* rwm") || hc.CgroupnsMode != "private" {
		t.Fatal(hc.DeviceCgroupRules)
	}
	if a.Config.StopTimeout != 30 || s.Config.StopTimeout != 0 {
		t.Fatal("stop timeouts", a.Config.StopTimeout, s.Config.StopTimeout)
	}
	if hc.NanoCpus != 4e9 || hc.Memory != 4096<<20 || hc.MemorySwap != hc.Memory {
		t.Fatal(hc.NanoCpus, hc.Memory)
	}
	if !slices.Equal(a.Config.Env, []string{"POPCAN_BRAND=example", "POPCAN_MODEL=Pixel Test"}) {
		t.Fatal(a.Config.Env)
	}
	if a.IPs["popcan-devices"] == "" || !f.networks["popcan-devices"] || !f.internal["popcan-devices"] {
		t.Fatal("android not on the internal management network")
	}
	if a.IPs["popcan-uplink"] == "" || f.internal["popcan-uplink"] {
		t.Fatal("android not on the routable uplink")
	}
	sh := s.Config.HostConfig
	if s.Config.User != "0:0" || !sh.ReadonlyRootfs || !slices.Equal(sh.CapDrop, []string{"ALL"}) || len(sh.CapAdd) != 0 || sh.NetworkMode != "container:popcan-dspec" || sh.PidsLimit == 0 || sh.Memory == 0 || sh.Tmpfs["/tmp"] == "" {
		t.Fatalf("sidecar host config %+v", sh)
	}
	for _, l := range []*logConfig{hc.LogConfig, sh.LogConfig} {
		if l == nil || l.Type != "json-file" || l.Config["max-size"] != "512k" || l.Config["max-file"] != "2" {
			t.Fatalf("log not capped: %+v", l)
		}
	}
	files := untar(t, s.Archive["/run/popcan"])
	h := files["token"]
	if h == nil || h.Mode != 0o400 || h.Uid != 0 || h.Linkname != testToken {
		t.Fatal("token archive")
	}
	for _, c := range f.containers {
		for _, field := range append(append(slices.Clone(c.Config.Env), c.Config.Cmd...), labelsOf(c)...) {
			if strings.Contains(field, testToken) {
				t.Fatalf("token leaked into %s", c.Name)
			}
		}
	}
	if err := p.Start(ctx, "dspec"); err != nil {
		t.Fatal(err)
	}
	d, _ := p.Get(ctx, "dspec")
	if d.State != devices.Running || !strings.HasPrefix(d.Endpoint, "http://"+a.IPs["popcan-devices"]+":") || !strings.HasSuffix(d.Endpoint, ":7300") {
		t.Fatalf("%+v", d)
	}
}

func TestInternalNetworkHasNoDNSOnPodman(t *testing.T) {
	for _, podman := range []bool{false, true} {
		f, hs := startFake(t)
		f.podman = podman
		spec := devices.Spec{ID: "ddns", Name: "DNS", Kind: devices.Phone, SidecarToken: testToken}
		if _, err := provider(hs.URL, nil).Create(t.Context(), spec); err != nil {
			t.Fatal(podman, err)
		}
		if !f.internal["popcan-devices"] || f.dns["popcan-devices"] == podman {
			t.Fatal("podman", podman, "internal", f.internal["popcan-devices"], "dns", f.dns["popcan-devices"])
		}
		if f.internal["popcan-uplink"] || !f.dns["popcan-uplink"] {
			t.Fatal("uplink", podman, f.internal["popcan-uplink"], f.dns["popcan-uplink"])
		}
	}
}

func TestUplinkJoinsOlderDevicesAndSingleNetworkMode(t *testing.T) {
	f, hs := startFake(t)
	ctx := t.Context()
	single := provider(hs.URL, func(c *Config) { c.Network, c.Uplink = "popcan-flat", "popcan-flat" })
	spec := devices.Spec{ID: "dflat", Name: "Flat", Kind: devices.Phone, SidecarToken: testToken}
	if _, err := single.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	a := f.containers["popcan-dflat"]
	if len(a.IPs) != 1 || f.internal["popcan-flat"] {
		t.Fatalf("single network mode: %v internal=%v", a.IPs, f.internal["popcan-flat"])
	}
	if err := single.Start(ctx, "dflat"); err != nil {
		t.Fatal(err)
	}
	if err := single.Stop(ctx, "dflat"); err != nil {
		t.Fatal(err)
	}
	split := provider(hs.URL, func(c *Config) { c.Network = "popcan-flat" })
	if err := split.Start(ctx, "dflat"); err != nil {
		t.Fatal(err)
	}
	if a.IPs["popcan-uplink"] == "" || a.IPs["popcan-flat"] == "" {
		t.Fatalf("older device not joined to the uplink: %v", a.IPs)
	}
	d, _ := split.Get(ctx, "dflat")
	if !strings.HasPrefix(d.Endpoint, "http://"+a.IPs["popcan-flat"]+":") {
		t.Fatalf("endpoint %s", d.Endpoint)
	}
}

func TestStartRaisesOlderSidecarLimits(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dold", Name: "Old", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	hc := &f.containers["popcan-dold-sidecar"].Config.HostConfig
	if hc.Memory != 256<<20 || hc.PidsLimit != 256 {
		t.Fatal("limits of a new sidecar", hc.Memory, hc.PidsLimit)
	}
	hc.Memory, hc.MemorySwap, hc.PidsLimit = 128<<20, 128<<20, 64
	if err := p.Start(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	if hc.Memory != 256<<20 || hc.MemorySwap != 256<<20 || hc.PidsLimit != 256 {
		t.Fatal("limits after the start", hc.Memory, hc.MemorySwap, hc.PidsLimit)
	}
}

func TestThePhoneMayHaveManyThreads(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dold", Name: "Old", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	hc := &f.containers["popcan-dold"].Config.HostConfig
	if hc.PidsLimit != 8192 {
		t.Fatal("a new phone", hc.PidsLimit)
	}
	memory := hc.Memory
	for _, running := range []bool{false, true} {
		hc.PidsLimit = 2048
		if err := p.Start(ctx, "dold"); err != nil {
			t.Fatal(err)
		}
		if hc.PidsLimit != 8192 || hc.Memory != memory {
			t.Fatal("a phone from before, running:", running, hc.PidsLimit, hc.Memory)
		}
	}
}

func TestStartRevivesOnlyTheSidecar(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dhalf", Name: "Half", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "dhalf"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.containers["popcan-dhalf-sidecar"].Status = "exited"
	f.requests = nil
	f.mu.Unlock()
	if d, err := p.Get(ctx, "dhalf"); err != nil || d.State != devices.Starting {
		t.Fatal(d.State, err)
	}
	if err := p.Start(ctx, "dhalf"); err != nil {
		t.Fatal(err)
	}
	if d, _ := p.Get(ctx, "dhalf"); d.State != devices.Running {
		t.Fatal(d.State)
	}
	if slices.ContainsFunc(f.requests, func(r string) bool {
		return strings.HasSuffix(r, "popcan-dhalf/stop") || strings.HasSuffix(r, "popcan-dhalf/restart")
	}) {
		t.Fatal("android was restarted", f.requests)
	}
}

func labelsOf(c *fakeContainer) []string {
	out := []string{}
	for k, v := range c.Config.Labels {
		out = append(out, k+"="+v)
	}
	return out
}

func TestAStartDuringTheStopSaysSo(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dstop", Name: "Stop", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"popcan-dstop", "popcan-dstop-sidecar"} {
		f.stopping = name
		if err := p.Start(ctx, "dstop"); !errors.Is(err, devices.ErrState) {
			t.Fatal(name, err)
		}
	}
	f.stopping = ""
	if err := p.Start(ctx, "dstop"); err != nil {
		t.Fatal(err)
	}
}

func TestDMAHeapFallback(t *testing.T) {
	f, hs := startFake(t)
	f.failDMAHeap = true
	p := provider(hs.URL, nil)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dheap", Name: "Heap", Kind: devices.Tablet, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "dheap"); err != nil {
		t.Fatal(err)
	}
	a := f.containers["popcan-dheap"]
	if a.Config.Labels[labelDMAHeap] != "off" || slices.ContainsFunc(a.Config.HostConfig.Devices, func(d deviceMapping) bool { return strings.Contains(d.PathOnHost, "dma_heap") }) {
		t.Fatal("dma_heap not dropped")
	}
	if len(untar(t, f.containers["popcan-dheap-sidecar"].Archive["/run/popcan"])) != 0 {
		t.Fatal("recreated sidecar should reuse the token volume, not get a new archive")
	}
	if d, _ := p.Get(ctx, "dheap"); d.State != devices.Running || d.Kind != devices.Tablet {
		t.Fatalf("%+v", d)
	}
}

func TestDMAHeapFallbackOnCreate(t *testing.T) {
	f, hs := startFake(t)
	f.failDMAHeapCreate = true
	p := provider(hs.URL, nil)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dheapc", Name: "HeapCreate", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	a := f.containers["popcan-dheapc"]
	if a.Config.Labels[labelDMAHeap] != "off" || slices.ContainsFunc(a.Config.HostConfig.Devices, func(d deviceMapping) bool { return strings.Contains(d.PathOnHost, "dma_heap") }) {
		t.Fatal("dma_heap not dropped at create")
	}
	if err := p.Start(ctx, "dheapc"); err != nil {
		t.Fatal(err)
	}
	if d, _ := p.Get(ctx, "dheapc"); d.State != devices.Running {
		t.Fatalf("%+v", d)
	}
}

func TestDevicesTrustTheirCA(t *testing.T) {
	f, hs := startFake(t)
	ca := "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"
	p := provider(hs.URL, func(c *Config) {
		c.CA = func(_ context.Context, id string) []byte {
			if id == "dold" {
				return nil
			}
			return []byte(ca)
		}
	})
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dca", Name: "CA", Kind: devices.Phone, SidecarToken: testToken, Identity: map[string]string{"model": "M"}}); err != nil {
		t.Fatal(err)
	}
	a := f.containers["popcan-dca"]
	if !slices.Equal(a.Config.Env, []string{"POPCAN_MODEL=M", "POPCAN_CA_CERTS=" + ca}) || a.Config.Labels[labelCA] != caSum([]byte(ca)) {
		t.Fatal("new device without its CA", a.Config.Env)
	}
	id := a.ID
	if err := p.Start(ctx, "dca"); err != nil {
		t.Fatal(err)
	}
	if f.containers["popcan-dca"].ID != id {
		t.Fatal("a device that trusts its CA was recreated")
	}

	if _, err := p.Create(ctx, devices.Spec{ID: "dold", Name: "Old", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	old := f.containers["popcan-dold"]
	if len(old.Config.Env) != 0 {
		t.Fatal(old.Config.Env)
	}
	rotated := strings.Replace(ca, "AAAA", "BBBB", 1)
	p2 := provider(hs.URL, func(c *Config) {
		c.Image = "ghcr.io/popcan-app/device:17"
		c.CA = func(context.Context, string) []byte { return []byte(rotated) }
	})
	if err := p2.Start(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	now := f.containers["popcan-dold"]
	if now.ID == old.ID || !slices.Contains(now.Config.Env, "POPCAN_CA_CERTS="+rotated) || now.Config.Image != old.Config.Image {
		t.Fatal("an older device is not recreated on its own image with its CA", now.Config.Env, now.Config.Image)
	}
	if d, _ := p2.Get(ctx, "dold"); d.State != devices.Running {
		t.Fatalf("%+v", d)
	}
	if len(untar(t, now.Archive["/run/popcan"])) != 0 {
		t.Fatal("the recreated device must keep its token volume")
	}

	if err := p2.Stop(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	ran := now.Image
	f.retag(now.Config.Image, "sha256:moved")
	p3 := provider(hs.URL, func(c *Config) {
		c.CA = func(context.Context, string) []byte { return []byte(ca) }
	})
	if err := p3.Start(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	if moved := f.containers["popcan-dold"]; moved.Image != ran || moved.Config.Image != ran {
		t.Fatal("a moved tag changed the image of a device recreated for its CA", moved.Image, moved.Config.Image)
	}
}

func TestStartFollowsTheBinderMajor(t *testing.T) {
	f, hs := startFake(t)
	ctx := t.Context()
	before := provider(hs.URL, nil)
	if _, err := before.Create(ctx, devices.Spec{ID: "dbind", Name: "Bind", Kind: devices.Phone, SidecarToken: testToken, Identity: map[string]string{"model": "M"}}); err != nil {
		t.Fatal(err)
	}
	old := f.containers["popcan-dbind"]
	f.retag(old.Config.Image, "sha256:moved")

	gone := provider(hs.URL, func(c *Config) { c.ProcDevices = "testdata/missing" })
	if err := gone.Start(ctx, "dbind"); !errors.Is(err, devices.ErrHost) || !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal("started without binder", err)
	}
	if f.containers["popcan-dbind"] != old || f.containers["popcan-dbind-sidecar"] == nil {
		t.Fatal("a host without binder lost the containers")
	}

	proc := filepath.Join(t.TempDir(), "devices")
	if err := os.WriteFile(proc, []byte("Character devices:\n234 binder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	after := provider(hs.URL, func(c *Config) { c.ProcDevices = proc })
	if err := after.Start(ctx, "dbind"); err != nil {
		t.Fatal(err)
	}
	now := f.containers["popcan-dbind"]
	rules := now.Config.HostConfig.DeviceCgroupRules
	if !slices.Contains(rules, "c 234:* rwm") || slices.Contains(rules, "c 511:* rwm") {
		t.Fatal("the container keeps the binder major of an earlier boot", rules)
	}
	if now.Image != old.Image || !slices.Equal(now.Config.Env, old.Config.Env) || f.volumes["popcan-dbind-data"] == nil || f.volumes["popcan-dbind-run"] == nil {
		t.Fatal("the recreated device lost its image, identity or volumes")
	}
	if d, _ := after.Get(ctx, "dbind"); d.State != devices.Running {
		t.Fatalf("%+v", d)
	}

	if err := after.Stop(ctx, "dbind"); err != nil {
		t.Fatal(err)
	}
	if err := after.Start(ctx, "dbind"); err != nil {
		t.Fatal(err)
	}
	if f.containers["popcan-dbind"].ID != now.ID {
		t.Fatal("recreated although the binder major is the same")
	}

	if err := after.Stop(ctx, "dbind"); err != nil {
		t.Fatal(err)
	}
	delete(now.Config.Labels, "app.popcan.binder")
	if err := after.Start(ctx, "dbind"); err != nil {
		t.Fatal(err)
	}
	if c := f.containers["popcan-dbind"]; c.ID == now.ID || c.Config.Labels["app.popcan.binder"] != "234" {
		t.Fatal("a device from before the label is not recreated once")
	}
}

func TestARunningPhoneOfAnotherBootIsStale(t *testing.T) {
	f, hs := startFake(t)
	ctx := t.Context()
	p := provider(hs.URL, nil)
	if _, err := p.Create(ctx, devices.Spec{ID: "dstale", Name: "Stale", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(t.TempDir(), "devices")
	if err := os.WriteFile(proc, []byte("Character devices:\n234 binder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	moved := provider(hs.URL, func(c *Config) { c.ProcDevices = proc })
	gone := provider(hs.URL, func(c *Config) { c.ProcDevices = "testdata/missing" })
	check := func(name string, p *Provider, want bool) {
		t.Helper()
		if got, err := p.Stale(ctx, "dstale"); got != want || err != nil {
			t.Fatalf("%s: stale %v %v, want %v", name, got, err, want)
		}
	}
	check("stopped", moved, false)
	if err := p.Start(ctx, "dstale"); err != nil {
		t.Fatal(err)
	}
	check("same number", p, false)
	check("another number", moved, true)
	if stale, err := gone.Stale(ctx, "dstale"); stale || !errors.Is(err, devices.ErrHost) {
		t.Fatal("a host without binder", stale, err)
	}

	c := f.containers["popcan-dstale"]
	delete(c.Config.Labels, "app.popcan.binder")
	check("an older server's phone with the right rule", p, false)
	check("an older server's phone with a wrong rule", moved, true)
	c.Config.HostConfig.DeviceCgroupRules = nil
	check("an older server's phone on an engine that names no rules", p, true)

	if err := moved.Stop(ctx, "dstale"); err != nil {
		t.Fatal(err)
	}
	if err := moved.Start(ctx, "dstale"); err != nil {
		t.Fatal(err)
	}
	check("started again", moved, false)
	if _, err := p.Stale(ctx, "none"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestFailures(t *testing.T) {
	f, hs := startFake(t)
	ctx := t.Context()
	noBinder := provider(hs.URL, func(c *Config) { c.ProcDevices = "testdata/missing" })
	if _, err := noBinder.Create(ctx, devices.Spec{ID: "dnob", Name: "x", Kind: devices.Phone, SidecarToken: testToken}); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(err)
	}
	if len(f.volumes) != 0 || len(f.containers) != 0 {
		t.Fatal("failed create left objects", f.volumes, f.containers)
	}
	badImage := provider(hs.URL, func(c *Config) { c.Image = "ghcr.io/popcan-app/missing:16" })
	if _, err := badImage.Create(ctx, devices.Spec{ID: "dimg", Name: "x", Kind: devices.Phone, SidecarToken: testToken}); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(err)
	}
	noSidecar := provider(hs.URL, func(c *Config) { c.SidecarImage = "" })
	if _, err := noSidecar.Create(ctx, devices.Spec{ID: "dside", Name: "x", Kind: devices.Phone, SidecarToken: testToken}); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(err)
	}
	down := provider("http://127.0.0.1:1", nil)
	if _, err := down.List(ctx); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(err)
	}
	p := provider(hs.URL, nil)
	if _, err := p.Create(ctx, devices.Spec{ID: "dcopy", Name: "x", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	f.copyStatus = 1
	if _, err := p.CreateSnapshot(ctx, "dcopy", "broken", nil); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(err)
	}
	if s, _ := p.ListSnapshots(ctx, "dcopy"); len(s) != 0 {
		t.Fatal("failed snapshot left a volume")
	}
	if f.containers["popcan-dcopy-copy"] != nil {
		t.Fatal("helper left behind")
	}
}

func TestSnapshotCopiesData(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dsnap", Name: "x", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	f.content["popcan-dsnap-data"]["app"] = "v1"
	s, err := p.CreateSnapshot(ctx, "dsnap", "v1", nil)
	if err != nil {
		t.Fatal(err)
	}
	helper := slices.ContainsFunc(f.requests, func(r string) bool { return r == "POST /containers/popcan-dsnap-copy/start" })
	if !helper {
		t.Fatal("no helper container")
	}
	cc := f.created[len(f.created)-1]
	if cc.Labels[labelRole] != roleHelper || cc.HostConfig.LogConfig == nil || cc.HostConfig.LogConfig.Type != "none" {
		t.Fatalf("helper log %+v", cc.HostConfig.LogConfig)
	}
	f.content["popcan-dsnap-data"] = map[string]string{"app": "v2", "junk": "x"}
	if err := p.RestoreSnapshot(ctx, "dsnap", s.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.content["popcan-dsnap-data"]; len(got) != 1 || got["app"] != "v1" {
		t.Fatal(got)
	}
}

func TestImageUpdateAndUsage(t *testing.T) {
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	ctx := t.Context()
	d, err := p.Create(ctx, devices.Spec{ID: "dimg", Name: "Img", Kind: devices.Phone, SidecarToken: testToken})
	if err != nil {
		t.Fatal(err)
	}
	old := d.ImageID
	f.mu.Lock()
	f.published["ghcr.io/popcan-app/device:16"] = "sha256:new"
	f.mu.Unlock()
	if ch, err := p.PullImage(ctx, "dimg", nil); err != nil || !ch.Changed || ch.From != old || ch.To != "sha256:new" {
		t.Fatalf("pull: %+v %v", ch, err)
	}
	if got, _ := p.Get(ctx, "dimg"); got.ImageID != old {
		t.Fatal("a pull changed the container")
	}
	for _, tc := range []struct {
		name    string
		ref     string
		wantTo  string
		changed bool
		wantErr error
	}{
		{"recreates on the image that is here", "", "sha256:new", true, nil},
		{"same image again", "", "sha256:new", false, nil},
		{"rolls back by id", old, old, true, nil},
		{"hostile ref", "../../containers/x", "", false, devices.ErrInvalid},
		{"missing image", "example.test/missing:1", "", false, devices.ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.mu.Lock()
			f.requests = nil
			f.mu.Unlock()
			ch, err := p.UpdateImage(ctx, "dimg", tc.ref)
			f.mu.Lock()
			if slices.Contains(f.requests, "POST /images/create") {
				t.Error("a stopped phone waits for a download")
			}
			f.mu.Unlock()
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err %v", err)
				}
				return
			}
			if err != nil || ch.To != tc.wantTo || ch.Changed != tc.changed {
				t.Fatalf("%+v %v", ch, err)
			}
			got, _ := p.Get(ctx, "dimg")
			if got.ImageID != tc.wantTo {
				t.Fatalf("container image %s", got.ImageID)
			}
		})
	}
	f.mu.Lock()
	f.content["popcan-dimg-data"]["a"] = "x"
	f.mu.Unlock()
	if n, err := p.DataUsage(ctx, "dimg"); err != nil || n != 1024 {
		t.Fatal(n, err)
	}
	f.mu.Lock()
	f.dfMissing = true
	f.mu.Unlock()
	if _, err := p.DataUsage(ctx, "dimg"); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(err)
	}
}

func FuzzDecodeEvent(f *testing.F) {
	f.Add([]byte(`{"Action":"start","Actor":{"Attributes":{"app.popcan.device":"d1","app.popcan.role":"sidecar"}}}`))
	f.Add([]byte(`{"Action":"die","Actor":{"Attributes":{"app.popcan.device":"../x","app.popcan.role":"android"}}}`))
	f.Fuzz(func(t *testing.T, line []byte) {
		ev, ok := decodeEvent(line)
		if ok && !devices.ValidID(ev.DeviceID) {
			t.Fatal("invalid id passed")
		}
	})
}

func TestBootArgsKeepTheCompositorAtThirtyFrames(t *testing.T) {
	for _, k := range []devices.Kind{devices.Phone, devices.Tablet} {
		if !slices.Contains(bootArgs(k), "androidboot.redroid_fps=30") {
			t.Errorf("%v: %v", k, bootArgs(k))
		}
	}
}

func TestAFailedCreateKeepsDataThatWasThere(t *testing.T) {
	f, hs := startFake(t)
	ctx := t.Context()
	spec := devices.Spec{ID: "dback", Name: "x", Kind: devices.Phone, SidecarToken: testToken}
	if _, err := provider(hs.URL, nil).Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	f.locked(func() {
		clear(f.containers)
		f.content["popcan-dback-data"] = map[string]string{"app": "data"}
	})
	noBinder := provider(hs.URL, func(c *Config) { c.ProcDevices = "testdata/missing" })
	if _, err := noBinder.Create(ctx, spec); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(err)
	}
	if f.content["popcan-dback-data"]["app"] != "data" || f.volumes["popcan-dback-data"] == nil {
		t.Fatal("the phone's data is gone", f.volumes)
	}
}

func TestADeletionThatWasCutOffIsFinished(t *testing.T) {
	f, hs := startFake(t)
	ctx := t.Context()
	p := provider(hs.URL, nil)
	if _, err := p.Create(ctx, devices.Spec{ID: "dcut", Name: "x", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateSnapshot(ctx, "dcut", "Mine", nil); err != nil {
		t.Fatal(err)
	}
	f.locked(func() { clear(f.containers) })
	if err := p.Delete(ctx, "dcut"); err != nil {
		t.Fatal(err)
	}
	if len(f.volumes) != 0 {
		t.Fatal("left behind:", f.volumes)
	}
	if err := p.Delete(ctx, "dcut"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestNewContainersOnTheOldVolumeKeepTheNameOfTheData(t *testing.T) {
	f, hs := startFake(t)
	ctx := t.Context()
	p := provider(hs.URL, nil)
	spec := devices.Spec{ID: "dname", Name: "x", Kind: devices.Phone, SidecarToken: testToken}
	name := func() string {
		t.Helper()
		if _, err := p.Create(ctx, spec); err != nil {
			t.Fatal(err)
		}
		id, err := p.DataID(ctx, spec.ID)
		if err != nil || id == "" {
			t.Fatalf("%q %v", id, err)
		}
		f.locked(func() { clear(f.containers) })
		return id
	}
	first := name()
	if name() != first {
		t.Fatal("the same volume has another name")
	}
	f.locked(func() { delete(f.volumes, "popcan-dname-data") })
	if id, err := p.DataID(ctx, spec.ID); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("a volume that is gone: %q %v", id, err)
	}
	second := name()
	if second == first {
		t.Fatal("a new volume has the old name")
	}
	spec.DataID = first
	if _, err := p.Create(ctx, spec); !errors.Is(err, devices.ErrExists) {
		t.Fatal("made around other data:", err)
	}
	if id, err := p.DataID(ctx, spec.ID); err != nil || id != second {
		t.Fatalf("the other data is gone: %q %v", id, err)
	}
	f.locked(func() { delete(f.volumes, "popcan-dname-data") })
	for range 2 {
		if name() != first {
			t.Fatal("data from elsewhere has another name")
		}
	}
}

func TestTheTokenIsWrittenOnlyToAStoppedSidecar(t *testing.T) {
	f, p := outdated(t, true, nil)
	ctx := t.Context()
	other := strings.Repeat("o", len(testToken))
	written := func() bool {
		return bytes.Contains(f.containers["popcan-dold-sidecar"].Archive["/run/popcan"], []byte(other))
	}
	if err := p.WriteToken(ctx, "dold", other); err != nil || written() {
		t.Fatal("written under a running sidecar", err)
	}
	if err := p.Stop(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	if err := p.WriteToken(ctx, "dold", other); err != nil || !written() {
		t.Fatal("not written", err)
	}
	f.locked(func() { delete(f.containers, "popcan-dold-sidecar") })
	if err := p.WriteToken(ctx, "dold", other); err != nil {
		t.Fatal("a missing sidecar", err)
	}
}
