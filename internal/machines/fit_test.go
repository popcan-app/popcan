package machines_test

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestFit(t *testing.T) {
	t.Parallel()
	good := wire.Facts{Arch: "arm64", Binder: "binder", Memory: 8 << 30, MemoryFree: 4 << 30, Disk: 100 << 30, DiskFree: 50 << 30}
	with := func(f func(*wire.Facts)) wire.Facts {
		g := good
		f(&g)
		return g
	}
	for name, c := range map[string]struct {
		facts wire.Facts
		state machines.State
		speed int64
		here  bool
		want  []machines.ProblemCode
		hard  bool
	}{
		"good":            {facts: good, state: machines.Works, speed: 100_000_000},
		"away":            {facts: good, state: machines.Away, want: []machines.ProblemCode{machines.ProblemAway}, hard: true},
		"outdated":        {facts: good, state: machines.Outdated, want: []machines.ProblemCode{machines.ProblemOutdated}, hard: true},
		"updating":        {facts: good, state: machines.Updating, want: []machines.ProblemCode{machines.ProblemOutdated}, hard: true},
		"leaving":         {facts: good, state: machines.Leaving, want: []machines.ProblemCode{machines.ProblemLeaving}, hard: true},
		"processor":       {facts: with(func(f *wire.Facts) { f.Arch = "riscv64" }), state: machines.Works, want: []machines.ProblemCode{machines.ProblemProcessor}, hard: true},
		"no binder":       {facts: with(func(f *wire.Facts) { f.Binder = "" }), state: machines.Works, want: []machines.ProblemCode{machines.ProblemBinder}, hard: true},
		"small":           {facts: with(func(f *wire.Facts) { f.Memory, f.MemoryFree = 1<<30, 1<<29 }), state: machines.Works, want: []machines.ProblemCode{machines.ProblemMemory}, hard: true},
		"memory is tight": {facts: with(func(f *wire.Facts) { f.MemoryFree = 1 << 29 }), state: machines.Works, want: []machines.ProblemCode{machines.ProblemMemory}},
		"full":            {facts: with(func(f *wire.Facts) { f.DiskFree = 1 << 30 }), state: machines.Works, want: []machines.ProblemCode{machines.ProblemDisk}, hard: true},
		"it is there":     {facts: with(func(f *wire.Facts) { f.DiskFree, f.MemoryFree = 1<<30, 1<<29 }), state: machines.Works, here: true},
		"a slow line":     {facts: good, state: machines.Works, speed: 1_000_000, want: []machines.ProblemCode{machines.ProblemLine}},
	} {
		var got []machines.ProblemCode
		hard := false
		for _, p := range machines.Fit(c.facts, c.state, c.speed, c.here) {
			got, hard = append(got, p.Code), hard || p.Hard
		}
		if !slices.Equal(got, c.want) || hard != c.hard {
			t.Errorf("%s: %v, hard %v", name, got, hard)
		}
	}
}
