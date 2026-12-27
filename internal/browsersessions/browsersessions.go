package browsersessions

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	Max = 16

	phoneWait = time.Minute
	tick      = time.Minute
	lookEvery = time.Hour
	// lostAfter is how long the phone has to miss a session before its entry goes: one short answer must not lose sign-ins.
	lostAfter = time.Hour
	day       = 24 * time.Hour
	maxName   = 200
)

var (
	ErrUnknown = errors.New("this browser session is not there")
	ErrInUse   = errors.New("a run or a chat is using this browser session")
	ErrName    = errors.New("a kept browser session has this name already")
	ErrPhone   = errors.New("the phone is off or does not answer")
	ErrOld     = errors.New("separate browser sessions are not supported by this phone yet")
)

const (
	MakerSkill  = "skill"
	MakerChat   = "chat"
	MakerTask   = "task"
	MakerClient = "client"
)

// Maker is who a session was made for. ID is the slug of a skill or the id of a chat, a task or a client.
type Maker struct {
	Kind string
	ID   string
	Name string
}

// Scope is one run, task or chat turn. What it opens for itself alone goes when it ends, and nothing it used goes before.
// Without an ID it is a single call, which can have no session of its own.
type Scope struct {
	ID string
	By Maker
	// over is set when a scope of Begin has ended; a call that comes later stands alone.
	over *bool
}

type Phone interface {
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	// Ready says whether the phone answers now.
	Ready() bool
}

type Options struct {
	Store *db.Queries
	Phone Phone
	Now   func() time.Time
	Log   *slog.Logger
}

type Service struct {
	o    Options
	kick chan struct{}

	// tidy keeps one look at the phone at a time.
	tidy sync.Mutex
	mu   sync.Mutex
	// held is who uses a session now, by its profile.
	held map[string]map[string]int
	live map[string]bool
	// lost is since when the phone has not known a session of the list.
	lost map[string]time.Time
	step int
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o, kick: make(chan struct{}, 1), held: map[string]map[string]int{}, live: map[string]bool{}, lost: map[string]time.Time{}}
}

type scopeKey struct{}

// Begin puts a new scope into the context. Its end removes the sessions that were made for it alone.
func (s *Service) Begin(ctx context.Context, by Maker) (context.Context, func()) {
	if s == nil {
		return ctx, func() {}
	}
	sc := Scope{ID: ids.New("bs_"), By: by, over: new(bool)}
	return context.WithValue(ctx, scopeKey{}, sc), func() {
		s.mu.Lock()
		*sc.over = true
		s.mu.Unlock()
		s.End(sc.ID)
	}
}

func From(ctx context.Context) (Scope, bool) {
	sc, ok := ctx.Value(scopeKey{}).(Scope)
	return sc, ok
}

// End is told of every scope and of ids that never were one.
func (s *Service) End(id string) {
	s.mu.Lock()
	used := s.live[id]
	if used {
		s.endRun(id)
	}
	delete(s.live, id)
	for p, by := range s.held {
		if delete(by, id); len(by) == 0 {
			delete(s.held, p)
		}
	}
	s.mu.Unlock()
	if used {
		s.wake()
	}
}

func (s *Service) endRun(id string) {
	ctx := context.Background()
	rows, err := s.rows(ctx)
	for _, r := range rows {
		if r.Run == id {
			err = errors.Join(err, s.o.Store.EndBrowserSession(ctx, r.Profile))
		}
	}
	if err != nil {
		s.o.Log.Warn("browser sessions of an ended run stay until the next look", "err", err)
	}
}

func (s *Service) wake() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Use is a session of the phone's browser by the name the phone knows. The shared one has none.
type Use struct {
	Profile string
	Name    string
	made    bool
}

// Open finds or makes the session for a page. What it answers has to be called when the call is over.
func (s *Service) Open(ctx context.Context, sc Scope, want agenttools.Session) (Use, func(error), error) {
	return s.take(ctx, sc, want, true)
}

// Ask finds the session for a request, which never makes one.
func (s *Service) Ask(ctx context.Context, sc Scope, want agenttools.Session) (Use, func(error), error) {
	return s.take(ctx, sc, want, false)
}

func (s *Service) take(ctx context.Context, sc Scope, want agenttools.Session, open bool) (Use, func(error), error) {
	if want.Name == "" {
		return Use{}, func(error) {}, nil
	}
	if !agenttools.ValidSessionName(want.Name) {
		return Use{}, nil, agenttools.ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sc.over != nil && *sc.over {
		sc.ID = ""
	}
	if want.Keep == agenttools.KeepRun && sc.ID == "" {
		return Use{}, nil, fmt.Errorf(`%w: keep "run" needs a run, and this call stands alone; take a lease with lease_request first, or leave keep out`, agenttools.ErrInvalid)
	}
	rows, err := s.rows(ctx)
	if err != nil {
		return Use{}, nil, err
	}
	now := s.o.Now()
	at := func(run string) int {
		return slices.IndexFunc(rows, func(r db.BrowserSession) bool { return r.Name == want.Name && r.Run == run })
	}
	i := -1
	if sc.ID != "" {
		i = at(sc.ID)
	}
	if i < 0 {
		// One this scope uses already stays the same session, also when it was kept longer since.
		if k := at(""); k >= 0 && (want.Keep != agenttools.KeepRun || s.held[rows[k].Profile][sc.ID] > 0) {
			i = k
		}
	}
	made := i < 0
	var row db.BrowserSession
	switch {
	case !made:
		row = rows[i]
		if k := want.Keep; row.ByOwner == 0 && k.Longer(agenttools.Keep(row.Keep)) {
			if row.Run != "" && at("") >= 0 {
				return Use{}, nil, fmt.Errorf("%w: a kept browser session %q is there already; choose another name", agenttools.ErrInvalid, want.Name)
			}
			row.Keep, row.Run = int64(k), ""
		}
		err = s.o.Store.UseBrowserSession(ctx, db.UseBrowserSessionParams{UsedAt: now.Unix(), Keep: row.Keep, Run: row.Run, Profile: row.Profile})
	case !open:
		return Use{}, nil, missing(want.Name, sc, rows)
	case len(rows) >= Max:
		return Use{}, nil, fmt.Errorf("%w: the phone's browser has %d separate sessions, which is the most: %s. Use one of them, or none", agenttools.ErrTooLarge, Max, names(sc, rows))
	default:
		row = db.BrowserSession{
			Profile: ids.New("s_"), Name: want.Name, Keep: int64(cmp.Or(want.Keep, agenttools.DefaultKeepDays)),
			MakerKind: sc.By.Kind, MakerID: sc.By.ID, MakerName: textcap.Line(sc.By.Name, maxName), CreatedAt: now.Unix(), UsedAt: now.Unix(),
		}
		if want.Keep == agenttools.KeepRun {
			row.Run = sc.ID
		}
		err = s.o.Store.AddBrowserSession(ctx, db.AddBrowserSessionParams{
			Profile: row.Profile, Name: row.Name, Run: row.Run, MakerKind: row.MakerKind, MakerID: row.MakerID, MakerName: row.MakerName, Keep: row.Keep, CreatedAt: row.CreatedAt, UsedAt: row.UsedAt,
		})
	}
	if err != nil {
		return Use{}, nil, err
	}
	s.step++
	once := fmt.Sprintf("call %d", s.step)
	s.hold(row.Profile, once)
	if sc.ID != "" {
		s.live[sc.ID] = true
		s.hold(row.Profile, sc.ID)
	}
	return Use{Profile: row.Profile, Name: row.Name, made: made}, func(err error) { s.done(ctx, row.Profile, once, sc, made && err != nil) }, nil
}

func (s *Service) hold(profile, by string) {
	if s.held[profile] == nil {
		s.held[profile] = map[string]int{}
	}
	s.held[profile][by]++
}

func (s *Service) let(profile, by string) {
	if n := s.held[profile]; n != nil {
		if delete(n, by); len(n) == 0 {
			delete(s.held, profile)
		}
	}
}

// done ends a call. A session whose first page did not open is not kept, unless somebody else uses it by now.
func (s *Service) done(ctx context.Context, profile, once string, sc Scope, failed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.let(profile, once)
	if !failed {
		return
	}
	others := len(s.held[profile])
	if sc.ID != "" && s.held[profile][sc.ID] > 0 {
		others--
	}
	if others > 0 || s.held[profile][sc.ID] > 1 {
		return
	}
	s.let(profile, sc.ID)
	if err := s.o.Store.EndBrowserSession(context.WithoutCancel(ctx), profile); err != nil {
		s.o.Log.Warn("browser session not given up", "err", err)
	}
	s.wake()
}

// rows are the sessions that are not on their way out.
func (s *Service) rows(ctx context.Context) ([]db.BrowserSession, error) {
	rows, err := s.o.Store.BrowserSessions(ctx)
	return slices.DeleteFunc(rows, func(r db.BrowserSession) bool { return r.Removing != 0 }), err
}

func missing(name string, sc Scope, rows []db.BrowserSession) error {
	return fmt.Errorf("%w: there is no browser session %q; opening a page in it makes it. %s", agenttools.ErrNotFound, name, there(names(sc, rows)))
}

// Gone is the answer when the phone does not know a session that is on the list.
func (s *Service) Gone(ctx context.Context, sc Scope, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.rows(ctx)
	if err != nil {
		return err
	}
	return missing(name, sc, slices.DeleteFunc(rows, func(r db.BrowserSession) bool { return r.Name == name }))
}

func there(list string) string {
	if list == "" {
		return "There are none now."
	}
	return "There are: " + list + "."
}

// names are the sessions a caller can use. Those of another run are only counted.
func names(sc Scope, rows []db.BrowserSession) string {
	var out []string
	others := 0
	for _, r := range rows {
		if r.Run != "" && r.Run != sc.ID {
			others++
			continue
		}
		out = append(out, r.Name)
	}
	slices.Sort(out)
	if others > 0 {
		out = append(out, fmt.Sprintf("%d of other runs", others))
	}
	return strings.Join(out, ", ")
}

// Others are the profiles that belong to runs other than the caller's.
func (s *Service) Others(ctx context.Context, sc Scope) (map[string]bool, error) {
	rows, err := s.o.Store.BrowserSessions(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range rows {
		if r.Run != "" && r.Run != sc.ID {
			out[r.Profile] = true
		}
	}
	return out, nil
}

// Names says what the owner and agents call the sessions of the phone, by profile.
func (s *Service) Names(ctx context.Context) (map[string]string, error) {
	rows, err := s.o.Store.BrowserSessions(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Profile] = r.Name
	}
	return out, nil
}
