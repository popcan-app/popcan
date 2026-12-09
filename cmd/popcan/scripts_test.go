package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/app"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "scripts" {
		if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func TestServerSurvivesHostileSkills(t *testing.T) {
	t.Setenv("POPCAN_DATA", t.TempDir())
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.EnsureDataDir(cfg); err != nil {
		t.Fatal(err)
	}
	a, err := app.Build(t.Context(), cfg, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	nested := strings.Repeat("(", 500<<10)
	_, _, ps, err := a.Agents.Skills.CheckProblems(t.Context(), scripthost.Files{"index.ts": "export const a = 1", "notes.ts": nested})
	if err != nil || len(ps) != 1 || ps[0].File != "notes.ts" || ps[0].Severity != scripthost.SeverityError {
		t.Fatalf("%+v %v", ps, err)
	}
	if _, err := a.Agents.Skills.Save(t.Context(), "demo", scripthost.Files{"index.ts": nested}, "x", "Token tok_1"); !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatal(err)
	}
}
