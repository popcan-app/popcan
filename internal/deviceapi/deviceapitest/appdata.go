package deviceapitest

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"

	_ "modernc.org/sqlite"
)

const sqliteMagic = "SQLite format 3\x00"

type appData struct {
	mu    sync.Mutex
	files map[string]map[string][]byte
}

func SQLite(stmts ...string) ([]byte, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	c, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	for _, q := range stmts {
		if _, err := c.ExecContext(ctx, q); err != nil {
			return nil, err
		}
	}
	var out []byte
	err = c.Raw(func(dc any) error {
		s, ok := dc.(interface{ Serialize() ([]byte, error) })
		if !ok {
			return errors.New("deviceapitest: no serializer")
		}
		var err error
		out, err = s.Serialize()
		return err
	})
	return out, err
}

var notesDB = sync.OnceValue(func() []byte {
	b, _ := SQLite(
		"CREATE TABLE notes (id INTEGER PRIMARY KEY, title TEXT NOT NULL, meta TEXT, updated_at INTEGER, cover BLOB)",
		"CREATE INDEX idx_notes_updated ON notes(updated_at)",
		`INSERT INTO notes (title, meta, updated_at, cover) VALUES
			('Shopping list', '{"tags":["home"],"pinned":true}', 1765263600000, x'89504E470D0A1A0A0000000D4948445200000001'),
			('Plant care', '{"tags":["garden"]}', 1765350000000, NULL),
			('Ideas', NULL, NULL, NULL)`,
		"PRAGMA user_version = 3",
	)
	return b
})

func newAppData() *appData {
	a := &appData{files: map[string]map[string][]byte{}}
	if db := notesDB(); db != nil {
		a.files["com.example.notes"] = map[string][]byte{
			"data/databases/notes.db":        db,
			"data/shared_prefs/settings.xml": []byte("<map />\n"),
		}
	}
	return a
}

func (s *Server) PutAppData(pkg, path string, data []byte) {
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	if s.apps.files[pkg] == nil {
		s.apps.files[pkg] = map[string][]byte{}
	}
	s.apps.files[pkg][path] = bytes.Clone(data)
}

func (s *Server) appDataHandlers() {
	s.handlers["appdata.databases"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if !deviceapi.ValidPackage(p.Package) {
			return nil, rejected()
		}
		s.apps.mu.Lock()
		defer s.apps.mu.Unlock()
		files, ok := s.apps.files[p.Package]
		if !ok {
			return nil, notFound()
		}
		dbs := []map[string]any{}
		for _, path := range slices.Sorted(maps.Keys(files)) {
			if !strings.HasPrefix(string(files[path]), sqliteMagic) {
				continue
			}
			_, wal := files[path+"-wal"]
			dbs = append(dbs, map[string]any{"path": path, "size": len(files[path]), "mtime": fileMtime, "wal": wal})
		}
		return map[string]any{"package": p.Package, "databases": dbs}, nil
	}
	s.sockets["appdata"] = s.serveAppData
}

func (s *Server) serveAppData(conn net.Conn) {
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	var h struct {
		Op      string   `json:"op"`
		Package string   `json:"package"`
		Parts   []string `json:"parts"`
	}
	if json.Unmarshal(line, &h) != nil || h.Op != "export" {
		refuse(conn, "bad_params")
		return
	}
	s.apps.mu.Lock()
	files := maps.Clone(s.apps.files[h.Package])
	s.apps.mu.Unlock()
	if files == nil {
		refuse(conn, "not_found")
		return
	}
	parts := h.Parts
	if len(parts) == 0 {
		parts = []string{"data", "user_de"}
	}
	if _, err := conn.Write([]byte(`{"ok":true}` + "\n")); err != nil {
		return
	}
	tw := tar.NewWriter(conn)
	mtime := time.UnixMilli(fileMtime)
	dirs := map[string]bool{}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		part, _, _ := strings.Cut(path, "/")
		if !slices.Contains(parts, part) {
			continue
		}
		for i := range len(path) {
			if path[i] == '/' && !dirs[path[:i]] {
				dirs[path[:i]] = true
				if tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: path[:i+1], Mode: 0o771, ModTime: mtime, Format: tar.FormatPAX}) != nil {
					return
				}
			}
		}
		data := files[path]
		if tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: path, Size: int64(len(data)), Mode: 0o660, ModTime: mtime, Format: tar.FormatPAX}) != nil {
			return
		}
		if _, err := tw.Write(data); err != nil {
			return
		}
	}
	_ = tw.Close()
}
