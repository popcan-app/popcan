package skills_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

// pageKind takes every page but one that says "bad" and keeps the sources of main.
type pageKind struct {
	mu   sync.Mutex
	main map[string]string
}

func (k *pageKind) Check(_ context.Context, _, source string) (skills.ProgramReport, []scripthost.Problem, error) {
	if strings.Contains(source, "bad") {
		return skills.ProgramReport{}, []scripthost.Problem{{Line: 3, Column: 2, Severity: scripthost.SeverityError, Message: "a bad page"}}, nil
	}
	return skills.ProgramReport{Title: "A page", Functions: []string{}, Shared: []string{"prices"}}, nil, nil
}

func (k *pageKind) Keep(_ context.Context, main map[string]string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.main = maps.Clone(main)
	return nil
}

func (k *pageKind) Files() map[string]string { return map[string]string{"public.d.ts": "// types\n"} }

func (k *pageKind) kept(name string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.main[name]
}

const pagePath = "public/prices/index.tsx"

func TestAPageLandsIsRevertedAndSharesAName(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	k := &pageKind{}
	e.svc.SetPrograms(workspace.PublicPage, k)
	put(t, e, map[string]string{"public/one/index.tsx": "// a page named as a skill\n", pagePath: "// v1\n"})
	if k.kept("one") == "" || k.kept("prices") != "// v1\n" || call(t, e, "one#total") != "6" {
		t.Fatal("the page is not kept, or the skill of the same name changed")
	}
	draftFiles(t, e, agent, map[string]string{pagePath: "// v2\n"})
	if k.kept("prices") != "// v1\n" {
		t.Fatal("a draft changed main")
	}
	res, err := e.svc.ApplyWorkspace(t.Context(), agent, "Agent", "")
	if err != nil || !res.Applied || k.kept("prices") != "// v2\n" {
		t.Fatalf("%+v, %v", res, err)
	}
	if _, err := e.svc.Revert(t.Context(), res.Apply); err != nil || k.kept("prices") != "// v1\n" {
		t.Fatalf("reverted to %q: %v", k.kept("prices"), err)
	}
	if text := read(t, e, agent, ".popcan/public.d.ts"); text != "// types\n" {
		t.Fatalf("the types: %q", text)
	}
	if list, err := e.svc.List(t.Context()); err != nil || len(list) != 3 {
		t.Fatalf("%d skills, %v", len(list), err)
	}
}

func TestAPushedPageIsCheckedAndTellsWhatVisitorsRead(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	k := &pageKind{}
	e.svc.SetPrograms(workspace.PublicPage, k)
	c := gitServer(t, e)
	c.write(pagePath, "// bad\n")
	c.commit("A bad page")
	c.refused(pagePath + ":3:2: a bad page")
	c.write("public/prices/secret.ts", "// more\n")
	c.commit("A second file")
	c.refused("public/prices/secret.ts", "each is one file")
	c.write(pagePath, "// good\n")
	c.commit("A page")
	if out := c.must("push"); !strings.Contains(out, pagePath+": every visitor can read prices") {
		t.Fatal(out)
	}
	if k.kept("prices") != "// good\n" {
		t.Fatal("the page is not kept")
	}
}

func TestPagesHaveALimitAndNeedABuilder(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	draftFiles(t, e, agent, map[string]string{pagePath: "// v1\n"})
	if _, err := e.svc.ApplyWorkspace(t.Context(), agent, "Agent", ""); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("a page nobody checked: %v", err)
	}
	e.svc.SetPrograms(workspace.PublicPage, &pageKind{})
	for from := 0; from < workspace.MaxPrograms; from += skills.MaxWorkspaceChanges {
		files := map[string]string{}
		for i := from; i < min(from+skills.MaxWorkspaceChanges, workspace.MaxPrograms); i++ {
			files[fmt.Sprintf("public/page-%d/index.tsx", i)] = "// page\n"
		}
		draftFiles(t, e, agent, files)
	}
	res, err := e.svc.ApplyWorkspace(t.Context(), agent, "Agent", "")
	if err != nil || res.Applied || len(res.Problems) == 0 || !strings.Contains(res.Problems[0].Message, "at most 100") {
		t.Fatalf("%+v, %v", res.Reasons, err)
	}
}
