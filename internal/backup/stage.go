package backup

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/ids"
)

const (
	Format       = 3
	nameManifest = "manifest.json"
	nameDB       = "popcan.db"
	nameKey      = "stash.key"
	namePlaces   = "places.json"
	dirSkills    = "skills"
	dirPictures  = "assets"
	maxManifest  = 1 << 20
)

type Manifest struct {
	Format   int             `json:"format"`
	ID       string          `json:"id"`
	Created  int64           `json:"created"`
	Version  string          `json:"version"`
	Parts    []string        `json:"parts"`
	Contents []BackupContent `json:"contents,omitempty"`
	Apps     []BackupApp     `json:"apps,omitempty"`
	Trigger  string          `json:"trigger,omitempty"`
	// Owner and Address tell a person on a new server which one this was.
	Owner   string `json:"owner,omitempty"`
	Address string `json:"address,omitempty"`
}

type Limits struct {
	Entries int
	Bytes   int64
}

var DefaultLimits = Limits{Entries: 50000, Bytes: 64 << 30}

var (
	ErrArchive  = errors.New("backup: the backup is damaged or not one of Popcan")
	ErrTooLarge = errors.New("backup: the backup is over its limits")
	ErrNewer    = errors.New("backup: the backup was made by a newer Popcan")
	ErrOlder    = errors.New("backup: the backup was made by an older Popcan, which this one cannot read")
)

// stager puts the files of a backup into a folder. ctx cuts it off between two pieces.
type stager struct {
	ctx   context.Context //nolint:containedctx // it stops the writing of one stage
	dir   string
	lim   Limits
	files int
	bytes int64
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

func (w *stager) count(n int64) error {
	w.files++
	w.bytes += n
	if w.files > w.lim.Entries || w.bytes > w.lim.Bytes {
		return ErrTooLarge
	}
	return w.ctx.Err()
}

func (w *stager) at(name string) (string, error) {
	at := filepath.Join(w.dir, filepath.FromSlash(name))
	return at, os.MkdirAll(filepath.Dir(at), 0o700)
}

func (w *stager) addBytes(name string, b []byte) error {
	if err := w.count(int64(len(b))); err != nil {
		return err
	}
	at, err := w.at(name)
	if err != nil {
		return err
	}
	return os.WriteFile(at, b, 0o600)
}

func (w *stager) addFile(name, src string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	return w.addOpen(name, f)
}

func (w *stager) addOpen(name string, f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if err := w.count(st.Size()); err != nil {
		return err
	}
	at, err := w.at(name)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(at, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.CopyN(out, cut{w.ctx, f}, st.Size())
	return errors.Join(err, out.Close(), os.Chtimes(at, st.ModTime(), st.ModTime()))
}

// addPictures links the pictures of widgets and Wallet.
func (w *stager) addPictures(dir string) (bool, error) {
	return w.addLinks(dirPictures, dir, validPicture)
}

// addSound links the recordings of the calls in the staged database, so none that is still written.
func (w *stager) addSound(dir string) (bool, error) {
	known := callsWithAudio(filepath.Join(w.dir, nameDB))
	return w.addLinks(dirCalls, dir, func(name string) bool { return validSound(name) && known[strings.TrimSuffix(name, soundEnd)] })
}

// addLinks links files that never change. One that a clean-up removed meanwhile is left out.
func (w *stager) addLinks(to, dir string, ok func(name string) bool) (bool, error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	added := false
	for _, e := range files {
		if !ok(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		from := filepath.Join(dir, e.Name())
		st, err := os.Lstat(from)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return added, err
		}
		at, err := w.at(to + "/" + e.Name())
		if err != nil {
			return added, err
		}
		if err = os.Link(from, at); err == nil {
			err = w.count(st.Size())
		} else {
			err = w.addFile(to+"/"+e.Name(), from)
		}
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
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

const (
	soundEnd  = ".wav"
	partSound = "recordings"
)

// validSound reports whether a name is one internal/calls gives a recording.
func validSound(name string) bool {
	id, ok := strings.CutSuffix(name, soundEnd)
	return ok && ids.Valid(id, "tc_")
}

func (w *stager) addTree(prefix, root string) (bool, error) {
	st, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) || err == nil && !st.IsDir() {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	added := false
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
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

// copyDB copies a database in use page by page, so that only the pages that changed are new to the engine.
func copyDB(ctx context.Context, from *sql.DB, to string) error {
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	conn, err := from.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return conn.Raw(func(d any) error {
		c, ok := d.(interface {
			NewBackup(to string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.ErrUnsupported
		}
		b, err := c.NewBackup(to)
		if err != nil {
			return err
		}
		_, err = b.Step(-1)
		return errors.Join(err, b.Finish())
	})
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
	case c == nameManifest || c == nameDB || c == nameKey || c == namePlaces:
	case strings.HasPrefix(c, dirSkills+"/"):
	case c == name && strings.HasPrefix(c, dirPictures+"/") && validPicture(strings.TrimPrefix(c, dirPictures+"/")):
	case c == name && strings.HasPrefix(c, dirCalls+"/") && validSound(strings.TrimPrefix(c, dirCalls+"/")):
	case c == name && declaredName(c):
	default:
		return "", false
	}
	return c, true
}

// checkTree looks at a restored backup before anything of it is used: only known names, no links, within the limits, a
// manifest of this format and a database.
func checkTree(dir string, lim Limits) (Manifest, error) {
	files, size := 0, int64(0)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			top, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
			if !slices.Contains([]string{".", dirSkills, dirPictures, dirCalls, dirData, dirStorage, dirApps}, top) {
				return ErrArchive
			}
			return nil
		}
		if _, ok := cleanName(filepath.ToSlash(rel)); !ok || !d.Type().IsRegular() {
			return ErrArchive
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		files++
		size += st.Size()
		if files > lim.Entries || size > lim.Bytes {
			return ErrTooLarge
		}
		return nil
	})
	if err != nil {
		return Manifest{}, err
	}
	f, err := os.Open(filepath.Join(dir, nameManifest))
	if err != nil {
		return Manifest{}, ErrArchive
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
	if err != nil {
		return Manifest{}, err
	}
	m, err := readManifest(b)
	if err != nil {
		return Manifest{}, err
	}
	return m, checkDB(filepath.Join(dir, nameDB))
}

func readManifest(b []byte) (Manifest, error) {
	var m Manifest
	if len(b) > maxManifest || json.Unmarshal(b, &m) != nil {
		return Manifest{}, ErrArchive
	}
	if m.Format > Format {
		return Manifest{}, ErrNewer
	}
	if m.Format != Format || m.ID == "" {
		return Manifest{}, ErrArchive
	}
	return m, nil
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
