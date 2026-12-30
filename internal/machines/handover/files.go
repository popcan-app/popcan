package handover

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const database = "popcan.db"

// stays are the names in a data folder that belong to the machine, can be made again, or are half of a restore.
var stays = []string{
	"machine", "host", Replaced, "phone", "phone.update", "move-files", "apps.erase", "backups", "shelf", Coming, Gone,
	"npm", "storepics", "shelfpics", "blocklists", "catalogue", "logs", "tmp", "lost+found", "speech",
}

// goes says whether a name at the top of the data folder belongs to Popcan itself. A name nobody listed goes along.
func goes(name string) bool {
	return !slices.Contains(stays, name) && !strings.HasPrefix(name, "restore") && !strings.HasSuffix(name, "-shm")
}

// tree lists what goes, sorted by the whole name.
func tree(ctx context.Context, data string) ([]wire.MainFile, error) {
	out := []wire.MainFile{}
	top, err := os.ReadDir(data)
	if err != nil {
		return nil, err
	}
	for _, e := range top {
		if !goes(e.Name()) {
			continue
		}
		err := filepath.WalkDir(filepath.Join(data, e.Name()), func(at string, d fs.DirEntry, err error) error {
			if err == nil {
				err = ctx.Err()
			}
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			name, err := filepath.Rel(data, at)
			if err != nil {
				return err
			}
			f := wire.MainFile{Name: filepath.ToSlash(name), Folder: d.IsDir()}
			if !f.Folder {
				if !d.Type().IsRegular() || strings.HasSuffix(name, "-shm") {
					return nil
				}
				i, err := d.Info()
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				if err != nil {
					return err
				}
				f.Size, f.Changed = i.Size(), i.ModTime().UnixNano()
			}
			out = append(out, f)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out, func(a, b wire.MainFile) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func size(list []wire.MainFile) (n int64) {
	for _, f := range list {
		n += f.Size
	}
	return n
}

func sumFile(ctx context.Context, name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, &until{ctx, f}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type until struct {
	ctx context.Context
	r   io.Reader
}

func (u *until) Read(b []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	return u.r.Read(b)
}

// total is the sum of a whole list.
type total struct{ h hash.Hash }

func newTotal() total { return total{sha256.New()} }

func (t total) add(f wire.MainFile) {
	_, _ = fmt.Fprintf(t.h, "%s\x00%t\x00%d\x00%s\n", f.Name, f.Folder, f.Size, f.Sum)
}

func (t total) sum() string { return hex.EncodeToString(t.h.Sum(nil)) }

// giver answers at wire.PortMain with the data of this server. Still says that nothing changes it any more.
type giver struct {
	data, job string
	still     bool

	mu   sync.Mutex
	list []wire.MainFile
	all  total
	// summed is how many of list have their sum, in their order.
	summed int
}

func newGiver(data, job string, still bool) *giver {
	return &giver{data: data, job: job, still: still, all: newTotal()}
}

func (g *giver) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+wire.MainListPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("job") != g.job {
			http.NotFound(w, r)
			return
		}
		list, err := g.part(r.Context(), q.Get("after"))
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(list)
	})
	mux.HandleFunc("GET "+wire.MainFilePath, g.file)
	return mux
}

func (g *giver) part(ctx context.Context, after string) (wire.MainList, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.list == nil || !g.still && after == "" {
		list, err := tree(ctx, g.data)
		if err != nil {
			return wire.MainList{}, err
		}
		g.list = list
	}
	at, found := slices.BinarySearchFunc(g.list, after, func(f wire.MainFile, name string) int { return strings.Compare(f.Name, name) })
	if found {
		at++
	}
	end := min(at+wire.MaxMainFiles, len(g.list))
	for g.still && g.summed < end {
		f := &g.list[g.summed]
		if !f.Folder {
			sum, err := sumFile(ctx, filepath.Join(g.data, filepath.FromSlash(f.Name)))
			if err != nil {
				g.list, g.all, g.summed = nil, newTotal(), 0
				return wire.MainList{}, err
			}
			f.Sum = sum
		}
		g.all.add(*f)
		g.summed++
	}
	return wire.MainList{Files: slices.Clone(g.list[at:end]), More: end < len(g.list)}, nil
}

// sum is empty until the whole list was read.
func (g *giver) sum() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.list == nil || g.summed < len(g.list) {
		return ""
	}
	return g.all.sum()
}

func (g *giver) file(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name := q.Get("name")
	from, err := strconv.ParseInt(q.Get("from"), 10, 64)
	most, merr := strconv.ParseInt(q.Get("most"), 10, 64)
	list := wire.MainList{Files: []wire.MainFile{{Name: name}}}
	if q.Get("job") != g.job || errors.Join(err, merr) != nil || from < 0 || most < 0 || list.Check() != nil || !goes(topOf(name)) || strings.HasSuffix(name, "-shm") {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(g.data)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	i, err := f.Stat()
	if err != nil || !i.Mode().IsRegular() || from > i.Size() {
		http.NotFound(w, r)
		return
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	most = min(most, i.Size()-from)
	w.Header().Set("Content-Length", strconv.FormatInt(most, 10))
	_, _ = io.Copy(w, io.LimitReader(f, most))
}

func topOf(name string) string {
	top, _, _ := strings.Cut(name, "/")
	return top
}

// flush brings a file or the names in a folder to the disk. Tests keep account of it.
var flush = (*os.File).Sync

// settle brings the names in a folder to the disk.
func settle(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(flush(d), d.Close())
}

func readNote(name string, into any) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, into)
}

// writeNote is on the disk when it returns, whole or not at all.
func writeNote(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return put(name, b)
}

func put(name string, b []byte) error {
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(name)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, flush(f), f.Close()); err == nil {
		err = os.Rename(f.Name(), name)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return settle(dir)
}

// drop deletes names that may not be there.
func drop(dir string, names ...string) error {
	var errs []error
	for _, n := range names {
		errs = append(errs, os.RemoveAll(filepath.Join(dir, n)))
	}
	return errors.Join(errs...)
}
