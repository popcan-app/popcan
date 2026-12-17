package agentdata_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
)

func store(t *testing.T) *agentdata.Store {
	t.Helper()
	s := agentdata.New(t.TempDir(), func() time.Time { return time.Unix(1764850000, 0) })
	t.Cleanup(func() { _ = s.Close() })
	return s
}

var skill = agentdata.Owner{Kind: "skill", ID: "greenleaf"}

func TestScriptSQL(t *testing.T) {
	s := store(t)
	ctx := t.Context()
	if _, err := s.Exec(ctx, skill, "prices", "CREATE TABLE prices (id INTEGER PRIMARY KEY, item TEXT NOT NULL, price REAL, pic BLOB)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exec(ctx, skill, "prices", "CREATE INDEX idx_item ON prices(item)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	r, err := s.Exec(ctx, skill, "prices", "INSERT INTO prices (item, price, pic) VALUES (?, ?, x'0102'), (?, ?, NULL)", []any{"Milk", 0.99, "Bread", 2.4}, agentdata.ModeWrite)
	if err != nil || r.RowsAffected != 2 {
		t.Fatal(err, r)
	}
	q, err := s.Query(ctx, skill, "prices", "SELECT item, price, pic FROM prices ORDER BY id", nil, agentdata.ModeRead)
	if err != nil || len(q.Rows) != 2 || q.Rows[0][0] != "Milk" {
		t.Fatal(err, q)
	}
	b, _ := json.Marshal(q.Rows[0])
	if string(b) != `["Milk",0.99,{"$blob":2}]` {
		t.Fatalf("row %s", b)
	}
	tables, err := s.Tables(ctx, skill, "prices")
	if err != nil || len(tables) != 1 || tables[0].Rows != 2 || len(tables[0].Columns) != 4 || !tables[0].Columns[0].PK || len(tables[0].Indexes) != 1 {
		t.Fatalf("%v %+v", err, tables)
	}
	rows, err := s.Rows(ctx, skill, "prices", "prices", 1, 1)
	if err != nil || len(rows.Rows) != 1 || rows.Rows[0][1] != "Bread" {
		t.Fatal(err, rows)
	}
	if _, err := s.Rows(ctx, skill, "prices", `prices"; DROP TABLE prices; --`, 1, 0); !errors.Is(err, agentdata.ErrNotFound) {
		t.Fatal(err)
	}
	owners, err := s.Owners()
	if err != nil || len(owners) != 1 || owners[0].Owner != skill || owners[0].Files[0].Name != "prices" {
		t.Fatal(err, owners)
	}
}

func TestAttacks(t *testing.T) {
	s := store(t)
	ctx := t.Context()
	if _, err := s.Exec(ctx, skill, "data", "CREATE TABLE t (a)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "x.db")
	cases := []struct {
		name string
		mode agentdata.Mode
		sql  string
		err  error
	}{
		{"attach", agentdata.ModeWrite, "ATTACH DATABASE '" + other + "' AS x", agentdata.ErrDenied},
		{"pragma write", agentdata.ModeWrite, "PRAGMA max_page_count = 999999999", agentdata.ErrDenied},
		{"pragma writable_schema", agentdata.ModeWrite, "PRAGMA writable_schema = 1", agentdata.ErrDenied},
		{"load_extension", agentdata.ModeWrite, "SELECT load_extension('x')", agentdata.ErrDenied},
		{"vacuum into", agentdata.ModeWrite, "VACUUM INTO '" + other + "'", agentdata.ErrDenied},
		{"raw pages", agentdata.ModeRead, "SELECT data FROM sqlite_dbpage", agentdata.ErrDenied},
		{"raw pages written", agentdata.ModeWrite, "UPDATE sqlite_dbpage SET data = zeroblob(4096)", agentdata.ErrDenied},
		{"page map", agentdata.ModeRead, "SELECT * FROM dbstat", agentdata.ErrDenied},
		{"other virtual table", agentdata.ModeWrite, "CREATE VIRTUAL TABLE v USING fts5vocab('x', 'row')", agentdata.ErrDenied},
		{"temp search table", agentdata.ModeWrite, "CREATE VIRTUAL TABLE temp.v USING fts5(a)", agentdata.ErrDenied},
		{"attach after a select", agentdata.ModeWrite, "SELECT 1; ATTACH '" + other + "' AS x", agentdata.ErrDenied},
		{"begin", agentdata.ModeWrite, "BEGIN", agentdata.ErrDenied},
		{"read insert", agentdata.ModeRead, "INSERT INTO t VALUES (1)", agentdata.ErrDenied},
		{"read drop", agentdata.ModeRead, "DROP TABLE t", agentdata.ErrDenied},
		{"data drop", agentdata.ModeData, "DROP TABLE t", agentdata.ErrDenied},
		{"data create", agentdata.ModeData, "CREATE TABLE u (a)", agentdata.ErrDenied},
		{"empty", agentdata.ModeWrite, "", agentdata.ErrInvalid},
		{"long", agentdata.ModeWrite, strings.Repeat(" ", agentdata.MaxSQLBytes+1), agentdata.ErrInvalid},
		{"runaway", agentdata.ModeRead, "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c) SELECT count(*) FROM c", agentdata.ErrTooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := s.Exec(ctx, skill, "data", c.sql, nil, c.mode)
			if !errors.Is(err, c.err) {
				t.Fatalf("err %v", err)
			}
		})
	}
	if _, err := s.Exec(ctx, skill, "data", "INSERT INTO t VALUES (?)", []any{map[string]any{}}, agentdata.ModeWrite); !errors.Is(err, agentdata.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := s.Query(ctx, skill, "missing", "SELECT 1", nil, agentdata.ModeRead); !errors.Is(err, agentdata.ErrNotFound) {
		t.Fatal(err)
	}
	for _, o := range []agentdata.Owner{{Kind: "skill", ID: "../x"}, {Kind: "root", ID: "x"}, {Kind: "skill", ID: ""}} {
		if _, err := s.Exec(ctx, o, "data", "SELECT 1", nil, agentdata.ModeWrite); !errors.Is(err, agentdata.ErrInvalid) {
			t.Fatal(o, err)
		}
	}
	if _, err := s.Exec(ctx, skill, "../../x", "SELECT 1", nil, agentdata.ModeWrite); !errors.Is(err, agentdata.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestKV(t *testing.T) {
	s := store(t)
	ctx := t.Context()
	mem := agentdata.Owner{Kind: "agent", ID: "memory"}
	if err := s.KVSet(ctx, mem, "prefs.shop", json.RawMessage(`{"store":"Greenleaf"}`), "Built-in agent"); err != nil {
		t.Fatal(err)
	}
	if err := s.KVSet(ctx, mem, "prefs_x", json.RawMessage(`1`), "x"); err != nil {
		t.Fatal(err)
	}
	e, err := s.KVGet(ctx, mem, "prefs.shop")
	if err != nil || string(e.Value) != `{"store":"Greenleaf"}` || e.UpdatedAt != 1764850000 {
		t.Fatal(err, e)
	}
	list, err := s.KVList(ctx, mem, "prefs.", 10)
	if err != nil || len(list) != 1 {
		t.Fatal(err, list)
	}
	if err := s.KVSet(ctx, mem, "k", json.RawMessage(`{`), "x"); !errors.Is(err, agentdata.ErrInvalid) {
		t.Fatal(err)
	}
	big := json.RawMessage(`"` + strings.Repeat("a", 60<<10) + `"`)
	for i := range 5 {
		err = s.KVSet(ctx, skill, "k"+string(rune('a'+i)), big, "s")
	}
	if !errors.Is(err, agentdata.ErrTooLarge) {
		t.Fatalf("quota: %v", err)
	}
	if err := s.KVDelete(ctx, mem, "prefs.shop"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVGet(ctx, mem, "prefs.shop"); !errors.Is(err, agentdata.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.Reset(mem); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.Size(mem); n != 0 {
		t.Fatal(n)
	}
}

func FuzzQuery(f *testing.F) {
	f.Add("SELECT * FROM t")
	f.Add("ATTACH 'x' AS y")
	f.Add("PRAGMA journal_mode=DELETE")
	dir := f.TempDir()
	s := agentdata.New(dir, time.Now)
	f.Cleanup(func() { _ = s.Close() })
	if _, err := s.Exec(f.Context(), skill, "data", "CREATE TABLE IF NOT EXISTS t (a)", nil, agentdata.ModeWrite); err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, q string) {
		_, _ = s.Query(t.Context(), skill, "data", q, nil, agentdata.ModeRead)
		if strings.Contains(strings.ToUpper(q), "ATTACH") {
			if _, err := s.Query(t.Context(), skill, "data", "SELECT count(*) FROM pragma_database_list", nil, agentdata.ModeRead); err == nil {
				r, _ := s.Query(t.Context(), skill, "data", "SELECT count(*) FROM pragma_database_list", nil, agentdata.ModeRead)
				if len(r.Rows) == 1 && r.Rows[0][0] != int64(1) && r.Rows[0][0] != int64(2) {
					t.Fatalf("attached: %v", r.Rows)
				}
			}
		}
	})
}

func TestParseOwner(t *testing.T) {
	for in, ok := range map[string]bool{"skill:greenleaf": true, "agent:memory": true, "task:t-1": true, "skill:": false, "x:y": false, "skill:A": false, "skill:a/b": false} {
		if _, err := agentdata.ParseOwner(in); (err == nil) != ok {
			t.Errorf("%q", in)
		}
	}
}

func TestErrorsNameTheProblem(t *testing.T) {
	s := store(t)
	ctx := t.Context()
	if _, err := s.Exec(ctx, skill, "iki", "CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT UNIQUE)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exec(ctx, skill, "iki", "INSERT INTO t (name) VALUES (?)", []any{"a"}, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		file, q string
		args    []any
		kind    error
		want    []string
	}{
		"extension":     {"iki.db", "SELECT 1", nil, agentdata.ErrInvalid, []string{`"iki.db"`, `drop ".db"`, "no extension"}},
		"sqlite suffix": {"iki.sqlite", "SELECT 1", nil, agentdata.ErrInvalid, []string{`"iki.sqlite"`, `drop ".sqlite"`}},
		"upper case":    {"Iki", "SELECT 1", nil, agentdata.ErrInvalid, []string{`"Iki"`, "a-z, 0-9 and _"}},
		"too long":      {strings.Repeat("a", 41), "SELECT 1", nil, agentdata.ErrInvalid, []string{"1-40 characters"}},
		"empty sql":     {"iki", "", nil, agentdata.ErrInvalid, []string{"statement is empty"}},
		"bad param":     {"iki", "SELECT ?", []any{[]any{1}}, agentdata.ErrInvalid, []string{"parameter 1 is a list"}},
		"missing table": {"iki", "SELECT * FROM nope", nil, agentdata.ErrFailed, []string{"no such table: nope"}},
		"unique":        {"iki", "INSERT INTO t (name) VALUES ('a')", nil, agentdata.ErrFailed, []string{"UNIQUE constraint failed: t.name"}},
		"syntax":        {"iki", "SELEC 1", nil, agentdata.ErrFailed, []string{`near "SELEC": syntax error`}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := s.Exec(ctx, skill, c.file, c.q, c.args, agentdata.ModeWrite)
			if !errors.Is(err, c.kind) {
				t.Fatalf("got %v", err)
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Fatalf("%q lacks %q", err, w)
				}
			}
			if strings.Contains(err.Error(), "/") || strings.Contains(err.Error(), "(1)") {
				t.Fatalf("%q leaks internals", err)
			}
		})
	}
	if err := s.KVSet(ctx, skill, "k", json.RawMessage(`{`), "skill:greenleaf"); !errors.Is(err, agentdata.ErrInvalid) || !strings.Contains(err.Error(), "not JSON") {
		t.Fatal(err)
	}
}
