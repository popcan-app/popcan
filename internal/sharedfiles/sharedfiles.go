package sharedfiles

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	DefaultListLimit = 500
	MaxListLimit     = 1000
	MaxFolderEntries = 100_000
	MaxUsageEntries  = 200_000
	reserve          = 512 << 20
	partsDir         = ".popcan-parts"
)

type Options struct {
	Dir     string
	MaxSize int64
}

type Store struct {
	o    Options
	mu   sync.Mutex
	root *os.Root
}

func New(o Options) *Store {
	if o.MaxSize <= 0 {
		o.MaxSize = deviceapi.MaxFileSize
	}
	return &Store{o: o}
}

func fail(code string) error { return &deviceapi.Error{Code: code} }

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return fail("not_found")
	case errors.Is(err, fs.ErrExist):
		return fail("conflict")
	case errors.Is(err, fs.ErrPermission):
		return fail("rejected")
	}
	if code := deviceapi.Code(err); code != "" {
		return err
	}
	if strings.Contains(err.Error(), "directory not empty") || strings.Contains(err.Error(), "not a directory") || strings.Contains(err.Error(), "is a directory") {
		return fail("conflict")
	}
	if strings.Contains(err.Error(), "path escapes") {
		return fail("rejected")
	}
	return fail("failed")
}

func (s *Store) open() (*os.Root, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root != nil {
		return s.root, nil
	}
	if err := os.MkdirAll(s.o.Dir, 0o700); err != nil {
		return nil, fail("failed")
	}
	r, err := os.OpenRoot(s.o.Dir)
	if err != nil {
		return nil, fail("failed")
	}
	if err := r.RemoveAll(partsDir); err != nil {
		_ = r.Close()
		return nil, fail("failed")
	}
	s.root = r
	return r, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return nil
	}
	err := s.root.Close()
	s.root = nil
	return err
}

func rel(p string) (string, error) {
	c, err := deviceapi.CleanPath(p)
	if err != nil {
		return "", deviceapi.ErrInvalid
	}
	if c == "/" {
		return ".", nil
	}
	if top, _, _ := strings.Cut(c[1:], "/"); strings.EqualFold(top, partsDir) {
		return "", deviceapi.ErrInvalid
	}
	return c[1:], nil
}

func kind(m fs.FileMode) string {
	switch {
	case m.IsDir():
		return deviceapi.FileTypeDir
	case m.IsRegular():
		return deviceapi.FileTypeFile
	case m&fs.ModeSymlink != 0:
		return deviceapi.FileTypeLink
	}
	return deviceapi.FileTypeOther
}

func info(p string, fi fs.FileInfo) deviceapi.FileInfo {
	out := deviceapi.FileInfo{Path: p, Type: kind(fi.Mode()), Mtime: fi.ModTime().UnixMilli()}
	if out.Type == deviceapi.FileTypeFile {
		out.Size = fi.Size()
	}
	return out
}

func (s *Store) List(ctx context.Context, dir string, offset, limit int) (deviceapi.FileList, error) {
	r, err := s.open()
	if err != nil {
		return deviceapi.FileList{}, err
	}
	name, err := rel(dir)
	if err != nil {
		return deviceapi.FileList{}, err
	}
	clean, _ := deviceapi.CleanPath(dir)
	if limit <= 0 {
		limit = DefaultListLimit
	}
	limit = min(limit, MaxListLimit)
	f, err := r.Open(name)
	if err != nil {
		return deviceapi.FileList{}, mapErr(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return deviceapi.FileList{}, mapErr(err)
	}
	if !st.IsDir() {
		return deviceapi.FileList{}, fail("conflict")
	}
	var all []deviceapi.FileEntry
	skipped := 0
	for ctx.Err() == nil {
		batch, err := f.ReadDir(256)
		for _, d := range batch {
			if name == "." && d.Name() == partsDir {
				continue
			}
			if !deviceapi.ValidFileName(d.Name()) || len(all) >= MaxFolderEntries {
				skipped++
				continue
			}
			fi, err := d.Info()
			if err != nil {
				skipped++
				continue
			}
			e := info("", fi)
			all = append(all, deviceapi.FileEntry{Name: d.Name(), Type: e.Type, Size: e.Size, Mtime: e.Mtime})
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return deviceapi.FileList{}, mapErr(err)
		}
	}
	if err := ctx.Err(); err != nil {
		return deviceapi.FileList{}, err
	}
	slices.SortFunc(all, func(a, b deviceapi.FileEntry) int { return strings.Compare(a.Name, b.Name) })
	out := deviceapi.FileList{Path: clean, Total: len(all) + skipped, Skipped: skipped, Entries: []deviceapi.FileEntry{}}
	if offset < len(all) {
		out.Entries = all[offset:min(len(all), offset+limit)]
	}
	return out, nil
}

func (s *Store) Stat(_ context.Context, p string) (deviceapi.FileInfo, error) {
	r, err := s.open()
	if err != nil {
		return deviceapi.FileInfo{}, err
	}
	name, err := rel(p)
	if err != nil {
		return deviceapi.FileInfo{}, err
	}
	fi, err := r.Lstat(name)
	if err != nil {
		return deviceapi.FileInfo{}, mapErr(err)
	}
	clean, _ := deviceapi.CleanPath(p)
	return info(clean, fi), nil
}

func (s *Store) Mkdir(_ context.Context, p string) (bool, error) {
	r, err := s.open()
	if err != nil {
		return false, err
	}
	name, err := rel(p)
	if err != nil || name == "." {
		return false, deviceapi.ErrInvalid
	}
	if fi, err := r.Stat(name); err == nil {
		if fi.IsDir() {
			return false, nil
		}
		return false, fail("conflict")
	}
	if err := r.MkdirAll(name, 0o700); err != nil {
		return false, mapErr(err)
	}
	return true, nil
}

func (s *Store) Move(_ context.Context, from, to string, overwrite bool) error {
	r, err := s.open()
	if err != nil {
		return err
	}
	a, err := rel(from)
	if err != nil || a == "." {
		return deviceapi.ErrInvalid
	}
	b, err := rel(to)
	if err != nil || b == "." {
		return deviceapi.ErrInvalid
	}
	if strings.HasPrefix(b+"/", a+"/") {
		return fail("conflict")
	}
	if _, err := r.Lstat(a); err != nil {
		return mapErr(err)
	}
	if fi, err := r.Lstat(b); err == nil {
		if !overwrite || fi.IsDir() {
			return fail("conflict")
		}
	}
	if i := strings.LastIndexByte(b, '/'); i > 0 {
		if err := r.MkdirAll(b[:i], 0o700); err != nil {
			return mapErr(err)
		}
	}
	return mapErr(r.Rename(a, b))
}

func (s *Store) Delete(_ context.Context, p string, recursive bool) (int, error) {
	r, err := s.open()
	if err != nil {
		return 0, err
	}
	name, err := rel(p)
	if err != nil || name == "." {
		return 0, deviceapi.ErrInvalid
	}
	if _, err := r.Lstat(name); err != nil {
		return 0, mapErr(err)
	}
	if recursive {
		err = r.RemoveAll(name)
	} else {
		err = r.Remove(name)
	}
	if err != nil {
		return 0, mapErr(err)
	}
	return 1, nil
}

type readCloser struct {
	io.Reader
	io.Closer
}

func (s *Store) Read(_ context.Context, p string, offset, size int64) (deviceapi.FileReadInfo, io.ReadCloser, error) {
	r, err := s.open()
	if err != nil {
		return deviceapi.FileReadInfo{}, nil, err
	}
	name, err := rel(p)
	if err != nil || name == "." || offset < 0 || size < 0 {
		return deviceapi.FileReadInfo{}, nil, deviceapi.ErrInvalid
	}
	f, err := r.Open(name)
	if err != nil {
		return deviceapi.FileReadInfo{}, nil, mapErr(err)
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		if err != nil {
			return deviceapi.FileReadInfo{}, nil, mapErr(err)
		}
		return deviceapi.FileReadInfo{}, nil, fail("conflict")
	}
	total := fi.Size()
	offset = min(offset, total)
	n := total - offset
	if size > 0 {
		n = min(n, size)
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		_ = f.Close()
		return deviceapi.FileReadInfo{}, nil, mapErr(err)
	}
	return deviceapi.FileReadInfo{Size: n, Total: total, Offset: offset}, readCloser{io.LimitReader(f, n), f}, nil
}

func (s *Store) Write(ctx context.Context, p string, size int64, body io.Reader) (deviceapi.FileWriteResult, error) {
	r, err := s.open()
	if err != nil {
		return deviceapi.FileWriteResult{}, err
	}
	name, err := rel(p)
	if err != nil || name == "." || size < 0 || size > s.o.MaxSize {
		return deviceapi.FileWriteResult{}, deviceapi.ErrInvalid
	}
	if _, free, err := s.space(); err == nil && free >= 0 && size+reserve > free {
		return deviceapi.FileWriteResult{}, fail("storage")
	}
	if fi, err := r.Lstat(name); err == nil && fi.IsDir() {
		return deviceapi.FileWriteResult{}, fail("conflict")
	}
	if i := strings.LastIndexByte(name, '/'); i > 0 {
		if err := r.MkdirAll(name[:i], 0o700); err != nil {
			return deviceapi.FileWriteResult{}, mapErr(err)
		}
	}
	if err := r.MkdirAll(partsDir, 0o700); err != nil {
		return deviceapi.FileWriteResult{}, mapErr(err)
	}
	part := partsDir + "/" + rand.Text()
	f, err := r.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return deviceapi.FileWriteResult{}, mapErr(err)
	}
	h := sha256.New()
	n, err := io.CopyN(io.MultiWriter(f, h), ctxReader{ctx, body}, size)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = r.Rename(part, name)
	}
	if err != nil {
		_ = r.Remove(part)
		if ctx.Err() != nil {
			return deviceapi.FileWriteResult{}, ctx.Err()
		}
		return deviceapi.FileWriteResult{}, mapErr(err)
	}
	clean, _ := deviceapi.CleanPath(p)
	return deviceapi.FileWriteResult{Path: clean, Size: n, Total: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func (s *Store) Usage(ctx context.Context) (used, total int64, err error) {
	r, err := s.open()
	if err != nil {
		return 0, 0, err
	}
	n := 0
	err = fs.WalkDir(r.FS(), ".", func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if n++; n > MaxUsageEntries {
			return fs.SkipAll
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				used += fi.Size()
			}
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	if _, free, err := s.space(); err == nil && free >= 0 {
		total = used + free
	}
	return used, total, nil
}

func (s *Store) space() (int64, int64, error) {
	return diskSpace(s.o.Dir)
}
