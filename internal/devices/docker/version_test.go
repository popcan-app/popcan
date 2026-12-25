package docker

import (
	"maps"
	"slices"
	"testing"
)

func TestEngineSpeaksTheDaemonsMinimumWhenNewer(t *testing.T) {
	for minimum, want := range map[string]string{"1.40": "v1.43", "1.44": "v1.44"} {
		f, hs := startFake(t)
		f.minAPI = minimum
		p := provider(hs.URL, nil)
		if _, err := p.List(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := p.List(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		got := slices.Collect(maps.Keys(f.versions))
		f.mu.Unlock()
		if len(got) != 1 || got[0] != want {
			t.Errorf("daemon minimum %s: requests used %v, want only %s", minimum, got, want)
		}
	}
}
