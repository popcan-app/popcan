package examples_test

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/examples"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
	"github.com/popcan-app/popcan/internal/widgets"
)

func service(t *testing.T) *skills.Service {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := func() time.Time { return time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC) }
	data := agentdata.New(t.TempDir(), now)
	t.Cleanup(func() { _ = data.Close() })
	svc := skills.New(skills.MemoryRepo(now), st.Q, runnertest.New(t), skills.Deps{
		Devices: fake.New(), WebContent: fake.WebContent{}, Data: data, Widgets: widgets.New(st.Q, now),
	}, now)
	wd, _ := os.Getwd()
	if bin := typecheck.Find("", wd); bin != "" {
		svc.SetTypeScript(bin)
	} else if os.Getenv("CI") != "" {
		t.Fatal("no TypeScript compiler in node_modules")
	}
	return svc
}

// Every example compiles without a problem, passes its own tests, which measure it in every frame, and draws from its
// fixture alone in every size it declares. Skills and services have nothing to draw.
func TestEveryExampleCompilesTestsAndDrawsFromItsFixture(t *testing.T) {
	all, err := examples.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 20 {
		t.Errorf("%d examples, at least 20", len(all))
	}
	svc := service(t)
	for _, e := range all {
		t.Run(e.ID, func(t *testing.T) {
			files := scripthost.Files(e.Module())
			meta, fns, problems, err := svc.CheckProblems(t.Context(), files)
			if err == nil && meta.App != "" {
				_, _, problems, err = svc.CheckProblemsFor(t.Context(), strings.ReplaceAll(meta.App, ".", "-"), files)
			}
			if err != nil || len(problems) > 0 {
				t.Fatalf("%v %+v", err, problems)
			}
			run := svc.TestFiles(t.Context(), e.ID, files)
			if run.Error != "" || len(run.Results) == 0 || slices.ContainsFunc(run.Results, func(o scripthost.TestOutcome) bool { return !o.OK }) {
				t.Fatalf("%+v", run)
			}
			if e.Kind == examples.KindSkill || e.Kind == examples.KindService {
				for _, f := range fns {
					if strings.Contains(f.Why, "delete") != slices.Contains(f.Risk, "deletes") {
						t.Errorf("%s says %q with the risk %v", f.Name, f.Why, f.Risk)
					}
				}
				return
			}
			fx, err := skills.ParseFixture(json.RawMessage(e.Files[examples.Fixture]))
			if err != nil {
				t.Fatal(err)
			}
			drawn, err := svc.DrawFixture(t.Context(), e.ID, files, fx)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range drawn.Widgets {
				for _, f := range fns {
					if f.Name == w.Name && len(w.Sizes) != len(f.View.Sizes) {
						t.Errorf("%s drew %d of %d sizes", w.Name, len(w.Sizes), len(f.View.Sizes))
					}
				}
			}
			pages := 0
			for _, f := range fns {
				if f.View != nil && f.View.Kind == scripthost.ViewPage {
					pages++
				}
			}
			if len(drawn.Pages) != min(pages, 4) {
				t.Errorf("drew %d of %d pages", len(drawn.Pages), pages)
			}
			if e.Kind == examples.KindPage && !slices.ContainsFunc(fns, func(f scripthost.FnSpec) bool { return f.View != nil && f.View.Kind == scripthost.ViewPage }) {
				t.Error("a page example has no page")
			}
		})
	}
}

var comments = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`)

// bare is code without comments on one line.
func bare(code string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(comments.ReplaceAllString(code, "")), " "), " )", ")")
}

func TestTheTypesOfTheWalletGuideAreTheRealOnes(t *testing.T) {
	d, err := examples.Doc("wallet")
	if err != nil {
		t.Fatal(err)
	}
	_, types, _ := strings.Cut(d, "## Types of popcan")
	_, types, ok := strings.Cut(types, "```ts\n")
	if !ok {
		t.Fatal("the guide has no types")
	}
	types, _, _ = strings.Cut(types, "```")
	real, n := bare(skills.Declarations), 0
	for line := range strings.SplitSeq(types, "\n") {
		for part := range strings.SplitSeq(bare(line), ";") {
			part = strings.TrimSpace(part)
			if n++; !strings.Contains(real, part) && !strings.Contains(real, strings.TrimSpace(strings.TrimSuffix(part, "}"))) {
				t.Errorf("popcan does not declare %q", part)
			}
		}
	}
	if n < 60 {
		t.Errorf("only %d parts were compared", n)
	}
}
