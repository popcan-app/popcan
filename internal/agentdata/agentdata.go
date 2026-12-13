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

	"github.com/popcan-app/popcan/internal/sqlview"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrInvalid  = sqlview.ErrInvalid
	ErrDenied   = sqlview.ErrDenied
	ErrTooLarge = sqlview.ErrTooLarge
	ErrNotFound = sqlview.ErrNotFound
	ErrFailed   = sqlview.ErrFailed
)

const (
	MaxOwnerBytes  = 64 << 20
	MaxFiles       = 16
	MaxRows        = sqlview.MaxRows
	MaxCellBytes   = sqlview.MaxCellBytes
	MaxResultBytes = sqlview.MaxResultBytes
	MaxSQLBytes    = sqlview.MaxSQLBytes
	MaxOpen        = 32
	StmtTimeout    = sqlview.StmtTimeout
)

type Mode = sqlview.Mode

const (
	ModeRead  = sqlview.ModeRead
	ModeWrite = sqlview.ModeWrite
	ModeData  = sqlview.ModeData
	modeCopy  = sqlview.ModeCopy
)

type (
	Result = sqlview.Result
	Blob   = sqlview.Blob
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
		return Owner{}, fmt.Errorf("%w: owner %q is not kind:id with kind skill, task, agent or upload and an id of 1-64 characters a-z, 0-9, - and _", ErrInvalid, truncName(s))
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

func FileError(f string) error {
	hint := ""
	if base, ext, ok := strings.Cut(f, "."); ok && ValidFile(base) {
		hint = fmt.Sprintf(" (drop %q: the file is stored as %s.db)", "."+ext, base)
	}
	return fmt.Errorf("%w: database name %q is not allowed; use a bare name of 1-40 characters a-z, 0-9 and _, not starting with _, with no extension, like \"main\"%s", ErrInvalid, truncName(f), hint)
}

func truncName(s string) string {
	if len(s) > 64 {
		return s[:64] + "…"
	}
	return s
}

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

func (s *Store) conn(ctx context.Context, o Owner, file string, create bool) (*conn, error) {
	if !o.Valid() {
		return nil, fmt.Errorf("%w: owner %s", ErrInvalid, truncName(o.String()))
	}
	if !ValidFile(file) {
		return nil, FileError(file)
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
	if err := sqlview.Configure(sc, func() Mode { return Mode(c.mode.Load()) }); err != nil {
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

func (s *Store) Exec(ctx context.Context, o Owner, file, q string, args []any, mode Mode) (ExecResult, error) {
	if err := sqlview.CheckSQL(q, args); err != nil {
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
	r, err := c.c.ExecContext(ctx, q, sqlview.NormArgs(args)...)
	if err != nil {
		return ExecResult{}, sqlview.MapErr(err)
	}
	ra, _ := r.RowsAffected()
	id, _ := r.LastInsertId()
	return ExecResult{RowsAffected: ra, LastInsertID: id}, nil
}

func (s *Store) Query(ctx context.Context, o Owner, file, q string, args []any, mode Mode) (Result, error) {
	if err := sqlview.CheckSQL(q, args); err != nil {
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
	return sqlview.Query(ctx, c.c, q, args, sqlview.Options{})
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

// Files lists an owner's databases with their sizes.
func (s *Store) Files(o Owner) ([]FileInfo, error) {
	if !o.Valid() {
		return nil, ErrInvalid
	}
	return s.files(o)
}

func (s *Store) closeOwner(o Owner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := o.String() + "/"
	for k, c := range s.open {
		if strings.HasPrefix(k, prefix) {
			_ = c.close()
			delete(s.open, k)
		}
	}
}

// Rename moves an owner's folder to another id of the same kind (a skill renamed after its
// app). Nothing happens when the old folder is gone or the new one exists.
func (s *Store) Rename(from, to Owner) error {
	if !from.Valid() || !to.Valid() || from.Kind != to.Kind {
		return ErrInvalid
	}
	s.closeOwner(from)
	src, dst := filepath.Join(s.dir, from.Kind, from.ID), filepath.Join(s.dir, to.Kind, to.ID)
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if err := os.Rename(src, dst); err != nil {
		return ErrFailed
	}
	return nil
}

// DeleteOwner deletes an owner's databases and its policy.
func (s *Store) DeleteOwner(ctx context.Context, o Owner) error {
	if err := s.Reset(o); err != nil {
		return err
	}
	if s.policies != nil {
		if err := s.policies.DeleteAgentDataPolicy(ctx, o.String()); err != nil {
			return ErrFailed
		}
	}
	return nil
}
