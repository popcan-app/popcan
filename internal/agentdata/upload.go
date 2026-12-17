package agentdata

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/sqlview"
)

var ErrNotSQLite = errors.New("agentdata: not an SQLite database")

const (
	MaxUploadBytes   = MaxOwnerBytes
	MinUploadBytes   = 512
	MaxSchemaEntries = 1000
	CheckTimeout     = 20 * time.Second
	headerSize       = 100
	sqliteMagic      = "SQLite format 3\x00"
)

var Uploads = Owner{Kind: "upload", ID: "owner"}

func CheckHeader(h []byte, size int64) error {
	if len(h) < headerSize || size < MinUploadBytes || string(h[:16]) != sqliteMagic {
		return ErrNotSQLite
	}
	page := int64(binary.BigEndian.Uint16(h[16:18]))
	if page == 1 {
		page = 65536
	}
	if page < 512 || page > 65536 || page&(page-1) != 0 {
		return ErrNotSQLite
	}
	if size%page != 0 {
		return ErrNotSQLite
	}
	if h[18] < 1 || h[18] > 2 || h[19] < 1 || h[19] > 2 {
		return ErrNotSQLite
	}
	if int64(h[20]) >= page-480 || h[21] != 64 || h[22] != 32 || h[23] != 32 {
		return ErrNotSQLite
	}
	if v := binary.BigEndian.Uint32(h[44:48]); v > 4 {
		return ErrNotSQLite
	}
	if v := binary.BigEndian.Uint32(h[56:60]); v > 3 {
		return ErrNotSQLite
	}
	pages := int64(binary.BigEndian.Uint32(h[28:32]))
	valid := binary.BigEndian.Uint32(h[92:96]) == binary.BigEndian.Uint32(h[24:28])
	if valid && pages != 0 && pages*page != size {
		return ErrNotSQLite
	}
	return nil
}

func UploadName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	lower := strings.ToLower(name)
	for _, ext := range []string{".sqlite3", ".sqlite", ".db3", ".db"} {
		if strings.HasSuffix(lower, ext) {
			lower = lower[:len(lower)-len(ext)]
			break
		}
	}
	var b strings.Builder
	under := false
	for _, r := range lower {
		if b.Len() >= 32 {
			break
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			under = false
			continue
		}
		if !under && b.Len() > 0 {
			b.WriteByte('_')
			under = true
		}
	}
	out := strings.TrimRight(b.String(), "_")
	if out == "" {
		return "database"
	}
	return out
}

func (s *Store) Import(ctx context.Context, name string, r io.Reader, size int64) (FileInfo, error) {
	if size < MinUploadBytes {
		return FileInfo{}, ErrNotSQLite
	}
	if size > MaxUploadBytes {
		return FileInfo{}, fmt.Errorf("%w: upload", ErrTooLarge)
	}
	if err := s.room(Uploads, size); err != nil {
		return FileInfo{}, err
	}
	tmpDir := filepath.Join(s.dir, ".incoming")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return FileInfo{}, ErrFailed
	}
	f, err := os.CreateTemp(tmpDir, "upload-*.db")
	if err != nil {
		return FileInfo{}, ErrFailed
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	n, err := io.Copy(f, io.LimitReader(r, size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return FileInfo{}, ErrFailed
	}
	if n != size {
		return FileInfo{}, ErrNotSQLite
	}
	if err := checkFile(ctx, tmp, size); err != nil {
		return FileInfo{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.room(Uploads, size); err != nil {
		return FileInfo{}, err
	}
	file, err := s.freeName(Uploads, UploadName(name))
	if err != nil {
		return FileInfo{}, err
	}
	dst := s.path(Uploads, file)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return FileInfo{}, ErrFailed
	}
	if err := os.Rename(tmp, dst); err != nil {
		return FileInfo{}, ErrFailed
	}
	return s.fileInfo(Uploads, file), nil
}

func (s *Store) room(o Owner, size int64) error {
	files, err := s.files(o)
	if err != nil {
		return err
	}
	if len(files) >= MaxFiles {
		return fmt.Errorf("%w: files", ErrTooLarge)
	}
	var used int64
	for _, f := range files {
		used += f.Size
	}
	if used+size > MaxOwnerBytes {
		return fmt.Errorf("%w: storage", ErrTooLarge)
	}
	return nil
}

func (s *Store) freeName(o Owner, base string) (string, error) {
	for i := 1; i <= MaxFiles+1; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s_%d", base, i)
		}
		if !ValidFile(name) {
			return "", ErrInvalid
		}
		if _, err := os.Lstat(s.path(o, name)); errors.Is(err, os.ErrNotExist) {
			return name, nil
		}
	}
	return "", fmt.Errorf("%w: files", ErrTooLarge)
}

func checkFile(ctx context.Context, path string, size int64) error {
	f, err := os.Open(path)
	if err != nil {
		return ErrFailed
	}
	h := make([]byte, headerSize)
	_, err = io.ReadFull(f, h)
	_ = f.Close()
	if err != nil {
		return ErrNotSQLite
	}
	if err := CheckHeader(h, size); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&immutable=1&_pragma=trusted_schema(0)&_pragma=query_only(1)&_pragma=cell_size_check(1)")
	if err != nil {
		return ErrFailed
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	c, err := db.Conn(ctx)
	if err != nil {
		return ErrNotSQLite
	}
	defer c.Close()
	_, _ = sqlite.Limit(c, 7, 0)
	var ok string
	if err := c.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&ok); err != nil || ok != "ok" {
		return ErrNotSQLite
	}
	rows, err := c.QueryContext(ctx, "SELECT type, COALESCE(sql, '') FROM sqlite_schema LIMIT ?", MaxSchemaEntries+1)
	if err != nil {
		return ErrNotSQLite
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var kind, stmt string
		if err := rows.Scan(&kind, &stmt); err != nil {
			return ErrNotSQLite
		}
		if count++; count > MaxSchemaEntries {
			return fmt.Errorf("%w: schema", ErrTooLarge)
		}
		upper := strings.ToUpper(strings.Join(strings.Fields(stmt), " "))
		if kind == "trigger" || strings.HasPrefix(upper, "CREATE VIRTUAL TABLE") {
			return ErrDenied
		}
	}
	if rows.Err() != nil {
		return ErrNotSQLite
	}
	return nil
}

func (s *Store) fileInfo(o Owner, name string) FileInfo {
	info := FileInfo{Name: name}
	p := s.path(o, name)
	for _, suffix := range []string{"", "-wal"} {
		if st, err := os.Stat(p + suffix); err == nil {
			info.Size += st.Size()
			info.ModTime = max(info.ModTime, st.ModTime().Unix())
		}
	}
	if f, err := os.Open(p); err == nil {
		h := make([]byte, headerSize)
		if _, err := io.ReadFull(f, h); err == nil && string(h[:16]) == sqliteMagic {
			info.SchemaVersion = int64(int32(binary.BigEndian.Uint32(h[60:64])))
		}
		_ = f.Close()
	}
	return info
}

func (s *Store) copyOut(ctx context.Context, o Owner, file, dst string) error {
	c, err := s.conn(ctx, o, file, false)
	if err != nil {
		return err
	}
	defer s.release(c)
	ctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	return c.withReader(ctx, func(r *reader) error {
		r.mode.Store(int32(modeCopy))
		defer r.mode.Store(int32(ModeRead))
		_, _ = sqlite.Limit(r.c, 7, 1)
		defer func() { _, _ = sqlite.Limit(r.c, 7, 0) }()
		if _, err := r.c.ExecContext(ctx, "PRAGMA query_only = 0"); err != nil {
			return sqlview.MapErr(err)
		}
		defer func() { _, _ = r.c.ExecContext(context.WithoutCancel(ctx), "PRAGMA query_only = 1") }()
		if _, err := r.c.ExecContext(ctx, "VACUUM INTO ?", dst); err != nil {
			return sqlview.MapErr(err)
		}
		return nil
	})
}

func (s *Store) Export(ctx context.Context, o Owner, file string) (*os.File, error) {
	if !o.Valid() || !ValidFile(file) {
		return nil, ErrInvalid
	}
	tmpDir := filepath.Join(s.dir, ".incoming")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return nil, ErrFailed
	}
	dst := filepath.Join(tmpDir, fmt.Sprintf("export-%d-%s.db", s.now().UnixNano(), file))
	defer os.Remove(dst)
	if err := s.copyOut(ctx, o, file, dst); err != nil {
		return nil, err
	}
	f, err := os.Open(dst)
	if err != nil {
		return nil, ErrFailed
	}
	return f, nil
}

func (s *Store) Snapshot(ctx context.Context, o Owner, file string) (FileInfo, error) {
	if !o.Valid() || !ValidFile(file) {
		return FileInfo{}, ErrInvalid
	}
	size := s.fileInfo(o, file).Size
	if err := s.room(o, size); err != nil {
		return FileInfo{}, err
	}
	base := file
	stamp := s.now().UTC().Format("20060102_150405")
	if len(base) > 40-len(stamp)-6 {
		base = strings.TrimRight(base[:40-len(stamp)-6], "_")
	}
	s.mu.Lock()
	name, err := s.freeName(o, base+"_"+stamp)
	s.mu.Unlock()
	if err != nil {
		return FileInfo{}, err
	}
	if err := s.copyOut(ctx, o, file, s.path(o, name)); err != nil {
		_ = os.Remove(s.path(o, name))
		return FileInfo{}, err
	}
	return s.fileInfo(o, name), nil
}

func (s *Store) OwnerExec(ctx context.Context, o Owner, file, q string, args []any) (ExecResult, error) {
	if err := sqlview.CheckSQL(q, args); err != nil {
		return ExecResult{}, err
	}
	if _, err := os.Stat(s.path(o, file)); err != nil {
		return ExecResult{}, ErrNotFound
	}
	return s.exec(ctx, o, file, q, args, ModeWrite)
}
