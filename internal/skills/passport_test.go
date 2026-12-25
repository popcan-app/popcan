package skills_test

import (
	"context"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAPassportSaysWhatTheServerKnowsOfTheApp(t *testing.T) {
	t.Parallel()
	e := newEnvWith(t, func(d *skills.Deps) {
		d.AppFacts = func(_ context.Context, slug, pkg string) skills.AppFacts {
			if slug != "com-greenleaf-shop" || pkg != "com.greenleaf.shop" {
				return skills.AppFacts{}
			}
			return skills.AppFacts{Version: "5.2 (52)", Undecrypted: []string{"pay.greenleaf.example"}, Databases: []string{"orders.db"}}
		}
	})
	src := `import { fn } from "popcan"
export const meta = { name: "Shop", app: "com.greenleaf.shop" }
export const sync = fn({ why: "Sync" }, () => 1)`
	if _, err := e.svc.Save(t.Context(), "com-greenleaf-shop", scripthost.Files{"index.ts": src}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		text, err := e.svc.WorkspaceRead(t.Context(), builtin, "apps/com.greenleaf.shop/AGENTS.md", false)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	text := read()
	for _, want := range []string{"App version installed: 5.2 (52).", "read their data from the screen: pay.greenleaf.example.", "(appdata_query): orders.db."} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "Last good run") {
		t.Error("a skill that never ran had a good run")
	}
	for id, p := range map[string]db.InsertRunParams{
		"run_1": {Status: "done", QueuedAt: 1766000000, FinishedAt: 1766000060, AppVersion: "5.1 (51)"},
		"run_2": {Status: "done", QueuedAt: 1766100000, FinishedAt: 1766100060, Draft: 1},
		"run_3": {Status: "failed", QueuedAt: 1766200000, FinishedAt: 1766200060},
	} {
		p.ID, p.Skill, p.Ref, p.CallerKind, p.Steps, p.Logs = id, "com-greenleaf-shop", "com-greenleaf-shop#sync", "task", "[]", "[]"
		if err := e.q.InsertRun(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	if text = read(); !strings.Contains(text, "Last good run: 2025-12-17 19:34 UTC with version 5.1 (51) of the app.") {
		t.Error(text)
	}
}
