package runs_test

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestARunKeepsTheVersionOfItsApp(t *testing.T) {
	t.Parallel()
	svc, _ := newService(t, runs.Config{AppVersion: func(_ context.Context, skill string) string {
		if skill == "demo" {
			return "5.2 (52)"
		}
		return ""
	}})
	for _, c := range []struct {
		ref, version string
		draft        bool
	}{{"demo#ok", "5.2 (52)", false}, {"demo#fail", "5.2 (52)", true}, {"weather#ok", "", false}} {
		r, err := svc.Submit(t.Context(), runs.Request{Ref: c.ref, Caller: skills.Caller{Kind: "owner"}, Draft: c.draft})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Wait(t.Context(), r.ID, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		if r, err = svc.Get(t.Context(), r.ID); err != nil || r.AppVersion != c.version || r.Draft != c.draft {
			t.Errorf("%s: %q draft %v, %v", c.ref, r.AppVersion, r.Draft, err)
		}
	}
}
