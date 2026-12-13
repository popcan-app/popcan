package agentdata_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
)

func TestRenameAndDeleteOwner(t *testing.T) {
	ctx := t.Context()
	s := store(t)
	old, renamed := agentdata.Owner{Kind: "skill", ID: "iki"}, agentdata.Owner{Kind: "skill", ID: "lt-iki-app"}
	if _, err := s.Exec(ctx, old, "points", "CREATE TABLE p (n INTEGER)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exec(ctx, old, "points", "INSERT INTO p VALUES (7)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Rename(old, renamed); err != nil {
			t.Fatal(err)
		}
	}
	if f, _ := s.Files(old); len(f) != 0 {
		t.Fatalf("the old folder kept %v", f)
	}
	r, err := s.Query(ctx, renamed, "points", "SELECT n FROM p", nil, agentdata.ModeRead)
	if err != nil || len(r.Rows) != 1 {
		t.Fatal(r, err)
	}
	if err := s.Rename(renamed, agentdata.Owner{Kind: "agent", ID: "x"}); err == nil {
		t.Fatal("renamed across kinds")
	}
	if err := s.DeleteOwner(ctx, renamed); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.Files(renamed); len(f) != 0 {
		t.Fatalf("data stayed: %v", f)
	}
}
