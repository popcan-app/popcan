package serverappstest

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheFakes(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	d, i := &Digests{}, spec.Image{Source: "docker.io/example/web", Tag: "1"}
	a, _ := d.Digest(ctx, i)
	b, _ := d.Digest(ctx, i)
	d.Move(i)
	c, _ := d.Digest(ctx, i)
	if len(a) != len("sha256:")+64 || a != b || a == c {
		t.Fatal(a, b, c)
	}
	d.Away(true)
	if _, err := d.Digest(ctx, i); !errors.Is(err, serverapps.ErrUnavailable) {
		t.Fatal(err)
	}
	f := &Files{}
	if _, err := f.Get(ctx, "notes", ""); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
	one, _ := f.Put(ctx, "notes", serverapps.ServerAppFiles{Compose: "1"}, serverapps.By{})
	_, _ = f.Put(ctx, "notes", serverapps.ServerAppFiles{Compose: "2"}, serverapps.By{})
	old, err := f.Get(ctx, "notes", one)
	last, err2 := f.Get(ctx, "notes", "")
	if old.Compose != "1" || last.Compose != "2" || err != nil || err2 != nil || len(f.Apps()) != 1 {
		t.Fatal(old, last, err, err2)
	}
	if _, err := (Runtimes{}).Apps(ctx, ""); !errors.Is(err, serverapps.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestACopyIsMadeOnceAndBroughtBack(t *testing.T) {
	t.Parallel()
	c, rt, ctx, i := &Copier{}, runtest.NewFake(time.Now), t.Context(), spec.Image{Source: "docker.io/example/web", Tag: "1", Digest: "sha256:0a"}
	if err := errors.Join(rt.Pull(ctx, []spec.Image{i}, nil), rt.Prepare(ctx, run.Slot{Plan: runtest.Bench{Image: i}.Plan("demo", "1"), Placement: 1})); err != nil {
		t.Fatal(err)
	}
	rt.Write("demo", "old")
	o := serverapps.CopyOrder{ID: "c1", App: "demo", Placement: 1, Plan: "h1", Mode: serverapps.CopyCold, Days: 7}
	for range 2 {
		if got, err := c.Save(ctx, rt, o, nil); err != nil || got.ID != "c1" || got.Until == 0 {
			t.Fatal(got, err)
		}
	}
	if l, err := c.List(ctx, "demo"); err != nil || len(l.Copies) != 1 {
		t.Fatal(l, err)
	}
	if err := c.Bring(ctx, rt, "demo", 1, "j", "c1", nil); err != nil || len(rt.Beside()) != 1 {
		t.Fatal(err, rt.Beside())
	}
	if err := c.Delete(ctx, "other", "c1"); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
	if err := errors.Join(c.Delete(ctx, "demo", "c1"), c.Forget(ctx, "demo")); err != nil {
		t.Fatal(err)
	}
}
