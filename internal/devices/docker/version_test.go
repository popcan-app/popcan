package docker

import (
	"maps"
	"slices"
	"testing"
)

func TestNegotiate(t *testing.T) {
	for minimum, want := range map[string]string{
		"":      "/v1.43",
		"1.24":  "/v1.43",
		"1.40":  "/v1.43",
		"1.43":  "/v1.43",
		"1.44":  "/v1.44",
		"1.52":  "/v1.52",
		"2.0":   "/v1.43",
		"1.x":   "/v1.43",
		"1.999": "/v1.43",
		"1":     "/v1.43",
	} {
		if got := negotiate(minimum); got != want {
			t.Errorf("negotiate(%q) = %q, want %q", minimum, got, want)
		}
	}
}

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
