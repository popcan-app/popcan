package appdataapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/sqlview"
)

type phoneFleet struct{ m *fleet.Manager }

func (f phoneFleet) Phone(ctx context.Context) (fleet.Device, error) {
	return f.m.Get(ctx)
}

func (f phoneFleet) Do(ctx context.Context, fn func(*deviceapi.Client) error) error {
	return f.m.Do(ctx, fn)
}

func (f phoneFleet) Socket(ctx context.Context, name string) (net.Conn, error) {
	return f.m.Socket(ctx, name)
}

type env struct {
	*apitest.Env
	p  *fake.Provider
	m  *fleet.Manager
	id string
}

const notesPkg = "com.example.notes"

func newEnv(t *testing.T) *env {
	t.Helper()
	e := apitest.New(t)
	now := func() time.Time { return time.Unix(1_765_263_600, 0) }
	p := fake.New(now)
	m := fleet.New(fleet.Options{Provider: p, Queries: e.Store.Q})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
	})
	d, err := m.EnsurePhone(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	Register(e.API, phoneFleet{m: m}, Options{Now: now})
	e.Start()
	e.Owner()
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return &env{Env: e, p: p, m: m, id: d.ID}
}

func (e *env) json(method, path, body string, want int, out any) string {
	e.T.Helper()
	code, b := e.Do(method, path, body)
	if code != want {
		e.T.Fatalf("%s %s: %d %s", method, path, code, b)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(b), out); err != nil {
			e.T.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return b
}

func (e *env) path(pkg, rest, db string) string {
	return "/api/v1/apps-data/" + pkg + "/" + rest + "?db=" + url.QueryEscape(db)
}

func TestAppsData(t *testing.T) {
	e := newEnv(t)
	const db = "data/databases/notes.db"
	var pd PhoneData
	e.json(http.MethodGet, "/api/v1/apps-data", "", http.StatusOK, &pd)
	if !pd.Online || len(pd.Apps) != 1 {
		t.Fatalf("%+v", pd)
	}
	if a := pd.Apps[0]; a.Package != notesPkg || a.Label != "Notes" || len(a.Databases) != 1 || a.Databases[0].Path != db {
		t.Fatalf("%+v", a)
	}

	var tables []sqlview.Table
	e.json(http.MethodGet, e.path(notesPkg, "tables", db), "", http.StatusOK, &tables)
	if len(tables) != 1 || tables[0].Name != "notes" || tables[0].Rows != 3 || len(tables[0].Indexes) != 1 {
		t.Fatalf("%+v", tables)
	}
	body := e.json(http.MethodGet, e.path(notesPkg, "rows", db)+"&table=notes&limit=2", "", http.StatusOK, nil)
	if !strings.Contains(body, `"Shopping list"`) || strings.Contains(body, "Ideas") {
		t.Fatal(body)
	}
	body = e.json(http.MethodPost, e.path(notesPkg, "query", db), `{"sql":"SELECT count(*) AS n FROM notes"}`, http.StatusOK, nil)
	if !strings.Contains(body, `"rows":[[3]]`) {
		t.Fatal(body)
	}
	for _, q := range []string{"DELETE FROM notes", "ATTACH DATABASE '/etc/x' AS x", "PRAGMA writable_schema = 1", "UPDATE notes SET title = 'x'", "CREATE TABLE x (a)"} {
		e.json(http.MethodPost, e.path(notesPkg, "query", db), `{"sql":"`+q+`"}`, http.StatusForbidden, nil)
	}
	e.json(http.MethodPost, e.path(notesPkg, "query", db), `{"sql":"SELECT"}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodGet, e.path(notesPkg, "rows", db)+"&table=missing", "", http.StatusNotFound, nil)

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+e.path(notesPkg, "download", db), nil)
	req.Header.Set("Authorization", "Bearer "+e.Token)
	res, err := e.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !bytes.HasPrefix(buf.Bytes(), []byte("SQLite format 3\x00")) || res.Header.Get("Content-Disposition") != `attachment; filename="notes.db"; filename*=UTF-8''notes.db` {
		t.Fatal(res.StatusCode, res.Header)
	}

	dev := e.p.Device(e.id)
	cloneDB, err := deviceapitest.SQLite("CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT)", "INSERT INTO items VALUES (1, 'clone')")
	if err != nil {
		t.Fatal(err)
	}
	dev.PutAppDataUser(notesPkg, 12, db, cloneDB)
	var pd12 PhoneData
	e.json(http.MethodGet, "/api/v1/apps-data?user=12", "", http.StatusOK, &pd12)
	if !pd12.Online || pd12.User != 12 || len(pd12.Apps) != 1 || pd12.Apps[0].User != 12 {
		t.Fatalf("%+v", pd12)
	}
	body = e.json(http.MethodPost, e.path(notesPkg, "query", db)+"&user=12", `{"sql":"SELECT name FROM items"}`, http.StatusOK, nil)
	if !strings.Contains(body, `"clone"`) {
		t.Fatal(body)
	}

	if err := e.m.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.json(http.MethodGet, "/api/v1/apps-data", "", http.StatusOK, &pd)
	if pd.Online || len(pd.Apps) != 0 {
		t.Fatalf("stopped phone should be offline with no live apps: %+v", pd)
	}
	e.json(http.MethodGet, e.path(notesPkg, "tables", db), "", http.StatusConflict, nil)

	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "t", []string{"devices.read"})
	e.Token = tok
	e.json(http.MethodGet, "/api/v1/apps-data", "", http.StatusOK, nil)
}

func TestHostileDevice(t *testing.T) {
	e := newEnv(t)
	dev := e.p.Device(e.id)
	big, err := deviceapitest.SQLite("CREATE TABLE t (v)", "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 3000) INSERT INTO t SELECT x FROM c")
	if err != nil {
		t.Fatal(err)
	}
	dev.PutAppData(notesPkg, "data/databases/big.db", big)
	var r sqlview.Result
	e.json(http.MethodPost, e.path(notesPkg, "query", "data/databases/big.db"), `{"sql":"SELECT * FROM t"}`, http.StatusOK, &r)
	if !r.Truncated || len(r.Rows) != sqlview.MaxRows {
		t.Fatal("oversized result not truncated", r.Truncated, len(r.Rows))
	}

	dev.HandleSocket("appdata", func(c net.Conn) {
		_, _ = bufio.NewReader(c).ReadBytes('\n')
		_, _ = c.Write([]byte(`{"ok":false,"error":{"code":"rejected","message":"<script>"}}` + "\n"))
	})
	code, body := e.Do(http.MethodGet, e.path(notesPkg, "download", "data/databases/notes.db"), "")
	if code != http.StatusForbidden || strings.Contains(body, "script") {
		t.Fatalf("refusal: %d %s", code, body)
	}

	for _, bad := range []string{"../x.db", "/etc/passwd", "data/../x.db", "external/x.db"} {
		e.json(http.MethodGet, e.path(notesPkg, "tables", bad), "", http.StatusUnprocessableEntity, nil)
	}
	e.json(http.MethodGet, "/api/v1/apps-data/not-a-package/tables?db=data/x.db", "", http.StatusUnprocessableEntity, nil)
}
