package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/app"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/store"
)

func TestServerSurvivesHostileSkills(t *testing.T) {
	t.Setenv("POPCAN_DATA", t.TempDir())
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.EnsureDataDir(cfg); err != nil {
		t.Fatal(err)
	}
	a, err := app.Build(t.Context(), cfg, ":memory:", store.NopLogger(), app.WithScripts(runnertest.New(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	nested := strings.Repeat("(", 500<<10)
	_, _, ps, err := a.Agents.Skills.CheckProblems(t.Context(), scripthost.Files{"index.ts": "export const a = 1", "notes.ts": nested})
	if err != nil || len(ps) != 1 || ps[0].File != "notes.ts" || ps[0].Severity != scripthost.SeverityError {
		t.Fatalf("%+v %v", ps, err)
	}
	if _, err := a.Agents.Skills.Save(t.Context(), "demo", scripthost.Files{"index.ts": nested}, "x", "Token tok_1"); !errors.Is(err, scripthost.ErrCompile) && !errors.Is(err, scripthost.ErrScript) {
		t.Fatal(err)
	}
	if _, err := a.Agents.Skills.Save(t.Context(), "demo", scripthost.Files{"index.ts": `import { fn } from "popcan"; export const one = fn({ why: "One" }, () => 1)`}, "x", "Token tok_1"); err != nil {
		t.Fatalf("a skill after the hostile ones: %v", err)
	}
}
