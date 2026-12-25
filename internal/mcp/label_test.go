package mcp

import (
	"testing"

	"github.com/popcan-app/popcan/internal/auth"
)

func TestAProgramIsCalledByTheNameOfItsToken(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"Claude Code": "Claude Code", "": "MCP client"} {
		if c := CallerFor(auth.Principal{Kind: "token", TokenID: "tok_1", Name: name}); c.Label != want || c.ID != "tok_1" {
			t.Errorf("%q: %+v", name, c)
		}
	}
}
