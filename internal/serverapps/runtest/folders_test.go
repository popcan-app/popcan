package runtest

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestACopyIsSwappedInAndBack(t *testing.T) {
	t.Parallel()
	ctx, f := t.Context(), NewFake(time.Now)
	i := spec.Image{Source: "docker.io/example/web", Tag: "1", Digest: "sha256:0a"}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	do(f.Pull(ctx, []spec.Image{i}, nil))
	do(f.Prepare(ctx, run.Slot{Plan: Bench{Image: i}.Plan("demo", "1"), Placement: 1}))
	f.Write("demo", "old")
	s, err := f.Save(ctx, "demo", 1, run.Vault{}, nil)
	do(err)
	f.Write("demo", "new")
	do(f.Bring(ctx, "demo", 1, "j", run.Vault{Snapshot: s.Snapshot}, nil))
	do(f.Start(ctx, "demo", 1, 0))
	if err := f.Swap(ctx, "demo", 1, "j", false); !errors.Is(err, run.ErrState) {
		t.Fatalf("an app that runs: %v", err)
	}
	do(f.Stop(ctx, "demo", 1))
	for _, back := range []bool{false, false, true, true, false} {
		do(f.Swap(ctx, "demo", 1, "j", back))
		if want := map[bool]string{false: "old", true: "new"}[back]; f.Text("demo") != want {
			t.Fatalf("%q, want %q", f.Text("demo"), want)
		}
	}
	do(f.DropBeside(ctx, "demo", 1, "j"))
	if len(f.Beside()) != 0 || f.Text("demo") != "old" {
		t.Fatal(f.Beside(), f.Text("demo"))
	}
}
