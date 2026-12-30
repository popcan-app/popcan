// Package savedfiles remembers which app saved a file of the phone's shared storage.
package savedfiles

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"math"
	"mime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	Print    = "print"
	Download = "download"
	Saved    = "saved"

	// Max is how many files are remembered; the oldest are forgotten first.
	Max     = 5000
	MaxList = 500

	maxType = 100
	oursFor = 2 * time.Minute
	maxOurs = 2000
)

var ErrInvalid = errors.New("savedfiles: not a saved file")

// Kinds are how a file came to be.
var Kinds = []string{Print, Download, Saved}

// File is a file with where it came from. App, Name, Type and Path are the words of apps and strangers.
type File struct {
	ID      int64  `json:"id"`
	Path    string `json:"path"`
	App     string `json:"app" doc:"The app that saved it; empty when the phone could not tell"`
	Profile int    `json:"profile" doc:"The Android profile of the app, in whose storage the file is"`
	Kind    string `json:"kind" enum:"print,download,saved"`
	Name    string `json:"name"`
	Type    string `json:"type" doc:"Its MIME type as the app said it"`
	Size    int64  `json:"size"`
	At      int64  `json:"at" doc:"When it was saved, milliseconds since the epoch"`
}

// Target is the app as rules and filters name it.
func (f File) Target() string {
	if f.App == "" {
		return ""
	}
	return deviceapi.FormatAppTarget(f.App, f.Profile)
}

// App is an app with how many files it saved.
type App struct {
	App     string `json:"app"`
	Profile int    `json:"profile"`
	Files   int64  `json:"files"`
}

// Query narrows a list. App is a package, or package@profile; an app without a profile is that of the main one.
type Query struct {
	App    string
	Kind   string
	Before int64
	Limit  int
}

// NewQuery refuses an app or a kind there cannot be.
func NewQuery(app, kind string) (Query, error) {
	if _, _, ok := deviceapi.ParseAppTarget(app); app != "" && !ok || kind != "" && !slices.Contains(Kinds, kind) {
		return Query{}, ErrInvalid
	}
	return Query{App: app, Kind: kind}, nil
}

// Match says whether the app and the kind are those asked for.
func (q Query) Match(f File) bool {
	return (q.App == "" || q.App == f.Target()) && (q.Kind == "" || q.Kind == f.Kind)
}

// Clean checks what the phone says about a file and brings it into its one form.
func (f File) Clean() (File, error) {
	p, err := deviceapi.CleanPath(f.Path)
	if err != nil || p == "/" || f.ID <= 0 || !slices.Contains(Kinds, f.Kind) {
		return File{}, ErrInvalid
	}
	if f.App != "" {
		if app, _, ok := deviceapi.ParseAppTarget(deviceapi.FormatAppTarget(f.App, f.Profile)); !ok || app != f.App {
			return File{}, ErrInvalid
		}
	}
	f.Path = p
	_, f.Name = deviceapi.SplitPath(p)
	f.Type = CleanType(f.Type)
	f.Size, f.At = min(max(f.Size, 0), deviceapi.MaxFileSize), min(max(f.At, 0), 1<<53)
	return f, nil
}

// CleanType is a MIME type without its parameters, or nothing.
func CleanType(s string) string {
	t, _, err := mime.ParseMediaType(s)
	if err != nil || len(t) > maxType || strings.Count(t, "/") != 1 {
		return ""
	}
	return t
}

// place is a path in the storage of an Android profile.
type place struct {
	profile int
	path    string
}

type mark struct {
	size  int64
	until time.Time
}

type Store struct {
	st  *store.Store
	now func() time.Time
	// hearing keeps the lists of the phone in their order.
	hearing sync.Mutex
	mu      sync.Mutex
	// ours are the places Popcan wrote to lately, with the size of the file, -1 for any.
	ours map[place]mark
	// round grows with each reset, so that a look which began before one writes nothing after it.
	round atomic.Int64
}

var errAnew = errors.New("savedfiles: begun anew meanwhile")

func New(st *store.Store, now func() time.Time) *Store {
	return &Store{st: st, now: now, ours: map[place]mark{}}
}

func fileOf(r db.SavedFile) File {
	return File{ID: r.ID, Path: r.Path, App: r.App, Profile: int(r.Profile), Kind: r.Kind, Name: r.Name, Type: r.Type, Size: r.Size, At: r.At}
}

func filesOf(rows []db.SavedFile) []File {
	out := make([]File, 0, len(rows))
	for _, r := range rows {
		out = append(out, fileOf(r))
	}
	return out
}

// Ours says that Popcan itself writes to a path now, so that what the phone tells about it starts nothing.
func (s *Store) Ours(profile int, path string, size int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for p, m := range s.ours {
		if now.After(m.until) {
			delete(s.ours, p)
		}
	}
	if len(s.ours) < maxOurs {
		s.ours[place{profile, path}] = mark{size, now.Add(oursFor)}
	}
}

func (s *Store) isOurs(f File) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p, m := range s.ours {
		if p.profile == f.Profile && !s.now().After(m.until) && (f.Path == p.path && (m.size < 0 || m.size == f.Size) || m.size < 0 && strings.HasPrefix(f.Path, p.path+"/")) {
			return true
		}
	}
	return false
}

// Hear takes what the phone announced, asks for what is missing between, and gives each new file to news once. The files
// that were there before Popcan listened for the first time are kept and are no news.
func (s *Store) Hear(ctx context.Context, l *deviceapi.SavedFiles, more func(ctx context.Context, after int64) (deviceapi.SavedFiles, error), news func(File)) error {
	s.hearing.Lock()
	defer s.hearing.Unlock()
	round := s.round.Load()
	last, err := s.st.Q.SavedFilesHeard(ctx)
	first := errors.Is(err, sql.ErrNoRows)
	if err != nil && !first {
		return err
	}
	for {
		if l == nil {
			got, err := more(ctx, last)
			if err != nil {
				return err
			}
			l = &got
		}
		if l.Last < last {
			if err := s.write(ctx, round, func(q *db.Queries) error { return errors.Join(q.SavedFilesClear(ctx), q.SavedFilesHear(ctx, 0)) }); err != nil {
				return stillFine(err)
			}
			last, first, l = 0, true, nil
			continue
		}
		was := last
		for _, x := range l.Files {
			if x.ID <= last {
				continue
			}
			f, isNew, err := s.add(ctx, round, x)
			if err != nil && !errors.Is(err, ErrInvalid) {
				return stillFine(err)
			}
			last = x.ID
			if isNew && !first {
				news(f)
			}
		}
		if !l.More || last == was {
			last = max(last, l.Last)
			return stillFine(s.write(ctx, round, func(q *db.Queries) error { return q.SavedFilesHear(ctx, last) }))
		}
		l = nil
	}
}

func stillFine(err error) error {
	if errors.Is(err, errAnew) {
		return nil
	}
	return err
}

func (s *Store) write(ctx context.Context, round int64, do func(*db.Queries) error) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		if s.round.Load() != round {
			return errAnew
		}
		return do(q)
	})
}

// Anew forgets everything after a reset, so that the next look is the first one again.
func (s *Store) Anew(ctx context.Context) error {
	s.round.Add(1)
	s.mu.Lock()
	clear(s.ours)
	s.mu.Unlock()
	return s.st.Tx(ctx, func(q *db.Queries) error { return errors.Join(q.SavedFilesClear(ctx), q.SavedFilesUnhear(ctx)) })
}

// add keeps a file with the mark that it was heard. An app that writes on in its own file makes no new one of it.
func (s *Store) add(ctx context.Context, round int64, x deviceapi.SavedFile) (File, bool, error) {
	f, err := File{ID: x.ID, Path: x.Path, App: x.Package, Profile: x.User, Kind: x.Kind, Type: x.Type, Size: x.Size, At: x.Time}.Clean()
	if err != nil {
		return f, false, err
	}
	isNew := !x.Own && !s.isOurs(f)
	err = s.write(ctx, round, func(q *db.Queries) error {
		if isNew {
			had, err := q.SavedFileGet(ctx, db.SavedFileGetParams{Profile: int64(f.Profile), Path: f.Path})
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			known := err == nil && f.Kind == Saved && had.App == f.App
			if known {
				f.Kind = had.Kind
			}
			if err := q.SavedFilePut(ctx, db.SavedFilePutParams{Profile: int64(f.Profile), Path: f.Path, ID: f.ID, App: f.App, Kind: f.Kind, Name: f.Name, Type: f.Type, Size: f.Size, At: f.At}); err != nil {
				return err
			}
			if err := q.SavedFilePrune(ctx, Max); err != nil {
				return err
			}
			isNew = !known
		}
		return q.SavedFilesHear(ctx, f.ID)
	})
	return f, isNew && err == nil, err
}

func (s *Store) Get(ctx context.Context, profile int, path string) (File, bool) {
	r, err := s.st.Q.SavedFileGet(ctx, db.SavedFileGetParams{Profile: int64(profile), Path: path})
	return fileOf(r), err == nil
}

func (s *Store) List(ctx context.Context, q Query) ([]File, error) {
	if _, err := NewQuery(q.App, q.Kind); err != nil {
		return nil, err
	}
	p := db.SavedFileListParams{Profile: -1, Kind: q.Kind, Before: cmp.Or(q.Before, math.MaxInt64), Most: int64(min(cmp.Or(max(q.Limit, 0), 100), MaxList))}
	if q.App != "" {
		app, user, _ := deviceapi.ParseAppTarget(q.App)
		p.App, p.Profile = app, int64(user)
	}
	rows, err := s.st.Q.SavedFileList(ctx, p)
	return filesOf(rows), err
}

func (s *Store) Apps(ctx context.Context) ([]App, error) {
	rows, err := s.st.Q.SavedFileApps(ctx)
	out := make([]App, 0, len(rows))
	for _, r := range rows {
		out = append(out, App{App: r.App, Profile: int(r.Profile), Files: r.Files})
	}
	return out, err
}

// In answers the files right in a folder by their names.
func (s *Store) In(ctx context.Context, profile int, folder string) (map[string]File, error) {
	folder = strings.TrimSuffix(folder, "/") + "/"
	rows, err := s.st.Q.SavedFilesIn(ctx, db.SavedFilesInParams{Profile: int64(profile), Folder: folder})
	out := map[string]File{}
	for _, r := range rows {
		if name := strings.TrimPrefix(r.Path, folder); !strings.Contains(name, "/") {
			out[name] = fileOf(r)
		}
	}
	return out, err
}

// Moved keeps what is known of a file, or of all files in a folder, when Popcan gives it another path.
func (s *Store) Moved(ctx context.Context, profile int, from, to string) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		if err := q.SavedFileForget(ctx, db.SavedFileForgetParams{Profile: int64(profile), Path: to}); err != nil {
			return err
		}
		if err := q.SavedFileMove(ctx, db.SavedFileMoveParams{Profile: int64(profile), Path: from, Target: to}); err != nil {
			return err
		}
		_, name := deviceapi.SplitPath(to)
		return q.SavedFileName(ctx, db.SavedFileNameParams{Name: name, Profile: int64(profile), Path: to})
	})
}

// Forget drops a file, or all files of a folder.
func (s *Store) Forget(ctx context.Context, profile int, path string) error {
	return s.st.Q.SavedFileForget(ctx, db.SavedFileForgetParams{Profile: int64(profile), Path: path})
}

// ForgetProfile drops all files of a removed Android profile.
func (s *Store) ForgetProfile(ctx context.Context, profile int) error {
	return s.st.Q.SavedFilesForgetProfile(ctx, int64(profile))
}
