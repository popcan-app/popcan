package workspace_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/workspace"
)

func TestAServiceIsAModule(t *testing.T) {
	t.Parallel()
	m, rest, ok := workspace.Split("services/library/fixtures/http.json")
	if !ok || m != (workspace.Module{Kind: workspace.Service, Name: "library", Slug: "library"}) || rest != "fixtures/http.json" || m.Dir() != "services/library" || m.EntryFile() != "index.ts" {
		t.Fatal(m, rest, ok)
	}
	for p, good := range map[string]bool{
		"services/library/index.ts": true, "services/library/test.ts": true, "services/library/.agents/rules/x.md": true,
		"services/library.ts": false, "services/Library/index.ts": false, "services/library/AGENTS.md": false, "services/library/runs/1.json": false,
	} {
		if err := workspace.CheckPath(p); (err == nil) != good {
			t.Errorf("%s: %v", p, err)
		}
	}
}
