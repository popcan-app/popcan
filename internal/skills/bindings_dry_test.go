package skills_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestDryRunKeepsWidgetsAsTheyAre(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	if _, err := e.svc.Save(ctx, "demo", scripthost.Files{"index.ts": v1}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "demo")
	if _, err := e.svc.Call(ctx, agent, "demo#widget", nil, skills.Hooks{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.widgets.Get(ctx, "demo"); err == nil {
		t.Fatal("a dry run defined a widget")
	}
	if _, err := e.svc.Call(ctx, agent, "demo#badWidget", nil, skills.Hooks{DryRun: true}); !errors.Is(err, scripthost.ErrScript) {
		t.Fatal("a dry run let a bad widget through", err)
	}
	if _, err := e.svc.Call(ctx, agent, "demo#widget", nil, skills.Hooks{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.widgets.Get(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
}
