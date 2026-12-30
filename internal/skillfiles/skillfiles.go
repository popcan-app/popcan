package skillfiles

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/declare"
)

var (
	ErrPath     = errors.New("storage: the path must stay inside the skill's storage, without .. or hidden names")
	ErrNotFound = errors.New("storage: no such file")
	ErrQuota    = errors.New("storage: the skill's storage is full")
	ErrFull     = errors.New("storage: the storage of all skills together is full")
	ErrStorage  = errors.New("storage: the file could not be read or written")
)

const (
	DefaultBytes = 256 << 20
	DefaultFiles = 4096
	DefaultTotal = 4 << 30
	MaxList      = 1000
	maxDepth     = 16
	tmpPrefix    = ".part-"
)

type Limits struct {
	Bytes int64
	Files int
	Total int64
}

var DefaultLimits = Limits{Bytes: DefaultBytes, Files: DefaultFiles, Total: DefaultTotal}

type File struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	At    int64  `json:"at"`
}

// Store keeps the files of skills outside git, a folder for each skill. Every path is opened inside that folder, and
// anything in it that is not a plain file, a link for one, is as good as absent.
type Store struct {
	dir string
	lim Limits
	mu  sync.Mutex
}

func New(dir string, lim Limits) *Store { return &Store{dir: dir, lim: lim} }

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,127}$`)

// ValidSlug reports whether a skill of that name can have a storage.
func ValidSlug(slug string) bool { return slugRe.MatchString(slug) }

func clean(p string) (string, error) {
	if !declare.ValidPath(p) || strings.Count(p, "/") >= maxDepth {
		return "", ErrPath
	}
	return p, nil
}

func (s *Store) root(slug string, create bool) (*os.Root, error) {
	if !slugRe.MatchString(slug) {
		return nil, ErrPath
	}
	dir := filepath.Join(s.dir, slug)
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, ErrStorage
		}
	}
	st, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil || !st.IsDir() {
		return nil, ErrStorage
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrStorage
	}
	return r, nil
}

// plain is the file itself, when nothing on the way to it is a link.
func plain(r *os.Root, p string) (fs.FileInfo, error) {
	segs := strings.Split(p, "/")
	for i := range segs {
		st, err := r.Lstat(strings.Join(segs[:i+1], "/"))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, ErrStorage
		}
		if last := i == len(segs)-1; last && st.Mode().IsRegular() {
			return st, nil
		} else if last || !st.IsDir() {
			return nil, ErrNotFound
		}
	}
	return nil, ErrNotFound
}

func walk(r *os.Root) ([]File, error) {
	out := []File{}
	err := fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, File{Path: p, Bytes: st.Size(), At: st.ModTime().Unix()})
		return nil
	})
	if err != nil {
		return nil, ErrStorage
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// Files are all files of a skill, sorted by path.
func (s *Store) Files(slug string) ([]File, error) {
	r, err := s.root(slug, false)
	if errors.Is(err, ErrNotFound) {
		return []File{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return walk(r)
}

// Matching are the files of a skill that fit any of the patterns.
func (s *Store) Matching(slug string, globs []string) ([]File, error) {
	all, err := s.Files(slug)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(f File) bool {
		return !slices.ContainsFunc(globs, func(g string) bool { return declare.Match(g, f.Path) })
	}), nil
}

func sum(fs []File) (n int64) {
	for _, f := range fs {
		n += f.Bytes
	}
	return n
}

func (s *Store) Size(slug string) (int64, error) {
	list, err := s.Files(slug)
	return sum(list), err
}

func (s *Store) total() (int64, error) {
	dirs, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, ErrStorage
	}
	var n int64
	for _, d := range dirs {
		if !d.IsDir() || !slugRe.MatchString(d.Name()) {
			continue
		}
		b, err := s.Size(d.Name())
		if err != nil {
			return 0, err
		}
		n += b
	}
	return n, nil
}

// Write puts a whole file in place of the old one, or adds to its end.
func (s *Store) Write(slug, p string, data []byte, add bool) (File, error) {
	p, err := clean(p)
	if err != nil {
		return File{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.root(slug, true)
	if err != nil {
		return File{}, err
	}
	defer r.Close()
	have, err := walk(r)
	if err != nil {
		return File{}, err
	}
	var old int64
	st, err := plain(r, p)
	switch {
	case err == nil:
		old = st.Size()
	case !errors.Is(err, ErrNotFound):
		return File{}, err
	case len(have) >= s.lim.Files:
		return File{}, ErrQuota
	}
	size := int64(len(data))
	if add {
		size += old
	}
	grow := size - old
	if grow > 0 && sum(have)+grow > s.lim.Bytes {
		return File{}, ErrQuota
	}
	if grow > 0 {
		if all, err := s.total(); err != nil {
			return File{}, err
		} else if all+grow > s.lim.Total {
			return File{}, ErrFull
		}
	}
	if err := put(r, p, data, add && old > 0); err != nil {
		return File{}, err
	}
	if st, err = plain(r, p); err != nil {
		return File{}, err
	}
	return File{Path: p, Bytes: st.Size(), At: st.ModTime().Unix()}, nil
}

func put(r *os.Root, p string, data []byte, add bool) error {
	dir := path.Dir(p)
	if err := r.MkdirAll(dir, 0o700); err != nil {
		return ErrStorage
	}
	if add {
		f, err := r.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return ErrStorage
		}
		_, err = f.Write(data)
		if err = errors.Join(err, f.Close()); err != nil {
			return ErrStorage
		}
		return nil
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	tmp := path.Join(dir, tmpPrefix+hex.EncodeToString(b))
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ErrStorage
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err == nil {
		err = r.Rename(tmp, p)
	}
	if err != nil {
		_ = r.Remove(tmp)
		return ErrStorage
	}
	return nil
}

func (s *Store) Stat(slug, p string) (File, error) {
	p, err := clean(p)
	if err != nil {
		return File{}, err
	}
	r, err := s.root(slug, false)
	if err != nil {
		return File{}, err
	}
	defer r.Close()
	st, err := plain(r, p)
	if err != nil {
		return File{}, err
	}
	return File{Path: p, Bytes: st.Size(), At: st.ModTime().Unix()}, nil
}

// Open reads a file from the start; the caller closes it.
func (s *Store) Open(slug, p string) (*os.File, File, error) {
	p, err := clean(p)
	if err != nil {
		return nil, File{}, err
	}
	r, err := s.root(slug, false)
	if err != nil {
		return nil, File{}, err
	}
	defer r.Close()
	if _, err := plain(r, p); err != nil {
		return nil, File{}, err
	}
	f, err := r.Open(p)
	if err != nil {
		return nil, File{}, ErrStorage
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		_ = f.Close()
		return nil, File{}, ErrStorage
	}
	return f, File{Path: p, Bytes: st.Size(), At: st.ModTime().Unix()}, nil
}

// Read returns at most limit bytes from offset on, and the size of the whole file.
func (s *Store) Read(slug, p string, offset, limit int64) ([]byte, int64, error) {
	f, st, err := s.Open(slug, p)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	if offset < 0 || limit < 0 {
		return nil, 0, ErrPath
	}
	b, err := io.ReadAll(io.NewSectionReader(f, offset, limit))
	if err != nil {
		return nil, 0, ErrStorage
	}
	return b, st.Bytes, nil
}

// Remove deletes one file and the folders it leaves empty.
func (s *Store) Remove(slug, p string) (bool, error) {
	p, err := clean(p)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.root(slug, false)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer r.Close()
	if _, err := plain(r, p); errors.Is(err, ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if err := r.Remove(p); err != nil {
		return false, ErrStorage
	}
	for d := path.Dir(p); d != "." && r.Remove(d) == nil; d = path.Dir(d) {
		continue
	}
	return true, nil
}

func (s *Store) Delete(slug string) error {
	if !slugRe.MatchString(slug) {
		return ErrPath
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.RemoveAll(filepath.Join(s.dir, slug)); err != nil {
		return ErrStorage
	}
	return nil
}

// Rename gives the files of a skill to another name, which has none.
func (s *Store) Rename(from, to string) error {
	if !slugRe.MatchString(from) || !slugRe.MatchString(to) || from == to {
		return ErrPath
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(filepath.Join(s.dir, to)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrStorage
	}
	if err := os.Rename(filepath.Join(s.dir, from), filepath.Join(s.dir, to)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrStorage
	}
	return nil
}

// Clear deletes the files of every skill.
func (s *Store) Clear() error { return s.Swap(func() error { return os.RemoveAll(s.dir) }) }

// Swap runs f while no file of any skill is written, so that it can put others in their place.
func (s *Store) Swap(f func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return f()
}

// Sweep removes what an interrupted write left behind.
func (s *Store) Sweep(before time.Time) {
	_ = filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !strings.HasPrefix(d.Name(), tmpPrefix) {
			return nil //nolint:nilerr // what cannot be read is left for the next sweep
		}
		if st, err := d.Info(); err == nil && st.ModTime().Before(before) {
			_ = os.Remove(p)
		}
		return nil
	})
}
