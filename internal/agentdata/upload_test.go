package agentdata_test

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/api/apitest"
)

func sqliteFile(t testing.TB, stmts ...string) []byte {
	t.Helper()
	p := filepath.Join(t.TempDir(), "src.db")
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(s, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func recipes(t testing.TB) []byte {
	return sqliteFile(t,
		"CREATE TABLE recipes (id INTEGER PRIMARY KEY, title TEXT NOT NULL)",
		"INSERT INTO recipes (title) VALUES ('Soup'), ('Bread')",
		"PRAGMA user_version = 7",
	)
}

func TestImport(t *testing.T) {
	s := store(t)
	ctx := t.Context()
	b := recipes(t)
	info, err := s.Import(ctx, "../../etc/Recipes Export.sqlite", bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "recipes_export" || info.SchemaVersion != 7 || info.Size != int64(len(b)) {
		t.Fatalf("%+v", info)
	}
	again, err := s.Import(ctx, "recipes-export.db", bytes.NewReader(b), int64(len(b)))
	if err != nil || again.Name != "recipes_export_2" {
		t.Fatal(err, again)
	}
	r, err := s.Query(ctx, agentdata.Uploads, "recipes_export", "SELECT title FROM recipes ORDER BY id", nil, agentdata.ModeRead)
	if err != nil || len(r.Rows) != 2 || r.Rows[0][0] != "Soup" {
		t.Fatal(err, r)
	}
	owners, _ := s.Owners()
	if len(owners) != 1 || owners[0].Owner != agentdata.Uploads || len(owners[0].Files) != 2 {
		t.Fatalf("%+v", owners)
	}
}

func TestImportAttacks(t *testing.T) {
	good := recipes(t)
	page := int(binary.BigEndian.Uint16(good[16:18]))
	corrupt := bytes.Clone(good)
	for i := page; i < len(corrupt); i++ {
		corrupt[i] = 0xff
	}
	wrongCount := bytes.Clone(good)
	binary.BigEndian.PutUint32(wrongCount[28:32], 999)
	badPage := bytes.Clone(good)
	binary.BigEndian.PutUint16(badPage[16:18], 1000)
	cases := []struct {
		name string
		data []byte
		size int64
		want error
	}{
		{name: "text file", data: []byte(strings.Repeat("just some notes\n", 64)), want: agentdata.ErrNotSQLite},
		{name: "wrong magic", data: append([]byte("SQLite format 4\x00"), good[16:]...), want: agentdata.ErrNotSQLite},
		{name: "empty", data: nil, want: agentdata.ErrNotSQLite},
		{name: "truncated", data: good[:len(good)-page/2], want: agentdata.ErrNotSQLite},
		{name: "header only", data: good[:100], want: agentdata.ErrNotSQLite},
		{name: "short body", data: good[:len(good)-page], size: int64(len(good)), want: agentdata.ErrNotSQLite},
		{name: "corrupt pages", data: corrupt, want: agentdata.ErrNotSQLite},
		{name: "page count mismatch", data: wrongCount, want: agentdata.ErrNotSQLite},
		{name: "bad page size", data: badPage, want: agentdata.ErrNotSQLite},
		{name: "oversized", data: good, size: agentdata.MaxUploadBytes + 1, want: agentdata.ErrTooLarge},
		{name: "trigger", data: sqliteFile(t,
			"CREATE TABLE a (x)", "CREATE TABLE log (x)",
			"CREATE TRIGGER t AFTER INSERT ON a BEGIN INSERT INTO log VALUES (new.x); END",
		), want: agentdata.ErrDenied},
		{name: "virtual table", data: sqliteFile(t, "CREATE VIRTUAL TABLE docs USING fts5(body)"), want: agentdata.ErrDenied},
		{name: "huge schema", data: func() []byte {
			stmts := make([]string, 0, agentdata.MaxSchemaEntries+1)
			for i := range agentdata.MaxSchemaEntries + 1 {
				stmts = append(stmts, "CREATE TABLE t"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+"_"+itoa(i)+" (x)")
			}
			return sqliteFile(t, stmts...)
		}(), want: agentdata.ErrTooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := store(t)
			size := c.size
			if size == 0 {
				size = int64(len(c.data))
			}
			_, err := s.Import(t.Context(), "x.db", bytes.NewReader(c.data), size)
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			if owners, _ := s.Owners(); len(owners) != 0 {
				t.Fatalf("refused file was kept: %+v", owners)
			}
		})
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}

func TestImportLimits(t *testing.T) {
	s := store(t)
	b := recipes(t)
	for i := range agentdata.MaxFiles {
		if _, err := s.Import(t.Context(), "r.db", bytes.NewReader(b), int64(len(b))); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := s.Import(t.Context(), "r.db", bytes.NewReader(b), int64(len(b))); !errors.Is(err, agentdata.ErrTooLarge) {
		t.Fatal(err)
	}
}

func TestUploadName(t *testing.T) {
	cases := map[string]string{
		"Recipes Export.sqlite":     "recipes_export",
		"../../etc/passwd":          "passwd",
		`C:\Users\x\notes.db3`:      "notes",
		"___.db":                    "database",
		"":                          "database",
		"Привет.sqlite3":            "database",
		"a\u202ebc.db":              "a_bc",
		strings.Repeat("a", 300):    strings.Repeat("a", 32),
		"x.DB":                      "x",
		"report 2026-12-05 .sqlite": "report_2026_12_05",
	}
	for in, want := range cases {
		got := agentdata.UploadName(in)
		if got != want || !agentdata.ValidFile(got) {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

func TestExportSnapshotExec(t *testing.T) {
	s := store(t)
	ctx := t.Context()
	if _, err := s.Exec(ctx, skill, "prices", "CREATE TABLE p (id INTEGER PRIMARY KEY, v TEXT)", nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OwnerExec(ctx, skill, "prices", "INSERT INTO p (v) VALUES ('a'), ('b')", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OwnerExec(ctx, skill, "prices", "ATTACH DATABASE '/tmp/x.db' AS x", nil); !errors.Is(err, agentdata.ErrDenied) {
		t.Fatal("attach allowed", err)
	}
	if _, err := s.OwnerExec(ctx, skill, "prices", "VACUUM INTO '/tmp/x.db'", nil); !errors.Is(err, agentdata.ErrDenied) {
		t.Fatal("vacuum allowed", err)
	}
	if _, err := s.OwnerExec(ctx, skill, "missing", "CREATE TABLE x (y)", nil); !errors.Is(err, agentdata.ErrNotFound) {
		t.Fatal("exec created a file", err)
	}
	f, err := s.Export(ctx, skill, "prices")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	_ = f.Close()
	if err := agentdata.CheckHeader(b, int64(len(b))); err != nil {
		t.Fatal("export is not a database", err)
	}
	snap, err := s.Snapshot(ctx, skill, "prices")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(snap.Name, "prices_") || !agentdata.ValidFile(snap.Name) {
		t.Fatal(snap)
	}
	r, err := s.Query(ctx, skill, snap.Name, "SELECT count(*) FROM p", nil, agentdata.ModeRead)
	if err != nil || r.Rows[0][0] != int64(2) {
		t.Fatal(err, r)
	}
	if _, err := s.Query(ctx, skill, "prices", "VACUUM INTO '/tmp/y.db'", nil, agentdata.ModeRead); err == nil {
		t.Fatal("copy mode leaked into reads")
	}
	if _, err := s.Export(ctx, skill, "../x"); !errors.Is(err, agentdata.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestUploadAPI(t *testing.T) {
	e := apitest.New(t)
	st := agentdata.New(t.TempDir(), func() time.Time { return time.Unix(1000, 0) }).WithPolicies(e.Store.Q)
	t.Cleanup(func() { _ = st.Close() })
	agentdata.Register(e.API, st)
	e.Start()
	e.Owner()
	b := recipes(t)
	code, body := e.Do(http.MethodPut, "/api/v1/agentdata/upload?name=Recipes.sqlite", string(b))
	if code != 200 || !strings.Contains(body, `"recipes"`) {
		t.Fatal(code, body)
	}
	cases := []struct {
		method, path, body string
		code               int
		contains           string
	}{
		{http.MethodPut, "/api/v1/agentdata/upload?name=notes.txt", strings.Repeat("notes ", 200), 422, "not an SQLite database"},
		{http.MethodGet, "/api/v1/agentdata/upload/owner/files/recipes/tables", "", 200, `"recipes"`},
		{http.MethodGet, "/api/v1/agentdata/upload/owner/files/recipes/export", "", 200, "SQLite format 3"},
		{http.MethodPost, "/api/v1/agentdata/upload/owner/files/recipes/query", `{"sql":"DELETE FROM recipes"}`, 403, ""},
		{http.MethodPost, "/api/v1/agentdata/upload/owner/files/recipes/exec", `{"sql":"DELETE FROM recipes WHERE id = 1"}`, 200, `"rowsAffected":1`},
		{http.MethodPost, "/api/v1/agentdata/upload/owner/files/recipes/exec", `{"sql":"ATTACH DATABASE 'x' AS x"}`, 403, ""},
		{http.MethodPost, "/api/v1/agentdata/upload/owner/files/recipes/snapshot", "", 200, `"recipes_19700101_001640"`},
	}
	for _, c := range cases {
		code, body := e.Do(c.method, c.path, c.body)
		if code != c.code || !strings.Contains(body, c.contains) {
			t.Errorf("%s %s: %d %s", c.method, c.path, code, body)
		}
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "x", []string{"data.read", "data.write"})
	e.Token = tok
	for _, path := range []string{"/api/v1/agentdata/upload?name=a.db", "/api/v1/agentdata/upload/owner/files/recipes/exec", "/api/v1/agentdata/upload/owner/files/recipes/snapshot"} {
		method, payload := http.MethodPost, `{"sql":"DELETE FROM recipes"}`
		if strings.HasSuffix(path, "a.db") {
			method, payload = http.MethodPut, string(b)
		}
		if code, _ := e.Do(method, path, payload); code != 403 {
			t.Errorf("token reached owner-only %s: %d", path, code)
		}
	}
}

func FuzzCheckHeader(f *testing.F) {
	f.Add(recipes(f))
	f.Add([]byte("SQLite format 3\x00"))
	f.Add(bytes.Repeat([]byte{0}, 512))
	f.Fuzz(func(t *testing.T, b []byte) {
		if err := agentdata.CheckHeader(b, int64(len(b))); err == nil {
			if len(b) < 512 || string(b[:16]) != "SQLite format 3\x00" {
				t.Fatal("accepted a non-database")
			}
			page := int(binary.BigEndian.Uint16(b[16:18]))
			if page == 1 {
				page = 65536
			}
			if page < 512 || len(b)%page != 0 {
				t.Fatal("accepted a bad page size")
			}
		}
	})
}
