package workspace_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/workspace"
)

func TestAPageForVisitorsIsOneFileAndNoSkill(t *testing.T) {
	t.Parallel()
	const page = "public/book-a-call/index.tsx"
	if err := workspace.CheckPath(page); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := workspace.Split(page); ok {
		t.Fatal("a page is a module")
	}
	tree := workspace.Tree{page: {Hash: "a"}, "workflows/one/index.ts": {Hash: "b"}, "pages/x/index.tsx": {Hash: "c"}}
	got := tree.Programs()
	if len(got) != 1 || got[0] != (workspace.Program{Kind: workspace.PublicPage, Name: "book-a-call", Path: page}) {
		t.Fatalf("programs %+v", got)
	}
	if mods := tree.Modules(); len(mods) != 1 || mods[0].Slug != "one" {
		t.Fatalf("modules %+v", mods)
	}
	for _, p := range []string{
		"public/index.tsx", "public/book.tsx", "public/book/index.ts", "public/book/page.tsx", "public/book/lib/index.tsx",
		"public/Book/index.tsx", "public/book/AGENTS.md", "public/.agents/rules/x.md", "services/book/index.ts",
	} {
		if workspace.CheckPath(p) == nil {
			t.Errorf("%s is taken", p)
		}
	}
}
