package runtest

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var image = spec.Image{Source: "docker.io/example/web", Tag: "1", Digest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}

func bench(*testing.T) (Bench, *Fake) {
	var off atomic.Int64
	f := NewFake(func() time.Time { return time.Unix(1_800_000_000, off.Load()) })
	const big = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
	f.Disk(big, 3<<40, 4<<40)
	plug := func(in bool) {
		if in {
			f.Plug(big)
		} else {
			f.Unplug(big)
		}
	}
	return Bench{Runtime: f, Image: image, Advance: func(d time.Duration) { off.Add(int64(d)) }, Seat: big, Plug: plug}, f
}

func TestTheFake(t *testing.T) {
	t.Parallel()
	Run(t, func(t *testing.T) Bench { b, _ := bench(t); return b })
}

func TestTheFakeCanFail(t *testing.T) {
	t.Parallel()
	b, f := bench(t)
	s := run.Slot{Plan: b.Plan("demo", "1"), Placement: 1}
	for _, err := range []error{
		f.Pull(t.Context(), []spec.Image{image}, nil), f.Prepare(t.Context(), s), f.Start(t.Context(), "demo", 1, 0),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	f.Break("demo", "web", true)
	if all, err := f.State(t.Context()); err != nil || len(all) != 1 || all[0].State != run.Failing || all[0].Services[0].State != run.Failing {
		t.Fatalf("%+v %v", all, err)
	}
	f.Away(true)
	if _, err := f.State(t.Context()); !errors.Is(err, run.ErrUnavailable) {
		t.Fatal(err)
	}
	f.Away(false)
	if err := f.Stop(t.Context(), "demo", 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Remove(t.Context(), "demo", 1, false); err != nil || !f.HasData("demo") {
		t.Fatal(err, f.HasData("demo"))
	}
	if err := f.Remove(t.Context(), "demo", 1, true); err != nil || f.HasData("demo") {
		t.Fatal(err, f.HasData("demo"))
	}
}
