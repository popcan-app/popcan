// Package copies lets the machine the phone is on write the phone's backups into the ones of this machine and read them
// back: a door that opens for one run on one area and only lets add, and an engine that orders those runs.
package copies

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	maxPack  = 200 << 20
	maxNote  = 16 << 20
	maxLock  = 64 << 10
	maxLocks = 64
	// maxAtOnce is far more than restic asks at the same time.
	maxAtOnce = 32
	// roomLeft is what a run from another machine never takes of the disk.
	roomLeft = 1 << 30
	// quiet is how long a request may move nothing.
	quiet = 2 * time.Minute

	listType = "application/vnd.x.restic.rest.v2"
	unready  = "unready"
)

var errOver = errors.New("copies: the run is over")

// most is how large a file of each folder may be. Nothing is added to a folder that is not in here.
var most = map[string]int64{"data": maxPack, "index": maxPack, "snapshots": maxNote, "locks": maxLock}

// Run is one visit of one machine to one area, from Open to Close.
type Run struct {
	door    *Door
	id      string
	machine netip.Addr
	folder  string
	write   bool

	mu       sync.Mutex
	over     bool
	locks    []string
	snapshot string
	added    int64
	full     bool
	busy     int
	coming   int64
}

// Door is an http.Handler for the protocol of restic's REST server. Without an open run it refuses everything.
type Door struct {
	free func(folder string) (int64, error)
	log  *slog.Logger

	mu   sync.Mutex
	runs map[string]*Run
}

func NewDoor(free func(folder string) (int64, error), log *slog.Logger) *Door {
	return &Door{free: free, log: log, runs: map[string]*Run{}}
}

// Open lets machine into the area in folder until Close. With write it may add data and one snapshot. It never deletes
// anything but its own locks.
func (d *Door) Open(machine netip.Addr, folder string, write bool) (*Run, error) {
	if err := os.RemoveAll(filepath.Join(folder, unready)); err != nil {
		return nil, err
	}
	r := &Run{door: d, id: ids.New(wire.RunID), machine: machine, folder: folder, write: write}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.runs[r.id] = r
	return r, nil
}

func (r *Run) ID() string { return r.id }

// Close ends the run: from here on the machine changes nothing any more, also with a request that is under way.
func (r *Run) Close() {
	r.door.mu.Lock()
	delete(r.door.runs, r.id)
	r.door.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.over = true
	for _, name := range r.locks {
		_ = os.Remove(filepath.Join(r.folder, "locks", name))
	}
	r.locks = nil
	_ = os.RemoveAll(filepath.Join(r.folder, unready))
}

// undo takes the snapshot of a run that is over out again. It needs no lock: nobody has seen it as a backup yet.
func (r *Run) undo() error {
	name := r.left().snapshot
	if name == "" {
		return nil
	}
	if err := os.Remove(filepath.Join(r.folder, path("snapshots", name))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return synced(filepath.Join(r.folder, "snapshots"))
}

type left struct {
	snapshot string
	added    int64
	full     bool
}

func (r *Run) left() left {
	r.mu.Lock()
	defer r.mu.Unlock()
	return left{r.snapshot, r.added, r.full}
}

// Expects says whether a machine has a run now.
func (d *Door) Expects(machine netip.Addr) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, r := range d.runs {
		if r.machine == machine {
			return true
		}
	}
	return false
}

// Serve answers on l until it is closed.
func (d *Door) Serve(l net.Listener) error {
	s := &http.Server{
		Handler: d, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 8 << 10,
		ErrorLog: slog.NewLogLogger(slog.DiscardHandler, slog.LevelDebug),
	}
	defer func() { _ = s.Close() }()
	return s.Serve(l)
}

func (d *Door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	d.mu.Lock()
	run := d.runs[id]
	d.mu.Unlock()
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if run == nil || err != nil || from.Addr().Unmap() != run.machine || r.URL.RawQuery != "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !run.enter() {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	defer run.leave()
	status := http.StatusForbidden
	kind, name, inside := strings.Cut(rest, "/")
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case rest == "config" && reads:
		status = run.read(w, r, "config")
	case !inside || kind != "keys" && most[kind] == 0:
	case name == "" && reads:
		status = run.list(w, kind)
	case engine.CheckIDs(name) != nil:
	case reads:
		status = run.read(w, r, path(kind, name))
	case r.Method == http.MethodPost && most[kind] > 0:
		status = run.add(w, r, kind, name)
	case r.Method == http.MethodDelete && kind == "locks":
		status = run.unlock(name)
	}
	if status != 0 {
		w.WriteHeader(status)
	}
}

func (r *Run) enter() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy >= maxAtOnce {
		return false
	}
	r.busy++
	return true
}

func (r *Run) leave() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.busy--
}

func (r *Run) ended() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.over {
		return errOver
	}
	return nil
}

// expect sets size bytes of the disk aside until done, so that files that come at the same time do not share the same room.
func (r *Run) expect(size int64) (done func(), ok bool) {
	free, err := r.door.free(r.folder)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil && free-r.coming-size < roomLeft {
		return nil, false
	}
	r.coming += size
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.coming -= size
	}, true
}

func path(kind, name string) string {
	if kind == "data" {
		return filepath.Join(kind, name[:2], name)
	}
	return filepath.Join(kind, name)
}

func (r *Run) failed(err error) int {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return http.StatusNotFound
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return r.noRoom()
	}
	r.door.log.Warn("a backup of the phone on another machine: a file of the area cannot be used", "err", err)
	return http.StatusInternalServerError
}

func (r *Run) noRoom() int {
	r.mu.Lock()
	r.full = true
	r.mu.Unlock()
	return http.StatusInsufficientStorage
}

func (r *Run) read(w http.ResponseWriter, q *http.Request, name string) int {
	f, err := os.OpenFile(filepath.Join(r.folder, name), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return r.failed(err)
	}
	defer func() { _ = f.Close() }()
	in, err := f.Stat()
	if err != nil || !in.Mode().IsRegular() {
		return http.StatusForbidden
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(moving{w, http.NewResponseController(w), r}, q, "", time.Time{}, f)
	return 0
}

// moving gives every write its own time, so that a long file is no reason to end and a line that is gone is one.
type moving struct {
	http.ResponseWriter
	c   *http.ResponseController
	run *Run
}

func (m moving) Write(b []byte) (int, error) {
	if err := m.run.ended(); err != nil {
		return 0, err
	}
	_ = m.c.SetWriteDeadline(time.Now().Add(quiet))
	return m.ResponseWriter.Write(b)
}

type listed struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (r *Run) list(w http.ResponseWriter, kind string) int {
	folders := []string{filepath.Join(r.folder, kind)}
	if kind == "data" {
		below, err := os.ReadDir(folders[0])
		if err != nil {
			return r.failed(err)
		}
		folders = folders[:0]
		for _, b := range below {
			if b.IsDir() {
				folders = append(folders, filepath.Join(r.folder, kind, b.Name()))
			}
		}
	}
	out := []listed{}
	for _, folder := range folders {
		files, err := os.ReadDir(folder)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return r.failed(err)
		}
		for _, f := range files {
			if engine.CheckIDs(f.Name()) != nil {
				continue
			}
			if in, err := f.Info(); err == nil && in.Mode().IsRegular() {
				out = append(out, listed{f.Name(), in.Size()})
			}
		}
	}
	w.Header().Set("Content-Type", listType)
	_ = json.NewEncoder(moving{w, http.NewResponseController(w), r}).Encode(out)
	return 0
}

// allows says whether the run may still add name. The caller holds r.mu.
func (r *Run) allows(kind, name string) bool {
	switch {
	case r.over:
		return false
	case kind == "locks":
		return slices.Contains(r.locks, name) || len(r.locks) < maxLocks
	case kind == "snapshots":
		return r.write && (r.snapshot == "" || r.snapshot == name)
	}
	return r.write
}

type upload struct {
	r    io.Reader
	c    *http.ResponseController
	run  *Run
	fail error
}

func (u *upload) Read(b []byte) (int, error) {
	if u.fail = u.run.ended(); u.fail != nil {
		return 0, u.fail
	}
	_ = u.c.SetReadDeadline(time.Now().Add(quiet))
	n, err := u.r.Read(b)
	if err != nil && !errors.Is(err, io.EOF) {
		u.fail = err
	}
	return n, err
}

// add takes a file whose name is the hash of what is in it. The same file again is no error: the answer to the first may
// have been lost with the line.
func (r *Run) add(w http.ResponseWriter, q *http.Request, kind, name string) int {
	r.mu.Lock()
	ok := r.allows(kind, name)
	r.mu.Unlock()
	if !ok {
		return http.StatusForbidden
	}
	if q.ContentLength > most[kind] {
		return http.StatusRequestEntityTooLarge
	}
	size := q.ContentLength
	if size < 0 {
		size = most[kind]
	}
	done, ok := r.expect(size)
	if !ok {
		return r.noRoom()
	}
	defer done()
	f, err := r.begin()
	if errors.Is(err, errOver) {
		return http.StatusForbidden
	}
	if err != nil {
		return r.failed(err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	hash, in := sha256.New(), &upload{r: io.LimitReader(q.Body, most[kind]+1), c: http.NewResponseController(w), run: r}
	n, err := io.Copy(io.MultiWriter(f, hash), in)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); in.fail != nil {
		return http.StatusBadRequest
	}
	switch {
	case err != nil:
		return r.failed(err)
	case n > most[kind]:
		return http.StatusRequestEntityTooLarge
	case hex.EncodeToString(hash.Sum(nil)) != name:
		return http.StatusBadRequest
	}
	return r.keep(f.Name(), kind, name, n)
}

// begin makes the file an upload goes to, never after Close took them all away.
func (r *Run) begin() (*os.File, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.over {
		return nil, errOver
	}
	folder := filepath.Join(r.folder, unready)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	return os.CreateTemp(folder, "")
}

func (r *Run) keep(from, kind, name string, size int64) int {
	to := filepath.Join(r.folder, path(kind, name))
	if err := errors.Join(os.Chmod(from, 0o400), os.MkdirAll(filepath.Dir(to), 0o700)); err != nil {
		return r.failed(err)
	}
	r.mu.Lock()
	status := http.StatusForbidden
	var err error
	if r.allows(kind, name) {
		status = http.StatusOK
		// Nothing else adds to the area meanwhile, so what is not there now is not replaced.
		if _, err = os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			if err = errors.Join(os.Rename(from, to), synced(filepath.Dir(to))); err == nil {
				r.note(kind, name, size)
			}
		}
	}
	r.mu.Unlock()
	if err != nil {
		return r.failed(err)
	}
	return status
}

func (r *Run) note(kind, name string, size int64) {
	switch kind {
	case "locks":
		r.locks = append(r.locks, name)
		return
	case "snapshots":
		r.snapshot = name
	}
	r.added += size
}

func synced(folder string) error {
	d, err := os.Open(folder)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func (r *Run) unlock(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.Index(r.locks, name)
	if r.over || i < 0 {
		return http.StatusForbidden
	}
	if err := os.Remove(filepath.Join(r.folder, "locks", name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return http.StatusInternalServerError
	}
	r.locks = slices.Delete(r.locks, i, i+1)
	return http.StatusOK
}
