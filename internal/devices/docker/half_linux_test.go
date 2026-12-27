package docker

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

func TestNothingUsesDataThatACopyDidNotFinish(t *testing.T) {
	r := newTrial(t)
	carrying(t, r)
	ctx := t.Context()
	saved, err := r.p.CreateSnapshot(ctx, "phone", "Before", nil)
	if err != nil {
		t.Fatal(err)
	}
	listens, marked := r.f.started, false
	r.f.started = func(c *fakeContainer) {
		if c.Config.Labels[labelRole] == roleCarry {
			_, err := os.Stat(filepath.Join(r.dir, "half-phone.json"))
			marked = err == nil && r.f.volumes["popcan-phone-half"] != nil
		}
		listens(c)
	}
	take := devices.Carry{Job: "sjob_a", Side: devices.Take, Deep: []string{}}
	begin := func() {
		t.Helper()
		marked = false
		if _, err := r.p.StartCarry(ctx, "phone", take); err != nil || !marked {
			t.Fatal("the copy began without its mark", err)
		}
	}
	refused := func(when string) {
		t.Helper()
		mark, err := r.p.Mark(ctx, "phone")
		if err != nil || !mark.Half {
			t.Fatal(when, mark, err)
		}
		_, serr := r.p.CreateSnapshot(ctx, "phone", "Mine", nil)
		_, gerr := r.p.StartCarry(ctx, "phone", devices.Carry{Job: "sjob_b", Side: devices.Give})
		for what, err := range map[string]error{"start": r.p.Start(ctx, "phone"), "trial": r.p.StartOnTrial(ctx, "phone", time.Minute), "copy": serr, "give": gerr} {
			if !errors.Is(err, devices.ErrUnfinished) || r.runs(t) {
				t.Errorf("%s %s: %v", when, what, err)
			}
		}
	}
	whole := func(when string) {
		t.Helper()
		mark, err := r.p.Mark(ctx, "phone")
		if err := errors.Join(err, r.p.Start(ctx, "phone"), r.p.Stop(ctx, "phone")); err != nil || mark.Half || r.f.volumes["popcan-phone-half"] != nil {
			t.Fatal(when, mark, err)
		}
	}

	begin()
	refused("while it is copied")
	if err := r.p.EndCarry(ctx, "phone", "sjob_a"); err != nil {
		t.Fatal(err)
	}
	r.p = r.process()
	refused("after another process began")
	if err := r.p.Whole(ctx, "phone", "sjob_b"); !errors.Is(err, devices.ErrState) {
		t.Fatal("the word of another job", err)
	}
	if err := errors.Join(r.p.Whole(ctx, "phone", "sjob_a"), r.p.Whole(ctx, "phone", "sjob_a")); err != nil {
		t.Fatal(err)
	}
	whole("after it was compared")

	begin()
	if err := errors.Join(r.p.DropCarry(ctx, "phone"), os.RemoveAll(r.dir)); err != nil || r.f.containers["popcan-phone-carry"] != nil {
		t.Fatal(err)
	}
	refused("after the folder was put back to an older state")
	if err := r.p.RestoreSnapshot(ctx, "phone", saved.ID); err != nil {
		t.Fatal(err)
	}
	whole("after a copy came back")
	if err := errors.Join(os.MkdirAll(r.dir, 0o700), os.WriteFile(filepath.Join(r.dir, "half-phone.json"), []byte(`{"job":"sjob_a"}`), 0o600)); err != nil {
		t.Fatal(err)
	}
	whole("after the folder of then came back beside a restored copy")
	if err := os.Remove(filepath.Join(r.dir, "half-phone.json")); err != nil {
		t.Fatal(err)
	}

	delete(r.f.volumes, wholeVolume("phone"))
	if err := os.MkdirAll(filepath.Join(r.dir, "half-phone.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if mark, err := r.p.Mark(ctx, "phone"); mark.Half || !errors.Is(err, devices.ErrUnavailable) || !errors.Is(r.p.Start(ctx, "phone"), devices.ErrUnavailable) {
		t.Fatal("a mark that cannot be read:", mark, err)
	}
	if err := os.Remove(filepath.Join(r.dir, "half-phone.json")); err != nil {
		t.Fatal(err)
	}

	begin()
	if err := r.p.Delete(ctx, "phone"); err != nil || r.f.volumes["popcan-phone-half"] != nil {
		t.Fatal(err, r.f.volumes)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "half-phone.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	made, err := r.p.Create(ctx, devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: testToken})
	if err != nil || made.State != devices.Stopped {
		t.Fatal(err)
	}
	whole("a new phone")
}

func TestAMarkOfTheFolderFromBeforeAFinishedCopyIsOld(t *testing.T) {
	r := newTrial(t)
	carrying(t, r)
	ctx := t.Context()
	if _, err := r.p.StartCarry(ctx, "phone", devices.Carry{Job: "sjob_a", Side: devices.Take, Deep: []string{}}); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(r.dir, "half-phone.json")
	old, err := os.ReadFile(mark)
	if err := errors.Join(err, r.p.EndCarry(ctx, "phone", "sjob_a"), r.p.Used(ctx, "phone", 4)); !errors.Is(err, devices.ErrUnfinished) {
		t.Fatal("half a copy is in use:", err)
	}
	if err := errors.Join(r.p.Whole(ctx, "phone", "sjob_a"), r.p.Used(ctx, "phone", 4), r.p.Used(ctx, "phone", 3), os.WriteFile(mark, old, 0o600)); err != nil {
		t.Fatal(err)
	}
	r.p = r.process()
	if m, err := r.p.Mark(ctx, "phone"); err != nil || m != (devices.Mark{Job: "sjob_a", Number: 4}) {
		t.Fatal(m, err)
	}
	if err := errors.Join(r.p.Start(ctx, "phone"), r.p.Stop(ctx, "phone")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.p.StartCarry(ctx, "phone", devices.Carry{Job: "sjob_b", Side: devices.Take, Deep: []string{}}); err != nil {
		t.Fatal(err)
	}
	if m, err := r.p.Mark(ctx, "phone"); err != nil || m != (devices.Mark{Job: "sjob_b", Half: true}) {
		t.Fatal("a new copy begins:", m, err)
	}
	if err := r.p.Delete(ctx, "phone"); err != nil || r.f.volumes[wholeVolume("phone")] != nil {
		t.Fatal(err, r.f.volumes)
	}
}

func TestAPowerCutBetweenTwoMarksLeavesNoHalfPhone(t *testing.T) {
	r := newTrial(t)
	carrying(t, r)
	ctx := t.Context()
	if _, err := r.p.StartCarry(ctx, "phone", devices.Carry{Job: "sjob_a", Side: devices.Take, Deep: []string{}}); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(r.dir, "half-phone.json")
	old, err := os.ReadFile(mark)
	half := r.f.volumes["popcan-phone-half"]
	if err := errors.Join(err, r.p.EndCarry(ctx, "phone", "sjob_a"), r.p.Whole(ctx, "phone", "sjob_a")); err != nil {
		t.Fatal(err)
	}
	again := func() {
		t.Helper()
		if err := os.WriteFile(mark, old, 0o600); err != nil {
			t.Fatal(err)
		}
		r.f.volumes["popcan-phone-half"] = half
	}
	gone := func(when string) {
		t.Helper()
		if _, err := os.Stat(mark); !errors.Is(err, os.ErrNotExist) || r.f.volumes["popcan-phone-half"] != nil {
			t.Fatal(when, "an old mark stays:", err)
		}
	}
	again()
	if err := r.p.Whole(ctx, "phone", "sjob_a"); err != nil {
		t.Fatal(err)
	}
	gone("whole")
	again()
	if err := r.p.Used(ctx, "phone", 4); err != nil {
		t.Fatal(err)
	}
	gone("used")
}
