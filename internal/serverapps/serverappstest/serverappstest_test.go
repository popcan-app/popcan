package serverappstest

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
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
	one, _ := f.Put(ctx, nil, "notes", serverapps.ServerAppFiles{Compose: "1"}, serverapps.By{})
	_, _ = f.Put(ctx, nil, "notes", serverapps.ServerAppFiles{Compose: "2"}, serverapps.By{})
	old, err := f.Get(ctx, "notes", one)
	last, err2 := f.Get(ctx, "notes", "")
	if old.Compose != "1" || last.Compose != "2" || err != nil || err2 != nil || len(f.Apps()) != 1 {
		t.Fatal(old, last, err, err2)
	}
	if _, err := (Runtimes{}).Apps(ctx, ""); !errors.Is(err, serverapps.ErrUnavailable) {
		t.Fatal(err)
	}
}
