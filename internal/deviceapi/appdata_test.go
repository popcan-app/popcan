package deviceapi_test

import (
	"archive/tar"
	"bufio"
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
