package deviceapi_test

import (
	"archive/tar"
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestValidAppDataPath(t *testing.T) {
	for p, want := range map[string]bool{
		"data/databases/notes.db":           true,
		"user_de/databases/x.db":            true,
		"data/a b/ü.db":                     true,
		"":                                  false,
		"data":                              false,
		"data/":                             false,
		"external/x.db":                     false,
		"/data/x.db":                        false,
		"data/../x.db":                      false,
		"data//x.db":                        false,
		"data/./x.db":                       false,
		"data/x\u202e.db":                   false,
		"data/x\x00.db":                     false,
		"data/" + strings.Repeat("a", 1100): false,
	} {
		if deviceapi.ValidAppDataPath(p) != want {
			t.Errorf("%q: want %v", p, want)
		}
	}
}

func TestAppDatabases(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	c := client(t, srv)
	dbs, err := c.AppDatabases(t.Context(), "com.example.notes")
	if err != nil || len(dbs) != 1 || dbs[0].Path != "data/databases/notes.db" || dbs[0].Size == 0 {
		t.Fatalf("%+v %v", dbs, err)
	}
	if _, err := c.AppDatabases(t.Context(), "com.example.missing"); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
	if _, err := c.AppDatabases(t.Context(), "../etc"); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	srv.Handle("appdata.databases", func(*deviceapitest.Call) (any, error) {
		many := []map[string]any{}
		for i := range 300 {
			many = append(many, map[string]any{"path": "data/databases/" + strings.Repeat("x", i%7+1) + string(rune('a'+i%26)) + ".db", "size": -5, "mtime": 1})
		}
		many = append(many, map[string]any{"path": "/etc/passwd"}, map[string]any{"path": "data/../x"})
		return map[string]any{"package": "com.example.notes", "databases": many}, nil
	})
	dbs, err = c.AppDatabases(t.Context(), "com.example.notes")
	if err != nil || len(dbs) == 0 || len(dbs) > deviceapi.MaxAppDatabases {
		t.Fatal(len(dbs), err)
	}
	for _, d := range dbs {
		if !deviceapi.ValidAppDataPath(d.Path) || d.Size != 0 {
			t.Fatalf("%+v", d)
		}
	}
	srv.Handle("appdata.databases", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"package": "com.example.other", "databases": []any{}}, nil
	})
	if _, err := c.AppDatabases(t.Context(), "com.example.notes"); !errors.Is(err, deviceapi.ErrProtocol) {
		t.Fatal("reply for another package accepted", err)
	}
}

func TestExportAppData(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	open := func() io.ReadWriteCloser {
		c, ok := srv.SidePipe("appdata")
		if !ok {
			t.Fatal("no appdata socket")
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	r, err := deviceapi.ExportAppData(t.Context(), open(), deviceapi.AppDataExport{Package: "com.example.notes", Parts: []string{"data", "user_de"}})
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(r)
	found := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == "data/databases/notes.db" {
			head := make([]byte, 16)
			if _, err := io.ReadFull(tr, head); err != nil || string(head) != "SQLite format 3\x00" {
				t.Fatalf("%q %v", head, err)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("database missing from the export")
	}
	if _, err := deviceapi.ExportAppData(t.Context(), open(), deviceapi.AppDataExport{Package: "com.example.missing"}); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
	for _, bad := range []deviceapi.AppDataExport{{Package: "x"}, {Package: "com.example.notes", Parts: []string{"root"}}, {Package: "com.example.notes", Parts: []string{"data", "data"}}} {
		if _, err := deviceapi.ExportAppData(t.Context(), open(), bad); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestExportAppDataHostileDevice(t *testing.T) {
	for reply, want := range map[string]error{
		`{"ok":false,"error":{"code":"rejected"}}`:              &deviceapi.Error{Code: "rejected"},
		`{"ok":false,"error":{"code":"<b>"}}`:                   &deviceapi.Error{Code: "internal"},
		`{"size":1}`:                                            deviceapi.ErrProtocol,
		`tar bytes without a header`:                            deviceapi.ErrProtocol,
		`{"ok":true,"pad":"` + strings.Repeat("x", 5000) + `"}`: deviceapi.ErrTooLarge,
	} {
		conn := scripted(t, func(r *bufio.Reader, w io.Writer) {
			_, _ = r.ReadString('\n')
			_, _ = io.WriteString(w, reply+"\n")
		})
		if _, err := deviceapi.ExportAppData(t.Context(), conn, deviceapi.AppDataExport{Package: "com.example.notes"}); !errors.Is(err, want) {
			t.Errorf("%.40s: got %v want %v", reply, err, want)
		}
	}
}

func TestAppQuery(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	c := client(t, srv)
	q := deviceapi.AppQuery{Package: "com.example.notes", DB: "data/databases/notes.db", MaxRows: 2, TimeoutMs: 1000}
	for _, tc := range []struct {
		name, sql string
		rows      int
		trunc     bool
		code      string
	}{
		{"select", "select id, title from notes order by id", 2, true, ""},
		{"empty", "select id from notes where id < 0", 0, false, ""},
		{"insert refused", "insert into notes (title) values ('x')", 0, false, "rejected"},
		{"delete refused", "delete from notes", 0, false, "rejected"},
		{"attach refused", "attach database ':memory:' as x", 0, false, "rejected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q.SQL = tc.sql
			res, err := c.AppQuery(t.Context(), q)
			if tc.code != "" {
				if deviceapi.Code(err) != tc.code {
					t.Fatalf("%v", err)
				}
				return
			}
			if err != nil || len(res.Rows) != tc.rows || res.Truncated != tc.trunc {
				t.Fatalf("%+v %v", res, err)
			}
		})
	}
	q.SQL = "select count(*) n from notes"
	if res, err := c.AppQuery(t.Context(), q); err != nil || len(res.Rows) != 1 || res.Rows[0][0] != json.Number("3") {
		t.Fatalf("%+v %v", res, err)
	}
	srv.SetAppDataImmutable("com.example.notes", true)
	if res, err := c.AppQuery(t.Context(), q); err != nil || !res.Immutable {
		t.Fatalf("%+v %v", res, err)
	}
	for _, bad := range []deviceapi.AppQuery{
		{Package: "../x", DB: q.DB, SQL: "select 1", MaxRows: 1, TimeoutMs: 1},
		{Package: q.Package, DB: "/etc/x", SQL: "select 1", MaxRows: 1, TimeoutMs: 1},
		{Package: q.Package, DB: q.DB, SQL: "", MaxRows: 1, TimeoutMs: 1},
		{Package: q.Package, DB: q.DB, SQL: "select 1", MaxRows: 5001, TimeoutMs: 1},
		{Package: q.Package, DB: q.DB, SQL: "select 1", MaxRows: 1, TimeoutMs: 1001},
	} {
		if _, err := c.AppQuery(t.Context(), bad); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestDecodeAppQuery(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		max  int
		want string
		err  bool
	}{
		{"scalars", `{"columns":["a","b","c","d"],"rows":[[1,"x",null,{"o":1}]]}`, 10, `[[1,"x",null,null]]`, false},
		{"short and long rows", `{"columns":["a","b"],"rows":[[1],[1,2,3]]}`, 10, `[[1,null],[1,2]]`, false},
		{"cap rows", `{"columns":["a"],"rows":[[1],[2],[3]]}`, 2, `[[1],[2]]`, false},
		{"not json", `[`, 10, ``, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := deviceapi.DecodeAppQuery([]byte(tc.in), tc.max)
			if tc.err {
				if !errors.Is(err, deviceapi.ErrProtocol) {
					t.Fatal(err)
				}
				return
			}
			b, _ := json.Marshal(res.Rows)
			if err != nil || string(b) != tc.want {
				t.Fatalf("%s %v", b, err)
			}
		})
	}
}
