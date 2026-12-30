package deviceapitest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/sqlview"

	_ "modernc.org/sqlite"
)

const sqliteMagic = "SQLite format 3\x00"

type appData struct {
	mu        sync.Mutex
	files     map[string]map[string][]byte
	immutable map[string]bool
	queries   []string
	moves     []string
	cuts      int
}

const maxQueryLog = 1000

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
	a := &appData{files: map[string]map[string][]byte{}, immutable: map[string]bool{}}
	if db := notesDB(); db != nil {
		a.files["com.example.notes"] = map[string][]byte{
			"data/databases/notes.db":        db,
			"data/shared_prefs/settings.xml": []byte("<map />\n"),
		}
	}
	return a
}

func appDataKey(pkg string, user int) string {
	if user <= 0 {
		return pkg
	}
	return pkg + "@" + strconv.Itoa(user)
}

func (s *Server) PutAppData(pkg, path string, data []byte) {
	s.PutAppDataUser(pkg, 0, path, data)
}

func (s *Server) PutAppDataUser(pkg string, user int, path string, data []byte) {
	k := appDataKey(pkg, user)
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	if s.apps.files[k] == nil {
		s.apps.files[k] = map[string][]byte{}
	}
	s.apps.files[k][path] = bytes.Clone(data)
}

func (s *Server) SetAppDataImmutable(pkg string, on bool) {
	s.SetAppDataUserImmutable(pkg, 0, on)
}

func (s *Server) SetAppDataUserImmutable(pkg string, user int, on bool) {
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	s.apps.immutable[appDataKey(pkg, user)] = on
}

// AppQueries lists the SQL of every appdata.query received, oldest first.
func (s *Server) AppQueries() []string {
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	return slices.Clone(s.apps.queries)
}

func (s *Server) appQuery(c *Call) (any, error) {
	var p struct {
		Package   string `json:"package"`
		User      int    `json:"user"`
		DB        string `json:"db"`
		SQL       string `json:"sql"`
		MaxRows   int    `json:"maxRows"`
		TimeoutMs int    `json:"timeoutMs"`
	}
	if err := decode(c, &p); err != nil {
		return nil, err
	}
	if !deviceapi.ValidPackage(p.Package) || !deviceapi.ValidProfileUser(p.User) || p.SQL == "" || strings.HasPrefix(strings.TrimSpace(p.SQL), ".") {
		return nil, rejected()
	}
	if !strings.Contains(p.DB, "/") {
		p.DB = "data/databases/" + p.DB
	}
	if p.MaxRows <= 0 {
		p.MaxRows = 500
	}
	k := appDataKey(p.Package, p.User)
	s.apps.mu.Lock()
	if len(s.apps.queries) < maxQueryLog {
		s.apps.queries = append(s.apps.queries, p.SQL)
	}
	data, ok := s.apps.files[k][p.DB]
	immutable := s.apps.immutable[k]
	s.apps.mu.Unlock()
	if !ok || !strings.HasPrefix(string(data), sqliteMagic) {
		return nil, notFound()
	}
	timeout := time.Duration(max(p.TimeoutMs, 1)) * time.Millisecond
	res, err := readOnlyQuery(data, p.SQL, timeout)
	if errors.Is(err, sqlview.ErrTooLarge) {
		return nil, &deviceapi.Error{Code: "timeout"}
	}
	if err != nil {
		return nil, rejected()
	}
	rows := res.Rows
	truncated := res.Truncated
	if len(rows) > p.MaxRows {
		rows, truncated = rows[:p.MaxRows], true
	}
	for _, r := range rows {
		for i, v := range r {
			if _, blob := v.(sqlview.Blob); blob {
				r[i] = ""
			}
		}
	}
	cols := res.Columns
	if len(rows) == 0 {
		cols = []string{}
	}
	out := map[string]any{"columns": cols, "rows": rows, "truncated": truncated}
	if immutable {
		out["immutable"] = true
	}
	return out, nil
}

func readOnlyQuery(data []byte, q string, timeout time.Duration) (sqlview.Result, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return sqlview.Result{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c, err := db.Conn(ctx)
	if err != nil {
		return sqlview.Result{}, err
	}
	defer c.Close()
	err = c.Raw(func(dc any) error {
		d, ok := dc.(interface{ Deserialize([]byte) error })
		if !ok {
			return errors.New("deviceapitest: no deserializer")
		}
		return d.Deserialize(bytes.Clone(data))
	})
	if err != nil {
		return sqlview.Result{}, err
	}
	if _, err := c.ExecContext(ctx, "PRAGMA query_only=1"); err != nil {
		return sqlview.Result{}, err
	}
	if err := sqlview.Configure(c, func() sqlview.Mode { return sqlview.ModeRead }); err != nil {
		return sqlview.Result{}, err
	}
	return sqlview.Query(ctx, c, q, nil, sqlview.Options{})
}

func (s *Server) appDataHandlers() {
	s.handlers["appdata.query"] = s.appQuery
	s.handlers["appdata.databases"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
			User    int    `json:"user"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if !deviceapi.ValidPackage(p.Package) || !deviceapi.ValidProfileUser(p.User) {
			return nil, rejected()
		}
		s.apps.mu.Lock()
		defer s.apps.mu.Unlock()
		files, ok := s.apps.files[appDataKey(p.Package, p.User)]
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
	s.handlers["appdata.delete"] = func(c *Call) (any, error) {
		var p struct{ Package, Part, Path string }
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.apps.mu.Lock()
		defer s.apps.mu.Unlock()
		full := p.Part + "/" + p.Path
		if _, ok := s.apps.files[p.Package][full]; !ok {
			return nil, notFound()
		}
		delete(s.apps.files[p.Package], full)
		return map[string]any{"deleted": true}, nil
	}
	s.sockets["appdata"] = s.serveAppData
}

func (s *Server) serveAppData(conn net.Conn) {
	br := bufio.NewReader(conn)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var h struct {
		Op      string `json:"op"`
		Package string `json:"package"`
		User    int    `json:"user"`
		Part    string `json:"part"`
		Path    string `json:"path"`
		Offset  int64  `json:"offset"`
		Size    *int64 `json:"size"`
	}
	if json.Unmarshal(line, &h) == nil && (h.Op == "export" || h.Op == "import") {
		s.moveAppData(conn, br, line)
		return
	}
	if json.Unmarshal(line, &h) != nil || (h.Op != "read" && h.Op != "write") || !deviceapi.ValidProfileUser(h.User) {
		refuse(conn, "bad_params")
		return
	}
	full := h.Part + "/" + h.Path
	if h.Op == "write" {
		s.writeAppData(conn, br, appDataKey(h.Package, h.User), full, h.Size)
		return
	}
	s.apps.mu.Lock()
	data, ok := s.apps.files[appDataKey(h.Package, h.User)][full]
	data = bytes.Clone(data)
	s.apps.mu.Unlock()
	if !ok {
		refuse(conn, "not_found")
		return
	}
	total := int64(len(data))
	off := min(max(0, h.Offset), total)
	n := total - off
	if h.Size != nil && *h.Size >= 0 && *h.Size < n {
		n = *h.Size
	}
	hdr, _ := json.Marshal(map[string]any{"ok": true, "part": h.Part, "path": h.Path, "size": n, "total": total, "offset": off})
	if _, err := conn.Write(append(hdr, '\n')); err != nil {
		return
	}
	_, _ = conn.Write(data[off : off+n])
}

func (s *Server) writeAppData(conn net.Conn, r io.Reader, key, full string, size *int64) {
	if size == nil || *size < 0 || *size > 16<<20 {
		refuse(conn, "bad_params")
		return
	}
	if _, err := io.WriteString(conn, `{"ok":true}`+"\n"); err != nil {
		return
	}
	data := make([]byte, *size)
	if _, err := io.ReadFull(r, data); err != nil {
		return
	}
	s.apps.mu.Lock()
	if s.apps.files[key] == nil {
		s.apps.files[key] = map[string][]byte{}
	}
	s.apps.files[key][full] = data
	s.apps.mu.Unlock()
	sum := sha256.Sum256(data)
	b, _ := json.Marshal(map[string]any{"ok": true, "size": len(data), "total": len(data), "sha256": hex.EncodeToString(sum[:])})
	_, _ = conn.Write(append(b, '\n'))
}

// AppData is a file of an app as it is now.
func (s *Server) AppData(pkg, path string) ([]byte, bool) {
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	b, ok := s.apps.files[pkg][path]
	return bytes.Clone(b), ok
}
