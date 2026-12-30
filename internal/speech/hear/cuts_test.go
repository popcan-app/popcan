package hear

import (
	"encoding/json"
	"slices"
	"testing"

	wire "github.com/popcan-app/contracts/speech"
)

func TestTheCutsAreThoseOfTheContract(t *testing.T) {
	var file wire.CutFile
	if err := json.Unmarshal(wire.Cuts(), &file); err != nil || len(file.Cuts) == 0 {
		t.Fatal(len(file.Cuts), err)
	}
	for _, c := range file.Cuts {
		for _, step := range []int{FrameSamples, 77, 1600} {
			e := Endpointer{EndMs: c.EndMs, MaxMs: c.MaxMs}
			var sound []int16
			var got [][]int16
			started := 0
			for _, p := range c.Sound {
				if p.Kind == "reset" {
					e.Reset()
				}
				for part := range slices.Chunk(p.PCM(), step) {
					r := e.Push(part)
					if r.Started {
						started++
					}
					got = append(got, r.Ended...)
				}
				sound = append(sound, p.PCM()...)
			}
			var want [][]int16
			for _, p := range c.Phrases {
				if p.Kept {
					want = append(want, sound[p.From:p.To])
				}
			}
			if !slices.EqualFunc(got, want, slices.Equal) {
				t.Errorf("%s in steps of %d: %d phrases, not %d", c.Name, step, len(got), len(want))
			}
			if (e.Speaking() != nil) != (c.Open != nil) {
				t.Errorf("%s in steps of %d: a phrase is open: %v", c.Name, step, e.Speaking() != nil)
			}
		}
	}
}
