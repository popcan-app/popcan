package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	Format       = 2
	nameManifest = "manifest.json"
	nameDB       = "popcan.db"
	nameKey      = "stash.key"
	dirSkills    = "skills"
	dirPictures  = "assets"
	maxManifest  = 1 << 20
)

type Manifest struct {
	Format  int      `json:"format"`
	ID      string   `json:"id"`
	Created int64    `json:"created"`
	Version string   `json:"version"`
	Parts   []string `json:"parts"`
	// Devices stand in the row of a copy of the phone, never in an archive.
	Devices  []BackupDeviceSnapshot `json:"-"`
	Contents []BackupContent        `json:"contents,omitempty"`
	Apps     []BackupApp            `json:"apps,omitempty"`
	Trigger  string                 `json:"trigger,omitempty"`
}

type Limits struct {
	Entries int
	Bytes   int64
}

var DefaultLimits = Limits{Entries: 50000, Bytes: 64 << 30}

var (
	ErrArchive  = errors.New("backup: the archive is damaged or not a Popcan backup")
	ErrTooLarge = errors.New("backup: the archive is over its limits")
	ErrNewer    = errors.New("backup: the archive was made by a newer Popcan")
	ErrOlder    = errors.New("backup: the archive was made by an older Popcan, which this one cannot read")
)

type writer struct {
	gz    *gzip.Writer
	tw    *tar.Writer
	files int
	bytes int64
	lim   Limits
	at    time.Time
	// ctx cuts off a long backup between two pieces.
	ctx context.Context //nolint:containedctx // it stops the writing of one archive
}

type cut struct {
	ctx context.Context //nolint:containedctx // it stops one copy
	r   io.Reader
}

func (c cut) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func newWriter(w io.Writer, lim Limits, at time.Time) *writer {
	gz := gzip.NewWriter(w)
	return &writer{gz: gz, tw: tar.NewWriter(gz), lim: lim, at: at, ctx: context.Background()}
}

func (w *writer) count(n int64) error {
	w.files++
	w.bytes += n
	if w.files > w.lim.Entries || w.bytes > w.lim.Bytes {
		return ErrTooLarge
	}
	return nil
}

func (w *writer) addBytes(name string, b []byte) error {
	if err := w.count(int64(len(b))); err != nil {
		return err
	}
	if err := w.tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(b)), ModTime: w.at, Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
		return err
	}
	_, err := w.tw.Write(b)
	return err
}

func (w *writer) addFile(name, src string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	return w.addOpen(name, f)
}

func (w *writer) addOpen(name string, f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if err := w.count(st.Size()); err != nil {
		return err
	}
	if err := w.tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: st.Size(), ModTime: w.at, Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
		return err
	}
	_, err = io.CopyN(w.tw, cut{w.ctx, f}, st.Size())
	return err
}

// addPictures takes the pictures of widgets and Wallet. One that a clean-up removed meanwhile is left out.
func (w *writer) addPictures(dir string) (bool, error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	added := false
	for _, e := range files {
		if !validPicture(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return added, err
		}
		err = errors.Join(w.addOpen(dirPictures+"/"+e.Name(), f), f.Close())
		if err != nil {
			return added, err
		}
		added = true
	}
	return added, err
}

// validPicture reports whether a name is the SHA-256 that internal/assets names a picture by.
func validPicture(name string) bool {
	return len(name) == 64 && strings.Trim(name, "0123456789abcdef") == ""
}

func (w *writer) addTree(prefix, root string) (bool, error) {
	st, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !st.IsDir() {
		return false, nil
	}
	added := false
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		added = true
		return w.addFile(prefix+"/"+filepath.ToSlash(rel), p)
	})
	return added, err
}

func (w *writer) close() error {
	return errors.Join(w.tw.Close(), w.gz.Close())
}

func cleanName(name string) (string, bool) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.ContainsRune(name, 0) || len(name) > 1024 {
		return "", false
	}
	c := path.Clean(name)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", false
	}
	switch {
	case c == nameManifest || c == nameDB || c == nameKey:
	case strings.HasPrefix(c, dirSkills+"/"):
	case c == name && strings.HasPrefix(c, dirPictures+"/") && validPicture(strings.TrimPrefix(c, dirPictures+"/")):
	case c == name && declaredName(c):
	default:
		return "", false
	}
	return c, true
}

func Extract(r io.Reader, dir string, lim Limits) (Manifest, error) {
	m, err := entries(r, lim, func(name string, r io.Reader, size int64) error {
		return writeEntry(filepath.Join(dir, filepath.FromSlash(name)), r, size)
	})
	if err != nil {
		return Manifest{}, err
	}
	if err := checkDB(filepath.Join(dir, nameDB)); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// ReadManifest reads a whole archive as Extract does and keeps nothing of it but the manifest.
func ReadManifest(r io.Reader, lim Limits) (Manifest, error) {
	return entries(r, lim, func(name string, r io.Reader, size int64) error {
		if name == nameDB && !isDB(r) {
			return ErrArchive
		}
		if _, err := io.Copy(io.Discard, r); err != nil {
			return ErrArchive
		}
		return nil
	})
}

func entries(r io.Reader, lim Limits, take func(name string, r io.Reader, size int64) error) (Manifest, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return Manifest{}, ErrArchive
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var m Manifest
	seen := map[string]bool{}
	var count int
	var total int64
	foreign := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Manifest{}, ErrArchive
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return Manifest{}, ErrArchive
		}
		name, ok := cleanName(h.Name)
		if h.Size < 0 || ok && seen[name] {
			return Manifest{}, ErrArchive
		}
		if ok {
			seen[name] = true
		}
		foreign = foreign || !ok
		count++
		total += h.Size
		if count > lim.Entries || total > lim.Bytes {
			return Manifest{}, ErrTooLarge
		}
		if name == nameManifest {
			if h.Size > maxManifest {
				return Manifest{}, ErrArchive
			}
			b, err := io.ReadAll(io.LimitReader(tr, maxManifest))
			if err != nil || json.Unmarshal(b, &m) != nil {
				return Manifest{}, ErrArchive
			}
			continue
		}
		// The manifest comes last, and only it tells a newer format from a damaged archive.
		if foreign {
			continue
		}
		if err := take(name, tr, h.Size); err != nil {
			return Manifest{}, err
		}
	}
	if m.Format > Format {
		return Manifest{}, ErrNewer
	}
	if foreign || m.Format != Format || m.ID == "" || !seen[nameDB] {
		return Manifest{}, ErrArchive
	}
	return m, nil
}

func writeEntry(dst string, r io.Reader, size int64) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if noRoom(err) {
		return errNoRoom
	}
	if err != nil {
		return ErrArchive
	}
	n, err := io.CopyN(f, r, size)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if noRoom(err) {
		return errNoRoom
	}
	if err != nil || n != size {
		return ErrArchive
	}
	return nil
}

func checkDB(p string) error {
	f, err := os.Open(p)
	if err != nil {
		return ErrArchive
	}
	defer f.Close()
	if !isDB(f) {
		return ErrArchive
	}
	return nil
}

func isDB(r io.Reader) bool {
	head := make([]byte, 16)
	_, err := io.ReadFull(r, head)
	return err == nil && bytes.Equal(head, []byte("SQLite format 3\x00"))
}
