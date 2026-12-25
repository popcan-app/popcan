package app

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestTheServerKnowsPagesForVisitors(t *testing.T) {
	t.Parallel()
	a := buildWithSkills(t)
	sk, owner := a.Agents.Skills, skills.Caller{Kind: "owner"}
	if text, err := sk.WorkspaceRead(t.Context(), owner, ".popcan/public.d.ts", false); err != nil || text != publicpage.Declarations {
		t.Fatalf("the types are not there: %v", err)
	}
	if err := a.Settings.Set(t.Context(), "npm.registry", "https://registry.invalid"); err != nil {
		t.Fatal(err)
	}
	src := publicpage.Poll
	ed, err := sk.EditWorkspace(t.Context(), owner, "Owner", []skills.FileChange{{Path: "public/poll/index.tsx", Content: &src}}, false, "Add a page")
	if err != nil || len(ed.Problems) != 1 || ed.Problems[0].Severity != scripthost.SeverityWarning {
		t.Fatalf("without a registry: %+v, %v", ed, err)
	}
	if _, err := sk.ApplyWorkspace(t.Context(), owner, "Owner", ""); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("a page nobody built landed: %v", err)
	}
}
