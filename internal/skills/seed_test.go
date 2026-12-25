package skills_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

const exampleSlug = "com-greenleaf-example"

func exampleFiles(t *testing.T) scripthost.Files {
	t.Helper()
	seeds, err := skills.SeedFiles()
	if err != nil {
		t.Fatal(err)
	}
	return seeds[exampleSlug]
}

func TestTheAppExampleFollowsTheGuide(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	_, _, ps, err := e.svc.CheckProblemsFor(t.Context(), exampleSlug, exampleFiles(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) > 0 {
		t.Fatalf("%+v", ps)
	}
}

func TestTheAppExampleFallsBackToTheScreen(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	files := exampleFiles(t)
	files["fixtures/traffic.json"] = strings.Replace(files["fixtures/traffic.json"], "/v2/promos", "/v2/points", 1)
	files["promos.ts"] = strings.Replace(files["promos.ts"], "{ since }", "{ since, timeoutMs: 50 }", 1)
	files["promos.test.ts"] = strings.Replace(files["promos.test.ts"], `toBe("app")`, `toBe("screen")`, 1)
	if _, err := e.svc.Save(t.Context(), exampleSlug, files, "Another endpoint", "Owner"); err != nil {
		t.Fatal(err)
	}
	run, err := e.svc.Test(t.Context(), exampleSlug)
	if err != nil || run.Error != "" || len(run.Results) == 0 {
		t.Fatal(err, run)
	}
	for _, r := range run.Results {
		if !r.OK {
			out, _ := json.Marshal(r)
			t.Error(string(out))
		}
	}
}
