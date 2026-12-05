package agentdata

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/store/db"

	"modernc.org/sqlite"
)

var (
	ErrInvalid  = errors.New("agentdata: invalid request")
	ErrDenied   = errors.New("agentdata: statement not allowed")
	ErrTooLarge = errors.New("agentdata: limit exceeded")
	ErrNotFound = errors.New("agentdata: not found")
	ErrFailed   = errors.New("agentdata: statement failed")
)

const (
	MaxOwnerBytes  = 64 << 20
	MaxFiles       = 16
	MaxRows        = 1000
	MaxCellBytes   = 64 << 10
	MaxResultBytes = 4 << 20
	MaxSQLBytes    = 100_000
	MaxOpen        = 32
	StmtTimeout    = 5 * time.Second
)

type Mode int32

const (
	ModeRead Mode = iota
	ModeWrite
	ModeData
	modeCopy
)

type Owner struct {
	Kind string `json:"kind" enum:"skill,task,agent,upload"`
	ID   string `json:"id"`
}

func (o Owner) String() string { return o.Kind + ":" + o.ID }

func ParseOwner(s string) (Owner, error) {
	k, id, ok := strings.Cut(s, ":")
	o := Owner{Kind: k, ID: id}
	if !ok || !o.Valid() {
		return Owner{}, ErrInvalid
	}
	return o, nil
}

func (o Owner) Valid() bool {
	if o.Kind != "skill" && o.Kind != "task" && o.Kind != "agent" && o.Kind != "upload" {
		return false
	}
	return validName(o.ID, 64, "abcdefghijklmnopqrstuvwxyz0123456789-_")
}

func validName(s string, n int, chars string) bool {
	if s == "" || len(s) > n || s[0] == '-' || s[0] == '_' {
		return false
	}
	return strings.Trim(s, chars) == ""
}

func ValidFile(f string) bool { return validName(f, 40, "abcdefghijklmnopqrstuvwxyz0123456789_") }

type conn struct {
	mu   sync.Mutex
	db   *sql.DB
	c    *sql.Conn
	mode atomic.Int32
	used time.Time
}

type Store struct {
	dir  string
	now  func() time.Time
	mu   sync.Mutex
	open map[string]*conn

	policies *db.Queries
}

func New(dir string, now func() time.Time) *Store {
	return &Store{dir: dir, now: now, open: map[string]*conn{}}
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for k, c := range s.open {
		errs = append(errs, c.close())
		delete(s.open, k)
	}
	return errors.Join(errs...)
}

func (c *conn) close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.c.Close()
	return c.db.Close()
}

func (s *Store) path(o Owner, file string) string {
	return filepath.Join(s.dir, o.Kind, o.ID, file+".db")
}

func authorizer(c *conn) sqlite.AuthorizerFn {
	return func(action sqlite.AuthorizerActionCode, arg1, _, _, _ string) sqlite.AuthorizerReturnCode {
		mode := Mode(c.mode.Load())
		if mode == modeCopy {
			return sqlite.AuthorizerOK
		}
		switch action {
		case sqlite.AuthSelect, sqlite.AuthRead, sqlite.AuthRecursive:
			return sqlite.AuthorizerOK
		case sqlite.AuthFunction:
			if strings.EqualFold(arg1, "load_extension") || strings.HasPrefix(strings.ToLower(arg1), "fts3_tokenizer") {
				return sqlite.AuthorizerDeny
			}
			return sqlite.AuthorizerOK
		case sqlite.AuthPragma:
			switch strings.ToLower(arg1) {
			case "table_info", "table_xinfo", "index_list", "index_info", "table_list", "foreign_key_list":
				return sqlite.AuthorizerOK
			}
			return sqlite.AuthorizerDeny
		case sqlite.AuthInsert, sqlite.AuthUpdate, sqlite.AuthDelete:
			if mode == ModeRead {
				return sqlite.AuthorizerDeny
			}
			return sqlite.AuthorizerOK
		case sqlite.AuthCreateTable, sqlite.AuthCreateIndex, sqlite.AuthDropTable, sqlite.AuthDropIndex,
			sqlite.AuthAlterTable, sqlite.AuthCreateView, sqlite.AuthDropView, sqlite.AuthCreateTrigger, sqlite.AuthDropTrigger,
			sqlite.AuthReindex, sqlite.AuthAnalyze:
			if mode == ModeWrite {
				return sqlite.AuthorizerOK
			}
			return sqlite.AuthorizerDeny
		}
		return sqlite.AuthorizerDeny
	}
}

func (s *Store) conn(ctx context.Context, o Owner, file string, create bool) (*conn, error) {
	if !o.Valid() || !ValidFile(file) {
		return nil, ErrInvalid
	}
	key := o.String() + "/" + file
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.open[key]; ok {
		c.used = s.now()
		return c, nil
	}
	p := s.path(o, file)
	if _, err := os.Stat(p); err != nil {
		if !create {
			return nil, ErrNotFound
		}
		files, _ := s.files(o)
		if len(files) >= MaxFiles {
			return nil, fmt.Errorf("%w: files", ErrTooLarge)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return nil, ErrFailed
		}
	}
	if len(s.open) >= MaxOpen {
		var oldest string
		for k, c := range s.open {
			if oldest == "" || c.used.Before(s.open[oldest].used) {
				oldest = k
			}
		}
		_ = s.open[oldest].close()
		delete(s.open, oldest)
	}
	dsn := "file:" + p + fmt.Sprintf("?_pragma=journal_mode(WAL)&_pragma=busy_timeout(2000)&_pragma=max_page_count(%d)&_pragma=trusted_schema(0)", maxPages(p))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, ErrFailed
	}
	db.SetMaxOpenConns(1)
	sc, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, ErrFailed
	}
	c := &conn{db: db, c: sc, used: s.now()}
	_, _ = sqlite.Limit(sc, 7, 0)
	_, _ = sqlite.Limit(sc, 0, MaxCellBytes*16)
	_, _ = sqlite.Limit(sc, 1, MaxSQLBytes)
	err = sc.Raw(func(dc any) error {
		r, ok := dc.(sqlite.AuthorizerRegisterer)
		if !ok {
			return ErrFailed
		}
		return r.RegisterAuthorizer(authorizer(c))
	})
	if err != nil {
		_ = sc.Close()
		_ = db.Close()
		return nil, ErrFailed
	}
	s.open[key] = c
	return c, nil
}

type ExecResult struct {
	RowsAffected int64 `json:"rowsAffected"`
	LastInsertID int64 `json:"lastInsertId"`
}

type Result struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
}

func checkSQL(q string, args []any) error {
	if q == "" || len(q) > MaxSQLBytes || !utf8.ValidString(q) || len(args) > 100 {
		return ErrInvalid
	}
	if strings.Contains(strings.ToUpper(q), "VACUUM") {
		return ErrDenied
	}
	for _, a := range args {
		switch v := a.(type) {
		case nil, bool, int, int64, float64:
		case string:
			if len(v) > MaxCellBytes*16 {
				return ErrTooLarge
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}

func normArgs(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		if b, ok := a.(bool); ok {
			if b {
				out[i] = int64(1)
			} else {
				out[i] = int64(0)
			}
			continue
		}
		out[i] = a
	}
	return out
}

func (s *Store) Exec(ctx context.Context, o Owner, file, q string, args []any, mode Mode) (ExecResult, error) {
	if err := checkSQL(q, args); err != nil {
		return ExecResult{}, err
	}
	mode, err := s.allowed(ctx, o, mode)
	if err != nil {
		return ExecResult{}, err
	}
	return s.exec(ctx, o, file, q, args, mode)
}

func (s *Store) exec(ctx context.Context, o Owner, file, q string, args []any, mode Mode) (ExecResult, error) {
	if mode != ModeRead {
		if used, _ := s.Size(o); used > MaxOwnerBytes {
			return ExecResult{}, fmt.Errorf("%w: storage", ErrTooLarge)
		}
	}
	c, err := s.conn(ctx, o, file, mode != ModeRead)
	if err != nil {
		return ExecResult{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mode.Store(int32(mode))
	ctx, cancel := context.WithTimeout(ctx, StmtTimeout)
	defer cancel()
	r, err := c.c.ExecContext(ctx, q, normArgs(args)...)
	if err != nil {
		return ExecResult{}, mapErr(err)
	}
	ra, _ := r.RowsAffected()
	id, _ := r.LastInsertId()
	return ExecResult{RowsAffected: ra, LastInsertID: id}, nil
}

func mapErr(err error) error {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "not authorized"):
		return ErrDenied
	case strings.Contains(msg, "full") || strings.Contains(msg, "too big"):
		return ErrTooLarge
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "interrupt"):
		return fmt.Errorf("%w: time limit", ErrTooLarge)
	}
	return ErrFailed
}

func (s *Store) Query(ctx context.Context, o Owner, file, q string, args []any, mode Mode) (Result, error) {
	if err := checkSQL(q, args); err != nil {
		return Result{}, err
	}
	mode, err := s.allowed(ctx, o, mode)
	if err != nil {
		return Result{}, err
	}
	c, err := s.conn(ctx, o, file, mode != ModeRead)
	if err != nil {
		return Result{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mode.Store(int32(mode))
	ctx, cancel := context.WithTimeout(ctx, StmtTimeout)
	defer cancel()
	rows, err := c.c.QueryContext(ctx, q, normArgs(args)...)
	if err != nil {
		return Result{}, mapErr(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	res := Result{Columns: cols, Rows: [][]any{}}
	total := 0
	for rows.Next() {
		if len(res.Rows) >= MaxRows || total > MaxResultBytes {
			res.Truncated = true
			break
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return Result{}, ErrFailed
		}
		for i, v := range vals {
			vals[i], total = cell(v, total)
		}
		res.Rows = append(res.Rows, vals)
	}
	if err := rows.Err(); err != nil {
		return Result{}, mapErr(err)
	}
	return res, nil
}

type Blob struct {
	Blob int `json:"$blob"`
}

func cell(v any, total int) (any, int) {
	switch x := v.(type) {
	case []byte:
		return Blob{Blob: len(x)}, total + 16
	case string:
		if len(x) > MaxCellBytes {
			x = strings.ToValidUTF8(x[:MaxCellBytes], "")
		}
		return x, total + len(x)
	case time.Time:
		return x.Unix(), total + 8
	}
	return v, total + 8
}

type FileInfo struct {
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	ModTime       int64  `json:"modTime"`
	SchemaVersion int64  `json:"schemaVersion"`
}

type OwnerInfo struct {
	Owner Owner      `json:"owner"`
	Files []FileInfo `json:"files"`
	Size  int64      `json:"size"`
}

func (s *Store) files(o Owner) ([]FileInfo, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, o.Kind, o.ID))
	if errors.Is(err, fs.ErrNotExist) {
		return []FileInfo{}, nil
	}
	if err != nil {
		return nil, ErrFailed
	}
	out := []FileInfo{}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".db")
		if !ok || !ValidFile(name) || !e.Type().IsRegular() {
			continue
		}
		out = append(out, s.fileInfo(o, name))
	}
	slices.SortFunc(out, func(a, b FileInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *Store) Size(o Owner) (int64, error) {
	fs, err := s.files(o)
	var n int64
	for _, f := range fs {
		n += f.Size
	}
	return n, err
}

func (s *Store) Owners() ([]OwnerInfo, error) {
	out := []OwnerInfo{}
	for _, kind := range []string{"agent", "skill", "task", "upload"} {
		entries, err := os.ReadDir(filepath.Join(s.dir, kind))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, ErrFailed
		}
		for _, e := range entries {
			o := Owner{Kind: kind, ID: e.Name()}
			if !e.IsDir() || !o.Valid() {
				continue
			}
			files, err := s.files(o)
			if err != nil {
				return nil, err
			}
			if len(files) == 0 {
				continue
			}
			info := OwnerInfo{Owner: o, Files: files}
			for _, f := range files {
				info.Size += f.Size
			}
			out = append(out, info)
			if len(out) >= 1000 {
				return out, nil
			}
		}
	}
	return out, nil
}

func (s *Store) Reset(o Owner) error {
	if !o.Valid() {
		return ErrInvalid
	}
	s.mu.Lock()
	prefix := o.String() + "/"
	for k, c := range s.open {
		if strings.HasPrefix(k, prefix) {
			_ = c.close()
			delete(s.open, k)
		}
	}
	s.mu.Unlock()
	if err := os.RemoveAll(filepath.Join(s.dir, o.Kind, o.ID)); err != nil {
		return ErrFailed
	}
	return nil
}

func maxPages(path string) int {
	page := 4096
	if f, err := os.Open(path); err == nil {
		h := make([]byte, headerSize)
		if _, err := io.ReadFull(f, h); err == nil && string(h[:16]) == sqliteMagic {
			switch v := int(binary.BigEndian.Uint16(h[16:18])); {
			case v == 1:
				page = 65536
			case v >= 512 && v&(v-1) == 0:
				page = v
			}
		}
		_ = f.Close()
	}
	return MaxOwnerBytes / page
}
