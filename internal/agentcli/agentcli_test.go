package agentcli_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
)

func TestRegistryFind(t *testing.T) {
	r := agentcli.Registry{fake.New()}
	if a, ok := r.Find(fake.ID); !ok || a.Info().ID != fake.ID {
		t.Fatal(a, ok)
	}
	if _, ok := r.Find("other"); ok {
		t.Fatal("found")
	}
}

func TestHosts(t *testing.T) {
	h := agentcli.Hosts{"example.com", ".example.org"}
	for host, want := range map[string]bool{
		"example.com": true, "EXAMPLE.com.": true, "a.example.com": false, "example.com.evil.test": false, "badexample.com": false,
		"a.example.org": true, "a.b.example.org": true, "example.org": false, ".example.org": false, "badexample.org": false, "": false, "203.0.113.1": false,
	} {
		if got := h.Allow(host); got != want {
			t.Errorf("%q: %v", host, got)
		}
	}
	if !agentcli.Hosts(nil).Allow("any.example") {
		t.Error("no list means any host")
	}
}
