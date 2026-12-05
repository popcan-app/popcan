package appdata

import (
	"archive/tar"
	"bufio"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	sqliteMagic    = "SQLite format 3\x00"
	finalizeWait   = 30 * time.Second
	walHeaderBytes = 32
	walFrameHeader = 24
)

type tail struct {
	r     io.Reader
	n     int64
	max   int64
	zeros int64
	over  bool
}

func (t *tail) Read(p []byte) (int, error) {
	if t.n >= t.max {
		t.over = true
		return 0, ErrTooLarge
	}
	if int64(len(p)) > t.max-t.n {
		p = p[:t.max-t.n]
	}
	n, err := t.r.Read(p)
	t.n += int64(n)
	end := n
	for end > 0 && p[end-1] == 0 {
		end--
	}
	if end == 0 {
		t.zeros += int64(n)
	} else {
		t.zeros = int64(n - end)
	}
	return n, err
}

type extracted struct {
	dbs     []Database
	entries int
	skipped int
}

func entryName(name string) (string, bool) {
	name = strings.TrimSuffix(name, "/")
	name = strings.TrimPrefix(name, "./")
	if name == "data" || name == "user_de" {
		return name, true
	}
	return name, deviceapi.ValidAppDataPath(name)
}

func (s *Store) extract(ctx context.Context, r io.Reader, dir string) (extracted, error) {
	t := &tail{r: r, max: s.o.MaxStreamBytes}
	tr := tar.NewReader(t)
	var x extracted
	seen := map[string]bool{}
	wals := map[string]string{}
	var kept int64
	for {
		if err := ctx.Err(); err != nil {
			return extracted{}, err
		}
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			if t.zeros < 1024 {
				return extracted{}, ErrIncomplete
			}
			break
		}
		if err != nil {
			return extracted{}, readErr(ctx, t, err)
		}
		x.entries++
		if x.entries > s.o.MaxEntries {
			return extracted{}, ErrTooLarge
		}
		name, ok := entryName(h.Name)
		if !ok {
			return extracted{}, ErrInvalid
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Size < 0 || seen[name] {
			x.skipped++
			continue
		}
		seen[name] = true
		if strings.HasSuffix(name, "-shm") || strings.HasSuffix(name, "-journal") || h.Size < int64(len(sqliteMagic)) {
			continue
		}
		head := make([]byte, len(sqliteMagic))
		if _, err := io.ReadFull(tr, head); err != nil {
			return extracted{}, readErr(ctx, t, err)
		}
		wal := strings.HasSuffix(name, "-wal") && isWAL(head)
		if !wal && !isSQLite(head) {
			continue
		}
		if h.Size > s.o.MaxFileBytes || kept+h.Size > s.o.MaxPackageBytes || (wal && len(wals) >= s.o.MaxDatabases) || (!wal && len(x.dbs) >= s.o.MaxDatabases) {
			x.skipped++
			continue
		}
		file := strconv.Itoa(len(x.dbs)+1) + ".db"
		if wal {
			file = "w" + strconv.Itoa(len(wals))
		}
		if err := save(tr, filepath.Join(dir, file), head, h.Size); err != nil {
			return extracted{}, readErr(ctx, t, err)
		}
		kept += h.Size
		if wal {
			wals[strings.TrimSuffix(name, "-wal")] = file
		} else {
			x.dbs = append(x.dbs, Database{Path: name, Size: h.Size, File: file})
		}
	}
	for i, d := range x.dbs {
		if w, ok := wals[d.Path]; ok {
			if os.Rename(filepath.Join(dir, w), filepath.Join(dir, d.File+"-wal")) == nil {
				x.dbs[i].WAL = true
			}
			delete(wals, d.Path)
		}
	}
	for _, w := range wals {
		if os.Remove(filepath.Join(dir, w)) != nil {
			return extracted{}, ErrFailed
		}
	}
	return x, nil
}

func isSQLite(head []byte) bool { return string(head) == sqliteMagic }

func isWAL(head []byte) bool {
	if len(head) < 4 {
		return false
	}
	m := binary.BigEndian.Uint32(head)
	return m == 0x377f0682 || m == 0x377f0683
}

func readErr(ctx context.Context, t *tail, err error) error {
	switch {
	case t.over:
		return ErrTooLarge
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, ErrFailed):
		return ErrFailed
	}
	return ErrIncomplete
}

func save(r io.Reader, path string, head []byte, size int64) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ErrFailed
	}
	defer f.Close()
	if _, err := f.Write(head); err != nil {
		return ErrFailed
	}
	n, err := io.Copy(f, r)
	if err != nil {
		return err
	}
	if n != size-int64(len(head)) {
		return ErrIncomplete
	}
	if err := f.Close(); err != nil {
		return ErrFailed
	}
	return nil
}

func walSafe(path string, maxBytes int64) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 64<<10)
	hdr := make([]byte, walHeaderBytes)
	if _, err := io.ReadFull(br, hdr); err != nil {
		return false
	}
	ps := int64(binary.BigEndian.Uint32(hdr[8:]))
	if ps == 1 {
		ps = 65536
	}
	if ps < 512 || ps > 65536 || ps&(ps-1) != 0 {
		return false
	}
	fh := make([]byte, walFrameHeader)
	for {
		if _, err := io.ReadFull(br, fh); err != nil {
			return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		}
		page := int64(binary.BigEndian.Uint32(fh))
		size := int64(binary.BigEndian.Uint32(fh[4:]))
		if page*ps > maxBytes || size*ps > maxBytes {
			return false
		}
		if _, err := br.Discard(int(ps)); err != nil {
			return true
		}
	}
}

func dsn(path, query string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String() + "?" + query
}

func finalize(ctx context.Context, dir string, d Database, maxBytes int64) (out Database, ok bool) {
	p := filepath.Join(dir, d.File)
	defer func() {
		if recover() != nil {
			ok = false
		}
		_ = os.Remove(p + "-wal")
		_ = os.Remove(p + "-shm")
		_ = os.Remove(p + "-journal")
		if !ok {
			_ = os.Remove(p)
		}
	}()
	if d.WAL && !walSafe(p+"-wal", maxBytes) {
		_ = os.Remove(p + "-wal")
		d.WAL = false
	}
	ctx, cancel := context.WithTimeout(ctx, finalizeWait)
	defer cancel()
	db, err := sql.Open("sqlite", dsn(p, "_pragma=trusted_schema(0)&_pragma=busy_timeout(0)"))
	if err != nil {
		return Database{}, false
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	c, err := db.Conn(ctx)
	if err != nil {
		return Database{}, false
	}
	defer c.Close()
	if d.WAL {
		if _, err := c.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			return Database{}, false
		}
	}
	var mode string
	if err := c.QueryRowContext(ctx, "PRAGMA journal_mode = DELETE").Scan(&mode); err != nil {
		return Database{}, false
	}
	if err := c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&d.UserVersion); err != nil {
		return Database{}, false
	}
	var n int64
	if err := c.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&n); err != nil {
		return Database{}, false
	}
	_ = c.Close()
	_ = db.Close()
	st, err := os.Stat(p)
	if err != nil || st.Size() > maxBytes {
		return Database{}, false
	}
	d.Size = st.Size()
	return d, true
}
