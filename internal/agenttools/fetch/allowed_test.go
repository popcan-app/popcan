package fetch_test

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

func TestAllowedFollowsTheRulesOfNow(t *testing.T) {
	p := fetch.Policy{Allow: []string{"*"}}
	c := fetch.New(func(context.Context) fetch.Policy { return p })
	if err := c.Allowed(t.Context(), "https://example.com/a"); err != nil {
		t.Fatal(err)
	}
	p.Deny = []string{"example.com"}
	if err := c.Allowed(t.Context(), "https://example.com/a"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatal(err)
	}
}
