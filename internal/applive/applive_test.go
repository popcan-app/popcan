package applive_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/applive"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

const pkg = "com.greenleaf.example"

type querier struct{ c *deviceapi.Client }

func (q querier) Databases(ctx context.Context, _, p string) ([]deviceapi.AppDatabase, error) {
	return q.c.AppDatabases(ctx, p)
}

func (q querier) Query(ctx context.Context, _ string, aq deviceapi.AppQuery) (deviceapi.AppQueryResult, error) {
	return q.c.AppQuery(ctx, aq)
}

func shopDB(t *testing.T, extra ...string) []byte {
	t.Helper()
	stmts := []string{
		"CREATE TABLE room_master_table (id INTEGER PRIMARY KEY, identity_hash TEXT)",
		"CREATE TABLE products (id TEXT PRIMARY KEY, title TEXT, image_url TEXT)",
		"CREATE TABLE promos (id INTEGER PRIMARY KEY, title TEXT, until INTEGER, image_url TEXT, seen INTEGER, kind TEXT)",
		"CREATE TABLE cart_items (product_id TEXT REFERENCES products(id), qty INTEGER)",
		"CREATE TABLE session (user_id TEXT, token TEXT, refreshToken TEXT)",
		"CREATE VIEW session_view AS SELECT user_id, token AS t FROM session",
		"CREATE VIEW wide AS SELECT * FROM promos",
		`INSERT INTO products VALUES ('p1', 'Basil', 'https://cdn.example.com/basil.png'), ('p2', 'Mint', 'https://cdn.example.com/mint.png')`,
		`INSERT INTO promos (title, until, image_url, seen, kind) VALUES
			('Spring sale', 1765263600000, 'https://cdn.example.com/a.png', 0, 'banner'),
			('Free delivery', 1765350000000, 'https://cdn.example.com/b.png', 1, 'banner'),
			('Herbs week', 1765436400000, 'https://cdn.example.com/c.png', 1, 'card'),
			('Basil bonus', 1765522800000, 'https://cdn.example.com/d.png', 0, 'card')`,
		`INSERT INTO cart_items VALUES ('p1', 2)`,
		`INSERT INTO session VALUES ('u-1', 'tok-SECRET-123', 'ref-SECRET-456')`,
	}
	b, err := deviceapitest.SQLite(append(stmts, extra...)...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func setup(t *testing.T, wal bool) (*applive.Service, *deviceapitest.Server) {
	t.Helper()
	srv := deviceapitest.New(deviceapitest.Default())
	srv.PutAppData(pkg, "data/databases/main.db", shopDB(t))
	if wal {
		srv.PutAppData(pkg, "data/databases/main.db-wal", []byte("wal"))
	}
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	now := time.Unix(1765263600, 0)
	return applive.New(querier{c}, applive.Options{Now: func() time.Time { return now }}), srv
}

func TestQueryMasksAndRefusesCredentials(t *testing.T) {
	s, srv := setup(t, true)
	for _, tc := range []struct {
		name, sql string
		args      []any
		err       error
		masked    []string
		rows      int
	}{
		{"plain", "select id, title from promos order by id", nil, nil, nil, 4},
		{"args", "select title from promos where seen = ? and kind = ?", []any{true, "card"}, nil, nil, 1},
		{"quote in arg", "select title from promos where title = ?", []any{"it's"}, nil, nil, 0},
		{"star is masked by name", "select * from session", nil, nil, []string{"token", "refreshToken"}, 1},
		{"qualified star", "select s.* from session s", nil, nil, []string{"token", "refreshToken"}, 1},
		{"named credential", "select token from session", nil, applive.ErrCredential, nil, 0},
		{"aliased credential", "select token as x from session", nil, applive.ErrCredential, nil, 0},
		{"quoted credential", `select "TOKEN" as x from session`, nil, applive.ErrCredential, nil, 0},
		{"bracket credential", "select [token] x from session", nil, applive.ErrCredential, nil, 0},
		{"string as identifier", "select s.'token' from session s", nil, applive.ErrCredential, nil, 0},
		{"in expression", "select substr(token, 1, 3) from session", nil, applive.ErrCredential, nil, 0},
		{"in where", "select user_id from session where token like 'tok%'", nil, applive.ErrCredential, nil, 0},
		{"cte renames star", "with q(a, b, c) as (select * from session) select * from q", nil, applive.ErrCredential, nil, 0},
		{"subquery star", "select (select * from (select * from session)) x", nil, applive.ErrCredential, nil, 0},
		{"union star", "select title, kind, id from promos union select * from session", nil, applive.ErrCredential, nil, 0},
		{"renaming view", "select * from session_view", nil, applive.ErrCredential, nil, 0},
		{"wildcard view", "select * from wide", nil, applive.ErrCredential, nil, 0},
		{"credential-like name not in the schema", "select x.api_key as k from promos x", nil, applive.ErrCredential, nil, 0},
		{"table named like a credential", "select user_id from session", nil, nil, nil, 1},
		{"comment hides nothing", "select user_id /* token */ from session", nil, nil, nil, 1},
		{"count star", "select count(*) from session", nil, nil, nil, 1},
		{"two statements", "select 1; select 2", nil, applive.ErrStatement, nil, 0},
		{"insert", "insert into promos (title) values ('x')", nil, applive.ErrStatement, nil, 0},
		{"named param", "select title from promos where id = :id", []any{1}, applive.ErrInvalid, nil, 0},
		{"missing arg", "select title from promos where id = ?", nil, applive.ErrInvalid, nil, 0},
		{"unterminated", "select 'x from promos", nil, applive.ErrInvalid, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := s.Query(t.Context(), "d1", pkg, "main.db", tc.sql, tc.args, 0, true)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err %v, want %v", err, tc.err)
			}
			if err != nil {
				return
			}
			if len(r.Rows) != tc.rows || !slices.Equal(r.Masked, tc.masked) || r.DB != "data/databases/main.db" {
				t.Fatalf("%+v", r)
			}
			b, _ := json.Marshal(r)
			if strings.Contains(string(b), "SECRET") {
				t.Fatalf("credential leaked: %s", b)
			}
		})
	}
	for _, q := range srv.AppQueries() {
		if strings.Contains(q, "token") && !strings.Contains(q, "pragma_table_info") && !strings.Contains(q, "/* token */") {
			t.Errorf("refused statement reached the device: %s", q)
		}
	}
	r, err := s.Query(t.Context(), "d1", pkg, "main.db", "select token from session", nil, 0, false)
	if err != nil || r.Rows[0][0] != "tok-SECRET-123" {
		t.Fatalf("unmasked read for skill code: %+v %v", r, err)
	}
}

func TestQueryTextArgsMatchNumbersOnlyAgainstNumericColumns(t *testing.T) {
	s, _ := setup(t, false)
	for _, tc := range []struct {
		sql  string
		args []any
		rows int
	}{
		{"select title from promos where until > ?", []any{"1765400000000"}, 2},
		{"select title from promos where until / 1000 > ?", []any{"1765400000"}, 0},
		{"select title from promos where until / 1000 > 1765400000", nil, 2},
	} {
		r, err := s.Query(t.Context(), "d1", pkg, "main.db", tc.sql, tc.args, 0, true)
		if err != nil || len(r.Rows) != tc.rows {
			t.Errorf("%s: %d rows, %v; want %d", tc.sql, len(r.Rows), err, tc.rows)
		}
	}
}

func TestQueryDeviceAnswers(t *testing.T) {
	s, srv := setup(t, false)
	ctx := t.Context()
	if _, err := s.Query(ctx, "d1", pkg, "data/databases/main.db", "with x as (select 1) delete from promos", nil, 0, true); !errors.Is(err, applive.ErrRefused) {
		t.Fatalf("write: %v", err)
	}
	if _, err := s.Query(ctx, "d1", pkg, "missing.db", "select 1", nil, 0, true); !errors.Is(err, applive.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := s.Query(ctx, "d1", "../x", "main.db", "select 1", nil, 0, true); !errors.Is(err, applive.ErrInvalid) {
		t.Fatalf("package: %v", err)
	}
	r, err := s.Query(ctx, "d1", pkg, "main.db", "select id from promos", nil, 2, true)
	if err != nil || len(r.Rows) != 2 || !r.Truncated || r.PossiblyIncomplete {
		t.Fatalf("%+v %v", r, err)
	}
	srv.SetAppDataImmutable(pkg, true)
	if r, err := s.Query(ctx, "d1", pkg, "main.db", "select id from promos", nil, 0, true); err != nil || !r.PossiblyIncomplete {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestCompact(t *testing.T) {
	r := applive.Rows{Columns: []string{"a"}}
	for range 500 {
		r.Rows = append(r.Rows, []any{strings.Repeat("é", 300)})
	}
	c := applive.Compact(r, 120, 8<<10)
	b, _ := json.Marshal(c)
	if len(b) > 8<<10 || !c.Truncated || len(c.Rows) == 0 || len([]rune(c.Rows[0][0].(string))) != 121 {
		t.Fatalf("%d %d", len(b), len(c.Rows))
	}
	if len([]rune(r.Rows[0][0].(string))) != 300 {
		t.Fatal("compact changed its input")
	}
}

func TestSummary(t *testing.T) {
	for _, wal := range []bool{true, false} {
		t.Run(map[bool]string{true: "wal", false: "rollback"}[wal], func(t *testing.T) {
			s, srv := setup(t, wal)
			srv.PutAppData(pkg, "data/databases/androidx.work.workdb", shopDB(t))
			out, err := s.Summary(t.Context(), "d1", pkg)
			if err != nil {
				t.Fatal(err)
			}
			if len(out) > applive.MaxSummary {
				t.Fatalf("%d bytes", len(out))
			}
			for _, want := range []string{
				"data/databases/main.db", "(Room)", "promos (", "until INTEGER epoch-ms", "image_url TEXT url", "seen INTEGER bool",
				"kind TEXT enum(banner|card)", "product_id TEXT→products.id", "token TEXT ⚠", "refreshToken TEXT ⚠", "hidden: androidx.work.workdb",
				"room_master_table",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q in\n%s", want, out)
				}
			}
			if strings.Contains(out, "SECRET") {
				t.Fatalf("sampled a credential:\n%s", out)
			}
			counted := slices.ContainsFunc(srv.AppQueries(), func(q string) bool { return strings.Contains(q, "count(*)") })
			if counted != wal {
				t.Fatalf("count(*) ran: %v, wal: %v", counted, wal)
			}
			if wal && !strings.Contains(out, "promos (4)") {
				t.Errorf("count:\n%s", out)
			}
			if !wal && !strings.Contains(out, "promos (~?)") {
				t.Errorf("unknown count:\n%s", out)
			}
			n := len(srv.AppQueries())
			if again, _ := s.Summary(t.Context(), "d1", pkg); again != out || len(srv.AppQueries()) != n {
				t.Fatal("summary not cached")
			}
		})
	}
}

func TestSummaryFitsBudget(t *testing.T) {
	var stmts []string
	for i := range 30 {
		n := string(rune('a'+i%26)) + strings.Repeat("x", i)
		stmts = append(stmts, "CREATE TABLE t_"+n+" (a_long_column_name_one TEXT, a_long_column_name_two TEXT, a_long_column_name_three INTEGER, four TEXT, five TEXT, six TEXT, seven TEXT)")
	}
	srv := deviceapitest.New(deviceapitest.Default())
	for i := range 6 {
		b, err := deviceapitest.SQLite(stmts...)
		if err != nil {
			t.Fatal(err)
		}
		srv.PutAppData(pkg, "data/databases/db"+string(rune('0'+i))+".db", b)
		srv.PutAppData(pkg, "data/databases/db"+string(rune('0'+i))+".db-wal", nil)
	}
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	out, err := applive.New(querier{c}, applive.Options{}).Summary(t.Context(), "d1", pkg)
	if err != nil || len(out) > applive.MaxSummary || !strings.Contains(out, "tables") {
		t.Fatalf("%d %v\n%s", len(out), err, out)
	}
}

func TestGrep(t *testing.T) {
	s, _ := setup(t, true)
	hits, err := s.Grep(t.Context(), "d1", pkg, "Basil", "")
	if err != nil || len(hits) != 2 {
		t.Fatalf("%+v %v", hits, err)
	}
	if hits[0].Table != "products" || hits[0].Column != "title" || hits[0].Context != "Basil" {
		t.Fatalf("%+v", hits)
	}
	if hits, err := s.Grep(t.Context(), "d1", pkg, "SECRET", ""); err != nil || len(hits) != 0 {
		t.Fatalf("credential column searched: %+v %v", hits, err)
	}
	if _, err := s.Grep(t.Context(), "d1", pkg, "", ""); !errors.Is(err, applive.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestDiff(t *testing.T) {
	s, srv := setup(t, true)
	ctx := t.Context()
	first, err := s.Diff(ctx, "d1", pkg, "")
	if err != nil || first.Mark == "" || len(first.Changes) != 0 {
		t.Fatalf("%+v %v", first, err)
	}
	srv.PutAppData(pkg, "data/databases/main.db", shopDB(t,
		`INSERT INTO promos (title, until, image_url, seen, kind) VALUES ('Mint days', 1765609200000, 'https://cdn.example.com/e.png', 0, 'card')`,
		`INSERT INTO session VALUES ('u-2', 'tok-SECRET-789', 'ref-SECRET-000')`,
	))
	d, err := s.Diff(ctx, "d1", pkg, first.Mark)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Changes) != 2 || d.Changes[0].Table != "promos" || d.Changes[0].Before != 4 || d.Changes[0].After != 5 || !d.Changes[0].Counted {
		t.Fatalf("%+v", d.Changes)
	}
	if len(d.NewRows) != 2 || len(d.NewRows[1].Rows) != 1 || !slices.Equal(d.NewRows[1].Masked, []string{"token", "refreshToken"}) {
		t.Fatalf("%+v", d.NewRows)
	}
	b, _ := json.Marshal(d)
	if strings.Contains(string(b), "SECRET") {
		t.Fatalf("credential leaked: %s", b)
	}
	if _, err := s.Diff(ctx, "d1", "com.example.other", first.Mark); !errors.Is(err, applive.ErrMark) {
		t.Fatal(err)
	}
	if _, err := s.Diff(ctx, "d1", pkg, "mk999"); !errors.Is(err, applive.ErrMark) {
		t.Fatal(err)
	}
}

func TestSensitive(t *testing.T) {
	for name, want := range map[string]bool{
		"token": true, "access_token": true, "refreshToken": true, "authToken": true, "sessionid": true, "password_hash": true,
		"cookie": true, "auth": true, "auth_state": true, "otp": true, "pin": true, "api_key": true, "Authorization": true, "client_secret": true,
		"author": false, "title": false, "shipping": false, "pinned": false, "id": false, "user_id": false, "spinner": false, "image_url": false,
	} {
		if applive.Sensitive(name) != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
}

type cutSchema struct{ querier }

func (q cutSchema) Query(ctx context.Context, d string, aq deviceapi.AppQuery) (deviceapi.AppQueryResult, error) {
	r, err := q.querier.Query(ctx, d, aq)
	if strings.Contains(aq.SQL, "pragma_table_info") {
		r.Truncated = true
	}
	return r, err
}

func TestQueryRefusesWhenSchemaIsCut(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	srv.PutAppData(pkg, "data/databases/main.db", shopDB(t))
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := applive.New(cutSchema{querier{c}}, applive.Options{})
	if _, err := s.Query(t.Context(), "d1", pkg, "main.db", "select id from promos", nil, 0, true); !errors.Is(err, applive.ErrSchema) {
		t.Fatalf("%v", err)
	}
	if _, err := s.Query(t.Context(), "d1", pkg, "main.db", "select id from promos", nil, 0, false); err != nil {
		t.Fatalf("unmasked: %v", err)
	}
}
