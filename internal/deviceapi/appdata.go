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
	maxAppDataReply = 4 << 10
)

type AppDatabase struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	WAL   bool   `json:"wal"`
}

type AppDataExport struct {
	Package string
	Parts   []string
	Cache   bool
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
	if !ValidPackage(pkg) {
		return nil, ErrInvalid
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "appdata.databases", map[string]string{"package": pkg}, &raw); err != nil {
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

func DecodeAppDataReply(line []byte) error {
	var w struct {
		OK    *bool `json:"ok"`
		Error *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if len(line) > maxAppDataReply || json.Unmarshal(line, &w) != nil || w.OK == nil {
		return ErrProtocol
	}
	if !*w.OK {
		code := "internal"
		if w.Error != nil && validCode(w.Error.Code) {
			code = w.Error.Code
		}
		return &Error{Code: code}
	}
	return nil
}

func (e AppDataExport) Validate() error {
	if !ValidPackage(e.Package) || len(e.Parts) > 4 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, p := range e.Parts {
		switch p {
		case "data", "user_de", "external", "obb":
		default:
			return ErrInvalid
		}
		if seen[p] {
			return ErrInvalid
		}
		seen[p] = true
	}
	return nil
}

func ExportAppData(ctx context.Context, conn io.ReadWriter, e AppDataExport) (io.Reader, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	cancelOnDone(ctx, conn)
	head := map[string]any{"op": "export", "package": e.Package}
	if len(e.Parts) > 0 {
		head["parts"] = e.Parts
	}
	if e.Cache {
		head["cache"] = true
	}
	b, _ := json.Marshal(head)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return nil, ErrClosed
	}
	br := bufio.NewReaderSize(conn, 32<<10)
	line, err := readLine(br, maxAppDataReply)
	if err != nil {
		return nil, classify(err)
	}
	if err := DecodeAppDataReply(line); err != nil {
		return nil, err
	}
	return br, nil
}
