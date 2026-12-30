package shelf

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	areas  = "areas"
	notes  = "notes"
	gone   = "gone"
	halves = "unready"
	// yesFile is the owner's word that this machine may become the main one.
	yesFile  = "may-lead"
	yesLasts = 24 * time.Hour

	dayForm    = "2006-01-02"
	sweepEvery = time.Hour
)

var (
	areaName = regexp.MustCompile(`^popcan-[a-z0-9]{1,40}/[a-z0-9][a-z0-9_-]{0,63}$`)
	noteName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,79}$`)
	kinds    = []string{"data", "index", "keys", "locks", "snapshots"}
)

// Server is the shelf of this machine. Whoever reaches it is the main machine; the caller sees to that.
type Server struct {
	folder string
	disk   func(folder string) (total, free int64, err error)
	now    func() time.Time
	log    *slog.Logger

	mu     sync.Mutex
	busy   int
	coming int64
	swept  time.Time
}

// New makes no folder: a machine without backups of others has none.
func New(folder string, disk func(folder string) (total, free int64, err error), now func() time.Time, log *slog.Logger) *Server {
	return &Server{folder: folder, disk: disk, now: now, log: log}
}

func (s *Server) at(names ...string) string {
	return filepath.Join(append([]string{s.folder}, names...)...)
}

// Empty says that nothing lies here.
func (s *Server) Empty() bool {
	for _, name := range []string{areas, gone} {
		if list, err := os.ReadDir(s.at(name)); err != nil && !errors.Is(err, fs.ErrNotExist) || len(list) > 0 {
			return false
		}
	}
	return true
}

// Allow is the word of the owner at this machine that it may become the main one within a day.
func (s *Server) Allow() error {
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.at(yesFile), []byte(s.now().UTC().Format(time.RFC3339)), 0o600)
}

// MayLead says whether the main machine may give its place to this one. Whoever has it could delete the shelf.
func (s *Server) MayLead() bool {
	if s.Empty() {
		return true
	}
	b, err := os.ReadFile(s.at(yesFile))
	if err != nil {
		return false
	}
	at, err := time.Parse(time.RFC3339, string(b))
	age := s.now().Sub(at)
	return err == nil && age >= 0 && age < yesLasts
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	full := s.busy >= maxAtOnce
	if !full {
		s.busy++
	}
	s.mu.Unlock()
	if full {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	defer func() {
		s.mu.Lock()
		s.busy--
		s.mu.Unlock()
	}()
	s.sweep()
	err := s.serve(w, r)
	switch {
	case err == nil:
	case errors.Is(err, errName):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(err, fs.ErrNotExist):
		w.WriteHeader(http.StatusNotFound)
	case errors.Is(err, engine.ErrNoSpace), errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		w.WriteHeader(http.StatusInsufficientStorage)
	case errors.Is(err, engine.ErrInterrupted):
		w.WriteHeader(http.StatusBadRequest)
	default:
		s.log.Warn("a file of the shelf cannot be used", "err", err)
		w.WriteHeader(http.StatusInternalServerError)
	}
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) error {
	kind, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case kind == "facts" && rest == "" && reads:
		f, err := s.Facts()
		if err != nil {
			return err
		}
		return answer(w, f)
	case kind == "folders" && reads:
		return s.folders(w, rest)
	case kind == notes && noteName.MatchString(rest):
		switch {
		case reads:
			return s.read(w, r, s.at(notes, rest))
		case r.Method == http.MethodPut:
			return s.note(w, r, rest)
		}
	case kind == "list" && reads:
		area, folder, ok := cut(rest)
		if !ok || !slices.Contains(kinds, folder) {
			return errName
		}
		return s.list(w, area, folder)
	case kind == areas:
		area, name, ok := cut(rest)
		if !ok || !object(name) {
			return errName
		}
		switch {
		case reads:
			return s.read(w, r, s.at(areas, area, name))
		case r.Method == http.MethodPut:
			return s.put(w, r, area, name)
		case r.Method == http.MethodDelete:
			return s.remove(area, name)
		}
	}
	return errName
}

// cut takes the name of an area from the front of a path.
func cut(p string) (area, name string, ok bool) {
	parts := strings.SplitN(p, "/", 3)
	if len(parts) != 3 {
		return "", "", false
	}
	area = parts[0] + "/" + parts[1]
	return area, parts[2], areaName.MatchString(area)
}

// object says whether name is one of an area: config, or a folder and the hash of what is in it.
func object(name string) bool {
	if name == "config" {
		return true
	}
	kind, id, _ := strings.Cut(name, "/")
	if kind == "data" {
		two, long, ok := strings.Cut(id, "/")
		return ok && engine.CheckIDs(long) == nil && long[:2] == two
	}
	return slices.Contains(kinds, kind) && engine.CheckIDs(id) == nil
}

func answer(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(moving{w, http.NewResponseController(w)}).Encode(v)
	return nil
}

// moving gives every write its own time.
type moving struct {
	http.ResponseWriter
	c *http.ResponseController
}

func (m moving) Write(b []byte) (int, error) {
	_ = m.c.SetWriteDeadline(time.Now().Add(quiet))
	return m.ResponseWriter.Write(b)
}

type arriving struct {
	r io.Reader
	c *http.ResponseController
}

func (a arriving) Read(b []byte) (int, error) {
	_ = a.c.SetReadDeadline(time.Now().Add(quiet))
	n, err := a.r.Read(b)
	if err != nil && !errors.Is(err, io.EOF) {
		err = engine.ErrInterrupted
	}
	return n, err
}

func (s *Server) read(w http.ResponseWriter, r *http.Request, name string) error {
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if in, err := f.Stat(); err != nil || !in.Mode().IsRegular() {
		return errName
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(moving{w, http.NewResponseController(w)}, r, "", time.Time{}, f)
	return nil
}

func (s *Server) folders(w http.ResponseWriter, folder string) error {
	if folder != "" && !areaName.MatchString(folder+"/x") {
		return errName
	}
	list, err := os.ReadDir(s.at(areas, folder))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	out := []string{}
	for _, d := range list {
		if d.IsDir() {
			out = append(out, d.Name())
		}
	}
	return answer(w, out)
}

type listed struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (s *Server) list(w http.ResponseWriter, area, folder string) error {
	out := []listed{}
	root := s.at(areas, area)
	err := filepath.WalkDir(filepath.Join(root, folder), func(at string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return ignore(err)
		}
		name, err := filepath.Rel(root, at)
		if err != nil || !object(filepath.ToSlash(name)) {
			return err
		}
		in, err := d.Info()
		if err == nil {
			out = append(out, listed{filepath.ToSlash(name), in.Size()})
		}
		return ignore(err)
	})
	if err != nil {
		return err
	}
	return answer(w, out)
}

func ignore(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// expect sets size bytes of the disk aside until done.
func (s *Server) expect(size int64) (done func(), err error) {
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return nil, err
	}
	total, free, err := s.disk(s.folder)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if free-s.coming-size < total/FreePart {
		return nil, engine.ErrNoSpace
	}
	s.coming += size
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.coming -= size
	}, nil
}

// take writes what comes into a file beside the areas, whole and on the disk, and answers its name and hash.
func (s *Server) take(w http.ResponseWriter, r *http.Request, most int64) (name, sum string, err error) {
	if r.ContentLength < 0 || r.ContentLength > most {
		return "", "", errName
	}
	done, err := s.expect(r.ContentLength)
	if err != nil {
		return "", "", err
	}
	defer done()
	if err := os.MkdirAll(s.at(halves), 0o700); err != nil {
		return "", "", err
	}
	f, err := os.CreateTemp(s.at(halves), "")
	if err != nil {
		return "", "", err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), arriving{io.LimitReader(r.Body, r.ContentLength), http.NewResponseController(w)})
	if err == nil && n != r.ContentLength {
		err = engine.ErrInterrupted
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", "", err
	}
	return f.Name(), hex.EncodeToString(hash.Sum(nil)), nil
}

func (s *Server) put(w http.ResponseWriter, r *http.Request, area, name string) error {
	half, sum, err := s.take(w, r, maxObject)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(half) }()
	if name != "config" && sum != path.Base(name) {
		return engine.ErrInterrupted
	}
	to := s.at(areas, area, name)
	if err := errors.Join(os.Chmod(half, 0o400), os.MkdirAll(filepath.Dir(to), 0o700)); err != nil {
		return err
	}
	// A link never replaces what is there.
	if err := os.Link(half, to); errors.Is(err, fs.ErrExist) {
		in, serr := os.Lstat(to)
		if serr != nil {
			return serr
		}
		if in.Size() != r.ContentLength {
			return errName
		}
	} else if err != nil {
		return err
	}
	return synced(filepath.Dir(to))
}

func (s *Server) note(w http.ResponseWriter, r *http.Request, name string) error {
	list, err := os.ReadDir(s.at(notes))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(list) >= maxNotes && !slices.ContainsFunc(list, func(d fs.DirEntry) bool { return d.Name() == name }) {
		return engine.ErrNoSpace
	}
	half, _, err := s.take(w, r, maxNote)
	if err != nil {
		return err
	}
	if err := errors.Join(os.MkdirAll(s.at(notes), 0o700), os.Rename(half, s.at(notes, name))); err != nil {
		_ = os.Remove(half)
		return err
	}
	return synced(s.at(notes))
}

// remove puts a file aside. A lock says only that somebody is at work, so it goes at once.
func (s *Server) remove(area, name string) error {
	from := s.at(areas, area, name)
	if strings.HasPrefix(name, "locks/") {
		return ignore(os.Remove(from))
	}
	to := s.at(gone, s.now().UTC().Format(dayForm), area, name)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Lstat(to); err == nil && name == "config" {
		// The first one of a day is the one worth keeping.
		return ignore(os.Remove(from))
	}
	if err := os.Rename(from, to); err != nil {
		return ignore(err)
	}
	now := s.now()
	return errors.Join(os.Chtimes(to, now, now), synced(filepath.Dir(to)), synced(filepath.Dir(from)))
}

func synced(folder string) error {
	d, err := os.Open(folder)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// sweep deletes what was put aside long enough ago, and halves nobody writes.
func (s *Server) sweep() {
	now := s.now()
	s.mu.Lock()
	if now.Sub(s.swept).Abs() < sweepEvery {
		s.mu.Unlock()
		return
	}
	s.swept = now
	s.mu.Unlock()
	days, err := os.ReadDir(s.at(gone))
	for _, d := range days {
		day, derr := time.Parse(dayForm, d.Name())
		if derr == nil && now.Sub(day) > Stays+24*time.Hour {
			err = errors.Join(err, os.RemoveAll(s.at(gone, d.Name())))
		}
	}
	list, herr := os.ReadDir(s.at(halves))
	for _, d := range list {
		if in, ierr := d.Info(); ierr == nil && now.Sub(in.ModTime()) > 24*time.Hour {
			err = errors.Join(err, os.Remove(s.at(halves, d.Name())))
		}
	}
	if err = errors.Join(ignore(err), ignore(herr)); err != nil {
		s.log.Warn("the shelf was not tidied", "err", err)
	}
}

func size(folder string) (n int64, err error) {
	err = filepath.WalkDir(folder, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return ignore(err)
		}
		in, err := d.Info()
		if err == nil {
			n += in.Size()
		}
		return ignore(err)
	})
	return n, err
}

func (s *Server) Facts() (Facts, error) {
	var f Facts
	var err, gerr error
	f.Bytes, err = size(s.at(areas))
	f.Gone, gerr = size(s.at(gone))
	if err := errors.Join(err, gerr); err != nil {
		return f, err
	}
	at := s.folder
	if _, err := os.Stat(at); errors.Is(err, fs.ErrNotExist) {
		at = filepath.Dir(at)
	}
	total, free, err := s.disk(at)
	f.Free = max(free-total/FreePart, 0)
	return f, err
}
