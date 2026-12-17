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

	"github.com/popcan-app/popcan/internal/sqlview"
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
	defer s.release(c)
	ctx, cancel := context.WithTimeout(ctx, StmtTimeout)
	defer cancel()
	var out ExecResult
	wrote, err := c.write(ctx, mode, func(ctx context.Context, w *sql.Conn) error {
		r, err := w.ExecContext(ctx, q, sqlview.NormArgs(args)...)
		if err != nil {
			return sqlview.MapErr(err)
		}
		out.RowsAffected, _ = r.RowsAffected()
		out.LastInsertID, _ = r.LastInsertId()
		return nil
	})
	s.told(o, wrote, err)
	if err != nil {
		return ExecResult{}, err
	}
	return out, nil
}

// Query answers from a reader, so it never waits for a write. A statement that writes and returns rows runs on the writer.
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
	defer s.release(c)
	out, err := c.read(ctx, q, args)
	if mode == ModeRead || !errors.Is(err, ErrDenied) {
		return out, err
	}
	if used, _ := s.Size(o); used > MaxOwnerBytes {
		return Result{}, fmt.Errorf("%w: storage", ErrTooLarge)
	}
	ctx, cancel := context.WithTimeout(ctx, StmtTimeout)
	defer cancel()
	wrote, err := c.write(ctx, mode, func(ctx context.Context, w *sql.Conn) error {
		out, err = sqlview.Query(ctx, w, q, args, sqlview.Options{})
		return err
	})
	s.told(o, wrote, err)
	if err != nil {
		return Result{}, err
	}
	return out, nil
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
	defer s.freeze(o)()
	if err := os.RemoveAll(filepath.Join(s.dir, o.Kind, o.ID)); err != nil {
		return ErrFailed
	}
	s.told(o, true, nil)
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

// Rename moves an owner's folder to another id of the same kind (a skill renamed after its
// app). Nothing happens when the old folder is gone or the new one exists.
func (s *Store) Rename(from, to Owner) error {
	if !from.Valid() || !to.Valid() || from.Kind != to.Kind {
		return ErrInvalid
	}
	defer s.freeze(from)()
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
