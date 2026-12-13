package agentdata_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
)

func TestBatch(t *testing.T) {
	s := store(t)
	ctx := t.Context()
	count := func() any {
		t.Helper()
		q, err := s.Query(ctx, skill, "shop", "SELECT count(*) FROM orders", nil, agentdata.ModeRead)
		if err != nil {
			t.Fatal(err)
		}
		return q.Rows[0][0]
	}
	if _, err := s.Exec(ctx, skill, "shop", "CREATE TABLE orders (id TEXT PRIMARY KEY, sum REAL)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	ins := func(id string, sum any) agentdata.Stmt {
		return agentdata.Stmt{SQL: "INSERT INTO orders (id, sum) VALUES (?, ?)", Params: []any{id, sum}}
	}
	r, err := s.Batch(ctx, skill, "shop", []agentdata.Stmt{ins("a", 1.5), ins("b", 2.0)}, agentdata.ModeWrite)
	if err != nil || len(r) != 2 || r[1].RowsAffected != 1 || count() != int64(2) {
		t.Fatal(r, err)
	}

	cases := []struct {
		name  string
		stmts []agentdata.Stmt
		err   error
		msg   string
	}{
		{"a failing statement rolls back the rest", []agentdata.Stmt{ins("c", 3), ins("a", 4)}, agentdata.ErrFailed, "statement 2: "},
		{"a transaction statement is refused", []agentdata.Stmt{ins("d", 3), {SQL: "COMMIT"}}, agentdata.ErrDenied, "statement 2: "},
		{"a savepoint is refused", []agentdata.Stmt{{SQL: "SAVEPOINT x"}}, agentdata.ErrDenied, "statement 1: "},
		{"attach is refused", []agentdata.Stmt{{SQL: "ATTACH DATABASE 'x.db' AS x"}}, agentdata.ErrDenied, "statement 1: "},
		{"a bad parameter is refused before anything runs", []agentdata.Stmt{ins("e", 1), ins("f", []any{1})}, agentdata.ErrInvalid, "statement 2: "},
		{"too many statements", make([]agentdata.Stmt, agentdata.MaxBatch+1), agentdata.ErrInvalid, "split the rows"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := s.Batch(ctx, skill, "shop", c.stmts, agentdata.ModeWrite)
			if !errors.Is(err, c.err) || !strings.Contains(err.Error(), c.msg) {
				t.Fatal(err)
			}
			if count() != int64(2) {
				t.Fatal("the batch left rows behind")
			}
		})
	}
	if _, err := s.Exec(ctx, skill, "shop", "INSERT INTO orders (id, sum) VALUES ('g', 1)", nil, agentdata.ModeWrite); err != nil || count() != int64(3) {
		t.Fatal("the connection stays usable after a rollback", err)
	}
	if _, err := s.Batch(ctx, skill, "shop", []agentdata.Stmt{ins("h", 1)}, agentdata.ModeRead); !errors.Is(err, agentdata.ErrDenied) {
		t.Fatal("read mode writes", err)
	}
	if r, err := s.Batch(ctx, skill, "shop", nil, agentdata.ModeWrite); err != nil || len(r) != 0 {
		t.Fatal(r, err)
	}
}
