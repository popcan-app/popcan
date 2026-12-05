package appdataapi

import (
	"archive/tar"
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/appdata"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/sqlview"
)

type env struct {
	*apitest.Env
	p  *fake.Provider
	m  *fleet.Manager
	id string
}

const notesPkg = "com.example.notes"

func newEnv(t *testing.T, o appdata.Options) *env {
	t.Helper()
	e := apitest.New(t)
	now := func() time.Time { return time.Unix(1_765_263_600, 0) }
	p := fake.New(now)
	m := fleet.New(fleet.Options{Provider: p, Queries: e.Store.Q})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
	})
	o.Dir = filepath.Join(t.TempDir(), "appdata")
	o.Now = now
	Register(e.API, m, appdata.New(o), Options{Now: now})
	e.Start()
	e.Owner()
	d, err := m.Create(t.Context(), fleet.CreateInput{Name: "Pixel test", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(t.Context(), d.ID); err != nil {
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
	return "/api/v1/apps-data/" + e.id + "/" + pkg + "/" + rest + "?db=" + url.QueryEscape(db)
}

func TestAppsData(t *testing.T) {
	e := newEnv(t, appdata.Options{})
	const db = "data/databases/notes.db"
	var list []DeviceData
	e.json(http.MethodGet, "/api/v1/apps-data", "", http.StatusOK, &list)
	if len(list) != 1 || !list[0].Online || list[0].Source != "live" || len(list[0].Apps) != 1 {
		t.Fatalf("%+v", list)
	}
	if a := list[0].Apps[0]; a.Package != notesPkg || a.Label != "Notes" || a.CopiedAt != 0 || len(a.Databases) != 1 || a.Databases[0].Path != db || a.Databases[0].Copied {
		t.Fatalf("%+v", a)
	}
	e.json(http.MethodGet, e.path(notesPkg, "tables", db), "", http.StatusNotFound, nil)

	var app App
	e.json(http.MethodPost, "/api/v1/apps-data/"+e.id+"/"+notesPkg+"/copy", "", http.StatusOK, &app)
	if app.CopiedAt != 1_765_263_600 || len(app.Databases) != 1 || !app.Databases[0].Copied || app.Databases[0].UserVersion != 3 {
		t.Fatalf("%+v", app)
	}
	var tables []sqlview.Table
	e.json(http.MethodGet, e.path(notesPkg, "tables", db), "", http.StatusOK, &tables)
	if len(tables) != 1 || tables[0].Name != "notes" || tables[0].Rows != 3 || len(tables[0].Indexes) != 1 {
		t.Fatalf("%+v", tables)
	}
	body := e.json(http.MethodGet, e.path(notesPkg, "rows", db)+"&table=notes&limit=2", "", http.StatusOK, nil)
	if !strings.Contains(body, `"Shopping list"`) || !strings.Contains(body, `"$mime":"image/png"`) || strings.Contains(body, "Ideas") {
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

	if err := e.m.Stop(t.Context(), e.id); err != nil {
		t.Fatal(err)
	}
	e.json(http.MethodGet, "/api/v1/apps-data", "", http.StatusOK, &list)
	if len(list) != 1 || list[0].Online || list[0].Source != "copy" || len(list[0].Apps) != 1 || list[0].Apps[0].CopiedAt == 0 {
		t.Fatalf("an asleep device must serve its last copy: %+v", list)
	}
	e.json(http.MethodGet, e.path(notesPkg, "tables", db), "", http.StatusOK, &tables)
	e.json(http.MethodPost, "/api/v1/apps-data/"+e.id+"/"+notesPkg+"/copy", "", http.StatusConflict, nil)

	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "t", []string{"devices.read"})
	e.Token = tok
	e.json(http.MethodGet, e.path(notesPkg, "tables", db), "", http.StatusOK, nil)
	e.json(http.MethodPost, "/api/v1/apps-data/"+e.id+"/"+notesPkg+"/copy", "", http.StatusForbidden, nil)
}

func hostile(entries ...tar.Header) func(net.Conn) {
	return func(c net.Conn) {
		_, _ = bufio.NewReader(c).ReadBytes('\n')
		_, _ = c.Write([]byte(`{"ok":true}` + "\n"))
		tw := tar.NewWriter(c)
		for _, h := range entries {
			_ = tw.WriteHeader(&h)
			if h.Size > 0 {
				_, _ = tw.Write(bytes.Repeat([]byte("x"), int(min(h.Size, 8<<20))))
			}
		}
		_ = tw.Close()
	}
}

func TestHostileDevice(t *testing.T) {
	e := newEnv(t, appdata.Options{MaxStreamBytes: 4 << 20})
	copyPath := "/api/v1/apps-data/" + e.id + "/" + notesPkg + "/copy"
	dev := e.p.Device(e.id)
	big, err := deviceapitest.SQLite("CREATE TABLE t (v)", "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 3000) INSERT INTO t SELECT x FROM c")
	if err != nil {
		t.Fatal(err)
	}
	dev.PutAppData(notesPkg, "data/databases/big.db", big)
	e.json(http.MethodPost, copyPath, "", http.StatusOK, nil)
	var r sqlview.Result
	e.json(http.MethodPost, e.path(notesPkg, "query", "data/databases/big.db"), `{"sql":"SELECT * FROM t"}`, http.StatusOK, &r)
	if !r.Truncated || len(r.Rows) != sqlview.MaxRows {
		t.Fatal("oversized result not truncated", r.Truncated, len(r.Rows))
	}
	cases := []struct {
		name    string
		handler func(net.Conn)
		want    int
	}{
		{"dot dot", hostile(tar.Header{Name: "data/../../../etc/passwd", Typeflag: tar.TypeReg, Size: 4}), http.StatusUnprocessableEntity},
		{"absolute", hostile(tar.Header{Name: "/data/x.db", Typeflag: tar.TypeReg, Size: 4}), http.StatusUnprocessableEntity},
		{"symlink", hostile(tar.Header{Name: "data/databases/x.db", Typeflag: tar.TypeSymlink, Linkname: "/data/system/x.db"}), http.StatusOK},
		{"renamed text", hostile(tar.Header{Name: "data/databases/x.db", Typeflag: tar.TypeReg, Size: 4096}), http.StatusOK},
		{"huge entry", hostile(tar.Header{Name: "data/databases/x.db", Typeflag: tar.TypeReg, Size: 1 << 40}), http.StatusUnprocessableEntity},
		{"refusal", func(c net.Conn) {
			_, _ = bufio.NewReader(c).ReadBytes('\n')
			_, _ = c.Write([]byte(`{"ok":false,"error":{"code":"rejected","message":"<script>"}}` + "\n"))
		}, http.StatusConflict},
		{"garbage", func(c net.Conn) {
			_, _ = bufio.NewReader(c).ReadBytes('\n')
			_, _ = c.Write([]byte("<html>\n"))
		}, http.StatusBadGateway},
	}
	for _, c := range cases {
		dev.HandleSocket("appdata", c.handler)
		code, body := e.Do(http.MethodPost, copyPath, "")
		if code != c.want || strings.Contains(body, "script") || strings.Contains(body, "passwd") {
			t.Errorf("%s: %d %s", c.name, code, body)
		}
	}
	e.json(http.MethodGet, e.path(notesPkg, "tables", "data/databases/notes.db"), "", http.StatusNotFound, nil)
	for _, bad := range []string{"../x.db", "/etc/passwd", "data/../x.db", "external/x.db"} {
		e.json(http.MethodGet, e.path(notesPkg, "tables", bad), "", http.StatusUnprocessableEntity, nil)
	}
	e.json(http.MethodGet, "/api/v1/apps-data/"+e.id+"/not-a-package/tables?db=data/x.db", "", http.StatusUnprocessableEntity, nil)
}
