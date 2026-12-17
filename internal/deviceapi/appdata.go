package deviceapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
)

const (
	MaxAppDatabases = 200
	MaxAppDataPath  = 1024
	MaxProfileUser  = 999
	maxAppDataReply = 4 << 10
)

func ValidProfileUser(user int) bool {
	return user >= 0 && user <= MaxProfileUser
}

type AppDatabase struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	WAL   bool   `json:"wal"`
}

type AppDataRead struct {
	Package string
	User    int
	Path    string
	Offset  int64
	Size    int64
}

type AppDataReadInfo struct {
	Size   int64
	Total  int64
	Offset int64
}

func ValidAppDataPath(p string) bool {
	if p == "" || len(p) > MaxAppDataPath {
		return false
	}
	part, rest, ok := strings.Cut(p, "/")
	if !ok || (part != "data" && part != "user_de") {
		return false
	}
	for seg := range strings.SplitSeq(rest, "/") {
		if !ValidFileName(seg) {
			return false
		}
	}
	return true
}

func (c *Client) AppDatabases(ctx context.Context, pkg string) ([]AppDatabase, error) {
	return c.AppDatabasesUser(ctx, pkg, 0)
}

func (c *Client) AppDatabasesUser(ctx context.Context, pkg string, user int) ([]AppDatabase, error) {
	if !ValidPackage(pkg) || !ValidProfileUser(user) {
		return nil, ErrInvalid
	}
	p := map[string]any{"package": pkg}
	if user > 0 {
		p["user"] = user
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "appdata.databases", p, &raw); err != nil {
		return nil, err
	}
	return DecodeAppDatabases(raw, pkg)
}

func DecodeAppDatabases(data []byte, pkg string) ([]AppDatabase, error) {
	var w struct {
		Package   string        `json:"package"`
		Databases []AppDatabase `json:"databases"`
	}
	if json.Unmarshal(data, &w) != nil || (w.Package != "" && w.Package != pkg) {
		return nil, ErrProtocol
	}
	out := make([]AppDatabase, 0, min(len(w.Databases), MaxAppDatabases))
	seen := map[string]bool{}
	for _, d := range w.Databases {
		if len(out) >= MaxAppDatabases {
			break
		}
		if !ValidAppDataPath(d.Path) || seen[d.Path] {
			continue
		}
		seen[d.Path] = true
		if d.Size < 0 || d.Size > MaxFileSize {
			d.Size = 0
		}
		if d.Mtime < 0 || d.Mtime > 1<<45 {
			d.Mtime = 0
		}
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b AppDatabase) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

func (r AppDataRead) Validate() error {
	if !ValidPackage(r.Package) || !ValidProfileUser(r.User) || !ValidAppDataPath(r.Path) ||
		r.Offset < 0 || r.Offset > MaxFileSize || r.Size < 0 || r.Size > MaxFileSize {
		return ErrInvalid
	}
	return nil
}

func ReadAppDataFile(ctx context.Context, conn io.ReadWriter, r AppDataRead) (AppDataReadInfo, io.Reader, error) {
	if err := r.Validate(); err != nil {
		return AppDataReadInfo{}, nil, err
	}
	part, rel, ok := strings.Cut(r.Path, "/")
	if !ok {
		return AppDataReadInfo{}, nil, ErrInvalid
	}
	cancelOnDone(ctx, conn)
	head := map[string]any{"op": "read", "package": r.Package, "part": part, "path": rel}
	if r.User > 0 {
		head["user"] = r.User
	}
	if r.Offset > 0 {
		head["offset"] = r.Offset
	}
	if r.Size > 0 {
		head["size"] = r.Size
	}
	b, _ := json.Marshal(head)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return AppDataReadInfo{}, nil, ErrClosed
	}
	br := bufio.NewReaderSize(conn, 32<<10)
	line, err := readLine(br, maxAppDataReply)
	if err != nil {
		return AppDataReadInfo{}, nil, classify(err)
	}
	rep, err := DecodeFileReply(line)
	if err != nil {
		return AppDataReadInfo{}, nil, err
	}
	if rep.Offset != r.Offset || (r.Size > 0 && rep.Size > r.Size) || rep.Total < rep.Offset+rep.Size {
		return AppDataReadInfo{}, nil, ErrProtocol
	}
	return AppDataReadInfo{Size: rep.Size, Total: rep.Total, Offset: rep.Offset}, &exactReader{r: br, left: rep.Size}, nil
}

// WriteAppDataFile replaces one file of an app with size bytes of body.
func WriteAppDataFile(ctx context.Context, conn io.ReadWriter, pkg, path string, size int64, body io.Reader) error {
	if !ValidPackage(pkg) || !ValidAppDataPath(path) || size < 0 || size > MaxFileSize {
		return ErrInvalid
	}
	defer cancelOnDone(ctx, conn)()
	part, rel, _ := strings.Cut(path, "/")
	_, err := sendFile(ctx, conn, map[string]any{"op": "write", "package": pkg, "part": part, "path": rel, "size": size, "mkdirs": true}, size, body)
	return err
}

func (c *Client) DeleteAppDataFile(ctx context.Context, pkg, path string) error {
	if !ValidPackage(pkg) || !ValidAppDataPath(path) {
		return ErrInvalid
	}
	part, rel, _ := strings.Cut(path, "/")
	return c.Call(ctx, "appdata.delete", map[string]any{"package": pkg, "part": part, "path": rel}, nil)
}

const (
	MaxQueryRows    = 5000
	MaxQueryColumns = 100
	MaxQueryBytes   = 1 << 20
	MaxQuerySQL     = 64 << 10
	MaxQueryCell    = 64 << 10
	MaxQueryTimeout = 1000
)

type AppQuery struct {
	Package   string `json:"package"`
	User      int    `json:"user,omitempty"`
	DB        string `json:"db"`
	SQL       string `json:"sql"`
	MaxRows   int    `json:"maxRows"`
	TimeoutMs int    `json:"timeoutMs"`
}

type AppQueryResult struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
	Immutable bool     `json:"immutable"`
}

func (q AppQuery) Validate() error {
	if !ValidPackage(q.Package) || !ValidProfileUser(q.User) || !ValidAppDataPath(q.DB) || q.SQL == "" || len(q.SQL) > MaxQuerySQL ||
		strings.ContainsRune(q.SQL, 0) || q.MaxRows < 1 || q.MaxRows > MaxQueryRows || q.TimeoutMs < 1 || q.TimeoutMs > MaxQueryTimeout {
		return ErrInvalid
	}
	return nil
}

func (c *Client) AppQuery(ctx context.Context, q AppQuery) (AppQueryResult, error) {
	if err := q.Validate(); err != nil {
		return AppQueryResult{}, err
	}
	p := map[string]any{"package": q.Package, "db": q.DB, "sql": q.SQL, "readOnly": true, "maxRows": q.MaxRows, "maxBytes": MaxQueryBytes, "timeoutMs": q.TimeoutMs}
	if q.User > 0 {
		p["user"] = q.User
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "appdata.query", p, &raw); err != nil {
		return AppQueryResult{}, err
	}
	return DecodeAppQuery(raw, q.MaxRows)
}

// DecodeAppQuery keeps scalar cells only: numbers stay json.Number, strings are cut to
// MaxQueryCell on a rune boundary, anything else becomes null.
func DecodeAppQuery(data []byte, maxRows int) (AppQueryResult, error) {
	var w struct {
		Columns   []string            `json:"columns"`
		Rows      [][]json.RawMessage `json:"rows"`
		Truncated bool                `json:"truncated"`
		Immutable bool                `json:"immutable"`
	}
	if len(data) > MaxQueryBytes*2 || json.Unmarshal(data, &w) != nil || len(w.Columns) > MaxQueryColumns {
		return AppQueryResult{}, ErrProtocol
	}
	maxRows = min(max(maxRows, 0), MaxQueryRows)
	out := AppQueryResult{Columns: make([]string, len(w.Columns)), Rows: make([][]any, 0, min(len(w.Rows), maxRows)), Truncated: w.Truncated, Immutable: w.Immutable}
	for i, c := range w.Columns {
		out.Columns[i] = cutString(c, 256)
	}
	for _, r := range w.Rows {
		if len(out.Rows) >= maxRows {
			out.Truncated = true
			break
		}
		row := make([]any, len(w.Columns))
		for i := range min(len(r), len(row)) {
			row[i] = decodeCell(r[i])
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

func decodeCell(raw json.RawMessage) any {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	switch x := v.(type) {
	case json.Number, bool:
		return x
	case string:
		return cutString(x, MaxQueryCell)
	}
	return nil
}

func cutString(s string, n int) string {
	if len(s) > n {
		s = s[:n]
	}
	return strings.ToValidUTF8(s, "")
}
