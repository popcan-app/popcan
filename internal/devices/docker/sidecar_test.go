package docker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	sidecarTag = "ghcr.io/popcan-app/popcan:test"
	newSidecar = "sha256:sidecar2"
)

func (f *fakeEngine) locked(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

func (f *fakeEngine) retag(ref, id string) {
	f.locked(func() { f.images[ref], f.images[id], f.imageIDs[ref], f.requests = true, true, id, nil })
}

func (f *fakeEngine) touched(name string) bool {
	return slices.ContainsFunc(f.requests, func(r string) bool {
		method, path, _ := strings.Cut(r, " ")
		return method != "GET" && (path == "/containers/"+name || strings.HasPrefix(path, "/containers/"+name+"/"))
	})
}

func outdated(t *testing.T, running bool, mod func(*Config)) (*fakeEngine, *Provider) {
	t.Helper()
	f, hs := startFake(t)
	p := provider(hs.URL, mod)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dold", Name: "Old", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	if !running {
		if err := p.Stop(ctx, "dold"); err != nil {
			t.Fatal(err)
		}
	}
	return f, p
}

func replaced(t *testing.T, f *fakeEngine, p *Provider, was fakeContainer, image string) {
	t.Helper()
	s := f.containers["popcan-dold-sidecar"]
	if s.ID == was.ID || s.Image != image {
		t.Fatal("sidecar kept", s.ID, s.Image)
	}
	hc := s.Config.HostConfig
	if hc.Memory != 256<<20 || hc.MemorySwap != 256<<20 || hc.PidsLimit != 256 || !hc.ReadonlyRootfs || hc.NetworkMode != "container:popcan-dold" {
		t.Fatalf("limits lost: %+v", hc)
	}
	if !slices.Equal(hc.Mounts, was.Config.HostConfig.Mounts) || hc.Mounts[0].Source != "popcan-dold-run" || !slices.Equal(s.Config.Cmd, was.Config.Cmd) || len(s.Archive) != 0 {
		t.Fatal("token volume not reused")
	}
	if slices.ContainsFunc(f.requests, func(r string) bool { return strings.HasPrefix(r, "DELETE /volumes/") }) {
		t.Fatal("a volume was removed")
	}
	if d, err := p.Get(t.Context(), "dold"); err != nil || d.State != devices.Running {
		t.Fatal(d.State, err)
	}
}

func TestRunningDeviceGetsTheNewSidecar(t *testing.T) {
	f, p := outdated(t, true, nil)
	ctx := t.Context()
	if changed, err := p.UpdateSidecar(ctx, "dold"); changed || err != nil {
		t.Fatal("current sidecar replaced", err)
	}
	was := *f.containers["popcan-dold-sidecar"]
	f.retag(sidecarTag, newSidecar)
	if changed, err := p.UpdateSidecar(ctx, "dold"); !changed || err != nil {
		t.Fatal(changed, err)
	}
	replaced(t, f, p, was, newSidecar)
	if f.touched("popcan-dold") {
		t.Fatal("android was touched", f.requests)
	}
	if changed, err := p.UpdateSidecar(ctx, "dold"); changed || err != nil {
		t.Fatal("replaced twice", err)
	}
}

func TestStartReplacesAnOutdatedSidecar(t *testing.T) {
	f, p := outdated(t, false, nil)
	was, android := *f.containers["popcan-dold-sidecar"], f.containers["popcan-dold"].ID
	f.retag(sidecarTag, newSidecar)
	if changed, err := p.UpdateSidecar(t.Context(), "dold"); changed || err != nil {
		t.Fatal("a stopped device was changed", err)
	}
	if err := p.Start(t.Context(), "dold"); err != nil {
		t.Fatal(err)
	}
	replaced(t, f, p, was, newSidecar)
	if f.containers["popcan-dold"].ID != android {
		t.Fatal("android was recreated")
	}
}

func TestSidecarFollowsTheServersOwnImage(t *testing.T) {
	f, hs := startFake(t)
	server := func(image string) {
		f.locked(func() {
			f.images[image], f.images[f.idOf(image)] = true, true
			f.containers["self"] = &fakeContainer{ID: "self", Name: "self", Image: f.idOf(image), Config: containerConfig{Image: image}, Status: "running", IPs: map[string]string{}}
		})
	}
	server("popcan:latest")
	p := provider(hs.URL, func(c *Config) { c.SidecarImage, c.Self = "", "self" })
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dold", Name: "Old", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	f.retag("popcan:latest", newSidecar)
	if changed, err := p.UpdateSidecar(ctx, "dold"); changed || err != nil {
		t.Fatal("a pulled tag the server does not run yet replaced the sidecar", err)
	}
	was := *f.containers["popcan-dold-sidecar"]
	server("popcan:latest")
	f.retag("popcan:latest", "sha256:sidecar3")
	if changed, err := p.UpdateSidecar(ctx, "dold"); !changed || err != nil {
		t.Fatal(changed, err)
	}
	replaced(t, f, p, was, newSidecar)
}

func TestUnavailableSidecarImageKeepsTheOldOne(t *testing.T) {
	image := sidecarTag
	f, p := outdated(t, true, func(c *Config) { c.SidecarImage = image })
	ctx := t.Context()
	was := f.containers["popcan-dold-sidecar"]
	image = "example.test/missing:2"
	if changed, err := p.UpdateSidecar(ctx, "dold"); changed || !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(changed, err)
	}
	if f.containers["popcan-dold-sidecar"] != was || was.Status != "running" {
		t.Fatal("the old sidecar was stopped for an image that cannot be had")
	}
	if err := p.Stop(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	if f.containers["popcan-dold-sidecar"] != was || was.Status != "running" {
		t.Fatal("the device did not start with its old sidecar")
	}
}

func TestUpdateSidecarNeverPullsUnderTheLock(t *testing.T) {
	image := sidecarTag
	f, p := outdated(t, true, func(c *Config) { c.SidecarImage = image })
	image = "example.test/popcan:3"
	f.locked(func() { f.requests = nil })
	if changed, err := p.UpdateSidecar(t.Context(), "dold"); changed || !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(changed, err)
	}
	if slices.Contains(f.requests, "POST /images/create") {
		t.Fatal("pulled while holding the device lock", f.requests)
	}
}

func TestInterruptedReplacementIsFinishedByStart(t *testing.T) {
	f, p := outdated(t, true, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	was := *f.containers["popcan-dold-sidecar"]
	f.retag(sidecarTag, newSidecar)
	f.locked(func() { f.failCreate = "-sidecar" })
	if _, err := p.UpdateSidecar(ctx, "dold"); err == nil {
		t.Fatal("no error")
	}
	if d, err := p.Get(ctx, "dold"); err != nil || d.State != devices.Starting {
		t.Fatal(d.State, err)
	}
	f.locked(func() { f.failCreate = "" })
	if err := p.Start(ctx, "dold"); err != nil {
		t.Fatal(err)
	}
	replaced(t, f, p, was, newSidecar)
	for _, r := range f.requests {
		if r == "POST /containers/popcan-dold/stop" || r == "DELETE /containers/popcan-dold" {
			t.Fatal("android was touched", r)
		}
	}
}

func TestReplacedSidecarLeavesNoOldImage(t *testing.T) {
	f, p := outdated(t, true, nil)
	was := *f.containers["popcan-dold-sidecar"]
	f.retag(sidecarTag, newSidecar)
	if changed, err := p.UpdateSidecar(t.Context(), "dold"); !changed || err != nil {
		t.Fatal(changed, err)
	}
	replaced(t, f, p, was, newSidecar)
	if !slices.Contains(f.requests, "DELETE /images/"+was.Image) {
		t.Fatal("the old sidecar image stayed", f.requests)
	}
	if _, ok := f.image(was.Image); ok {
		t.Fatal("the old sidecar image is still there")
	}
}

func TestRemoveImageSparesImagesInUse(t *testing.T) {
	f, p := outdated(t, false, nil)
	android := f.containers["popcan-dold"].Image
	if err := p.RemoveImage(t.Context(), android); !errors.Is(err, devices.ErrState) {
		t.Fatalf("removed the image of a stopped device: %v", err)
	}
	if _, ok := f.image(android); !ok {
		t.Fatal("image gone")
	}
	if err := p.RemoveImage(t.Context(), "sha256:"+strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	if err := p.RemoveImage(t.Context(), "../x"); !errors.Is(err, devices.ErrInvalid) {
		t.Fatal(err)
	}
}
