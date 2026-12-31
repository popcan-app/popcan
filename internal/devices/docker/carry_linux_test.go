package docker

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
)

// carrying makes the containers of a copy listen as the real ones do.
func carrying(t *testing.T, r *trialRig) {
	t.Helper()
	r.f.started = func(c *fakeContainer) {
		if c.Config.Labels[labelRole] != roleCarry {
			return
		}
		l, err := net.Listen("unix", filepath.Join(c.Config.HostConfig.Mounts[1].Source, carrySocket))
		if err != nil {
			t.Error(err)
			return
		}
		t.Cleanup(func() { _ = l.Close() })
	}
}

func TestOneSideOfACopyOfThePhone(t *testing.T) {
	r := newTrial(t)
	carrying(t, r)
	ctx := t.Context()
	give := devices.Carry{Job: "sjob_a", Side: devices.Give, Deep: []string{"data", "system"}}
	take := devices.Carry{Job: "sjob_a", Side: devices.Take, Deep: give.Deep}
	if err := r.p.Start(ctx, "phone"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.p.StartCarry(ctx, "phone", take); !errors.Is(err, devices.ErrState) {
		t.Fatal("data under a phone that runs is written over", err)
	}
	dial, err := r.p.StartCarry(ctx, "phone", give)
	if err != nil || !r.runs(t) {
		t.Fatal(err)
	}
	if n, err := dial(ctx); err != nil {
		t.Fatal(err)
	} else {
		_ = n.Close()
	}
	c := r.f.containers["popcan-phone-carry"]
	hc := c.Config.HostConfig
	if hc.NetworkMode != "none" || !slices.Equal(hc.CapDrop, []string{"ALL"}) || !slices.Equal(hc.CapAdd, carry.GiveRights) || !hc.ReadonlyRootfs || !hc.Mounts[0].ReadOnly || hc.Mounts[0].Source != "popcan-phone-data" || len(hc.Mounts) != 2 {
		t.Fatalf("%+v", hc)
	}
	if want := []string{"sidecar", "carry", "give", "-most", "26h0m0s", "-socket", "/carry/run/carry.sock", "--", "data", "system"}; !slices.Equal(c.Config.Cmd, want) {
		t.Fatal(c.Config.Cmd)
	}
	if _, err := r.p.StartCarry(ctx, "phone", give); err != nil || r.f.containers["popcan-phone-carry"].ID != c.ID {
		t.Fatal("the same side again is another container", err)
	}
	if err := errors.Join(r.p.EndCarry(ctx, "phone", "sjob_b"), r.p.Stop(ctx, "phone")); err != nil || r.f.containers["popcan-phone-carry"] == nil {
		t.Fatal("the end of another job", err)
	}

	take.Job = "sjob_b"
	if _, err := r.p.StartCarry(ctx, "phone", take); err != nil {
		t.Fatal(err)
	}
	c = r.f.containers["popcan-phone-carry"]
	if hc = c.Config.HostConfig; hc.Mounts[0].ReadOnly || !slices.Equal(hc.CapAdd, carry.TakeRights) || c.Config.Labels[labelCarry] != "sjob_b" {
		t.Fatalf("%+v", hc)
	}
	if err := r.p.StartOnTrial(ctx, "phone", time.Minute); !errors.Is(err, devices.ErrUnfinished) || r.runs(t) {
		t.Fatal("the phone starts while its data is written over", err)
	}
	if err := errors.Join(r.p.Whole(ctx, "phone", "sjob_b"), r.p.StartOnTrial(ctx, "phone", time.Minute)); err != nil || r.f.containers["popcan-phone-carry"] != nil {
		t.Fatal("something still writes into data that is whole", err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "carry-phone")); !os.IsNotExist(err) {
		t.Fatal("the folder of the socket stays", err)
	}
	if err := errors.Join(r.p.EndCarry(ctx, "phone", "sjob_b"), r.p.EndCarry(ctx, "nobody", "sjob_b")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.p.StartCarry(ctx, "phone", give); err != nil {
		t.Fatal(err)
	}
	if err := r.p.Delete(ctx, "phone"); err != nil || len(r.f.containers) != 0 {
		t.Fatal(err, len(r.f.containers))
	}
	if _, err := r.p.StartCarry(ctx, "phone", take); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal("a copy into nothing", err)
	}
}

func TestACopyOfThePhoneIsSlowedDownBeforeItsMemoryEnds(t *testing.T) {
	r := newTrial(t)
	carrying(t, r)
	r.f.podman = true
	started, soft := r.f.started, ""
	r.f.started = func(c *fakeContainer) {
		if c.Config.Labels[labelRole] == roleCarry {
			soft = c.Soft
		}
		started(c)
	}
	for _, side := range []devices.Side{devices.Give, devices.Take} {
		soft = ""
		if _, err := r.process().StartCarry(t.Context(), "phone", devices.Carry{Job: "sjob_a", Side: side}); err != nil {
			t.Fatal(err)
		}
		if hard := r.f.containers["popcan-phone-carry"].Config.HostConfig.Memory; hard != 512<<20 || soft != "357913941" {
			t.Errorf("%s: %d, from %q on slower", side, hard, soft)
		}
	}
}

func TestNoLinkOfAContainerIsFollowed(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", real)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	at := filepath.Join(dir, carrySocket)
	if err := os.Symlink(real, at); err != nil {
		t.Fatal(err)
	}
	if _, err := openSocket(t.Context(), dir, carrySocket); err == nil {
		t.Fatal("a link led out of the folder")
	}
	if err := errors.Join(os.Remove(at), os.WriteFile(at, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if _, err := openSocket(t.Context(), dir, carrySocket); !errors.Is(err, errSocket) {
		t.Fatal(err)
	}
}

func TestWhatACopyLeavesKeepsNoPhoneFromStarting(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root removes everything")
	}
	r := newTrial(t)
	carrying(t, r)
	if _, err := r.p.StartCarry(t.Context(), "phone", devices.Carry{Job: "sjob_a", Side: devices.Take}); err != nil {
		t.Fatal(err)
	}
	closed := filepath.Join(r.dir, "carry-phone", "closed")
	if err := errors.Join(os.MkdirAll(filepath.Join(closed, "in"), 0o700), os.Chmod(closed, 0)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
	if err := errors.Join(r.p.Whole(t.Context(), "phone", "sjob_a"), r.p.Start(t.Context(), "phone")); err != nil || r.f.containers["popcan-phone-carry"] != nil {
		t.Fatal(err)
	}
	if err := r.p.Delete(t.Context(), "phone"); err != nil {
		t.Fatal(err)
	}
}
