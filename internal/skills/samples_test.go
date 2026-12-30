package skills_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestEverySampleChecksAndPassesItsTests(t *testing.T) {
	t.Parallel()
	all, err := skills.Samples()
	if err != nil || all["print-to-paperless"] == nil {
		t.Fatal(err, all)
	}
	e := newEnv(t)
	wd, _ := os.Getwd()
	if tsc := typecheck.Find("", wd); tsc != "" {
		e.svc.SetTypeScript(tsc)
	}
	for slug, files := range all {
		_, fns, ps, err := e.svc.CheckProblemsFor(t.Context(), slug, files)
		if err != nil || len(ps) > 0 {
			t.Fatal(slug, err, ps)
		}
		run := e.svc.TestFiles(t.Context(), slug, files)
		if run.Error != "" || len(run.Results) == 0 {
			t.Fatalf("%s: %+v", slug, run)
		}
		for _, r := range run.Results {
			if !r.OK {
				t.Errorf("%s: %+v", slug, r)
			}
		}
		for _, f := range fns {
			deletes := strings.Contains(f.Why, "delete")
			if deletes != slices.Contains(f.Risk, "deletes") {
				t.Errorf("%s: %s says %q with the risk %v", slug, f.Name, f.Why, f.Risk)
			}
		}
	}
}
