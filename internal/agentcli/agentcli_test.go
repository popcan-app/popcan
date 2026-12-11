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
