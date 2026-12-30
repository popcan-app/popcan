package publicpage_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

const confetti = "module.exports = () => \"a lot of paper\""

func (e env) problems(t *testing.T, src string) []skills.CodeProblem {
	t.Helper()
	return e.edit(t, "public/party/index.tsx", src).Problems
}

func says(ps []skills.CodeProblem, severity, text string) bool {
	return slices.ContainsFunc(ps, func(p skills.CodeProblem) bool {
		return p.Severity == severity && strings.Contains(p.Message, text)
	})
}

func TestAPageIsBuiltWithThePackagesItPins(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.react.packages = map[string]string{"canvas-confetti": confetti}
	if ps := e.problems(t, publicpage.Countdown); len(ps) != 0 {
		t.Fatalf("problems %+v", ps)
	}
	if want := (npmget.Pins{"react": publicpage.React, "react-dom": publicpage.React, "canvas-confetti": "1.9.3"}); !maps.Equal(e.react.pins, want) {
		t.Fatalf("pins %v", e.react.pins)
	}
	if res := e.apply(t); !res.Applied {
		t.Fatalf("%+v", res)
	}
	p, err := e.pages.Get(t.Context(), "party")
	if err != nil {
		t.Fatal(err)
	}
	head, code, _ := strings.Cut(p.Browser, "\n*/\n")
	if !strings.Contains(head, "canvas-confetti@1.9.3") || !strings.Contains(code, "a lot of paper") || strings.Contains(p.Server, "import confetti") {
		t.Fatalf("notice %q", head)
	}
	if !slices.Contains(p.Packages, "canvas-confetti@1.9.3") {
		t.Fatalf("packages %v", p.Packages)
	}
}

func TestPackagesOfAPageAreRefusedAsThoseOfWidgets(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	pinned := func(pins string) string {
		return strings.Replace(publicpage.Countdown, `{ "canvas-confetti": "1.9.3" }`, pins, 1)
	}
	for name, c := range map[string]struct{ src, says string }{
		"a range":             {pinned(`{ "canvas-confetti": "^1.9.3" }`), "one exact version"},
		"an address":          {pinned(`{ "canvas-confetti": "https://example.com/x.tgz" }`), "one exact version"},
		"a module of Node":    {pinned(`{ "canvas-confetti": "1.9.3", fs: "1.0.0" }`), "module of Node or Bun"},
		"a name of Popcan":    {pinned(`{ "canvas-confetti": "1.9.3", "popcan/x": "1.0.0" }`), "not a package of the registry"},
		"another React":       {pinned(`{ "canvas-confetti": "1.9.3", react: "18.0.0" }`), "comes with every page"},
		"no pin":              {pinned(`{}`), "the packages in meta.packages"},
		"one of the registry": {publicpage.Countdown, "canvas-confetti has an install script"},
	} {
		e.react.refuse = fmt.Errorf("%w: canvas-confetti has an install script", npmget.ErrRefused)
		if ps := e.problems(t, c.src); !says(ps, scripthost.SeverityError, c.says) {
			t.Errorf("%s: %+v", name, ps)
		}
	}
	e.problems(t, publicpage.Countdown)
	if res := e.apply(t); res.Applied {
		t.Fatal("a page with a refused package landed")
	}
	e.react.refuse = nil
	e.react.packages = map[string]string{"canvas-confetti": confetti}
	if res := e.apply(t); !res.Applied {
		t.Fatalf("a refusal is remembered: %+v", res)
	}
}

func TestWithoutARegistryAPageWithPackagesWaits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if ps := e.problems(t, publicpage.Poll); len(ps) != 0 {
		t.Fatalf("%+v", ps)
	}
	e.react.down.Store(true)
	if ps := e.problems(t, publicpage.Countdown); len(ps) != 1 || ps[0].Severity != scripthost.SeverityWarning {
		t.Fatalf("%+v", ps)
	}
	if _, err := e.sk.ApplyWorkspace(t.Context(), agent, "Agent", ""); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestAgentsReadAGuideWhoseExamplesAreThereAndBuild(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.react.packages = map[string]string{"canvas-confetti": confetti}
	files := e.pages.Files()
	if files["public.md"] != publicpage.Guide {
		t.Fatal("no guide")
	}
	n := 0
	for path, src := range files {
		name, ok := strings.CutPrefix(path, "examples/")
		if !ok {
			continue
		}
		n++
		if ps := e.edit(t, name, src).Problems; len(ps) != 0 {
			t.Errorf("%s: %+v", path, ps)
		}
		if !strings.Contains(publicpage.Guide, "`"+strings.Split(name, "/")[1]+"` (") {
			t.Errorf("the guide does not name %s", path)
		}
	}
	if n != 5 {
		t.Errorf("%d examples", n)
	}
}

func TestAPageThatSendsNeedsNoOtherWord(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	report, ps, err := e.pages.Check(t.Context(), "contact", publicpage.Contact)
	if err != nil || len(ps) != 0 || !slices.Equal(report.Functions, []string{"write"}) {
		t.Fatalf("%+v %+v %v", report, ps, err)
	}
	if err := e.pages.Keep(t.Context(), map[string]string{"contact": publicpage.Contact}); err != nil {
		t.Fatal(err)
	}
	p, err := e.pages.Get(t.Context(), "contact")
	if err != nil {
		t.Fatal(err)
	}
	if f := p.Functions[0]; !f.Mutates || !slices.Equal(f.Risk, []string{"sends"}) || skills.NotForVisitors(f) != "" {
		t.Errorf("%+v", f)
	}
	if strings.Contains(p.Browser, "owner@example.com") || !strings.Contains(p.Server, "owner@example.com") {
		t.Error("the address is on the wrong side")
	}
}
