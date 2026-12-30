package agentdata_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
)

func TestSwapPutsAnotherDatabaseInPlace(t *testing.T) {
	dir := t.TempDir()
	s := agentdata.New(dir, time.Now)
	t.Cleanup(func() { _ = s.Close() })
	run := func(q string) {
		t.Helper()
		if _, err := s.Exec(t.Context(), skill, "main", q, nil, agentdata.ModeWrite); err != nil {
			t.Fatal(err)
		}
	}
	run("CREATE TABLE t (v TEXT)")
	run("INSERT INTO t VALUES ('one')")
	var names []string
	if err := filepath.WalkDir(dir, func(at string, d os.DirEntry, err error) error {
		if err == nil && d.Name() == "main.db" {
			names = append(names, filepath.Dir(at))
		}
		return err
	}); err != nil || len(names) != 1 {
		t.Fatal(names, err)
	}
	was := names[0] + ".was"
	if err := s.Swap(skill, func() error { return os.Rename(names[0], was) }); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(was, "*-wal")); len(left) != 0 {
		t.Error("the database was open:", left)
	}
	run("CREATE TABLE t (v TEXT)")
	if err := s.Swap(skill, func() error { return errors.Join(os.RemoveAll(names[0]), os.Rename(was, names[0])) }); err != nil {
		t.Fatal(err)
	}
	r, err := s.Query(t.Context(), skill, "main", "SELECT v FROM t", nil, agentdata.ModeRead)
	if err != nil || len(r.Rows) != 1 {
		t.Fatal(r, err)
	}
	broken := errors.New("broken")
	if err := s.Swap(skill, func() error { return broken }); !errors.Is(err, broken) {
		t.Error(err)
	}
	if err := s.Swap(agentdata.Owner{Kind: "../x", ID: "y"}, func() error { t.Error("ran"); return nil }); !errors.Is(err, agentdata.ErrInvalid) {
		t.Error(err)
	}
}
