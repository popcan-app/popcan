// Package help lets the owner ask a sighted person for one step: a link that shows the phone's screen, with or without
// control, to whoever opens it first, until it expires or the owner takes it back. There is no second account.
package help

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	ModeView    = "view"
	ModeControl = "control"

	StateWaiting = "waiting"
	StateOpen    = "open"
	StateEnded   = "ended"

	DefaultMinutes = 15
	MaxMinutes     = 60
	// maxInputsLogged keeps a helper who taps a lot from flooding the audit log.
	maxInputsLogged = 200
	maxRecent       = 10
	privateCheck    = 2 * time.Second
	tokenBytes      = 32
)

var (
	ErrInvalid = errors.New("help: invalid request")
	ErrGone    = errors.New("help: this link was used already, has expired or was taken back")
	ErrPrivate = errors.New("help: the owner is signing in on this screen")
	ErrStore   = errors.New("help: the helper is out, but the end of this link is not stored yet")
)

// Link is what the owner sees of a help link. Its secret is shown once, when it is made.
type Link struct {
	ID       string `json:"id"`
	Mode     string `json:"mode" enum:"view,control"`
	Display  int    `json:"display"`
	Created  int64  `json:"created"`
	Expires  int64  `json:"expires"`
	Opened   int64  `json:"opened,omitempty" doc:"When the helper opened it; nobody else can after that"`
	State    string `json:"state" enum:"waiting,open,ended"`
	Ended    string `json:"ended,omitempty" enum:"revoked,expired,replaced"`
	Watching bool   `json:"watching" doc:"The helper's screen is connected now"`
	Inputs   int    `json:"inputs" doc:"Taps, swipes, keys and text the helper sent"`
}

// Recorder writes what a helper did into the audit log; audit.Log is one.
type Recorder interface {
	Record(ctx context.Context, actor, action, target string, status int) error
}

// Screen shows a display to a helper; devicesapi.Handler is one.
type Screen interface {
	Helper(ctx context.Context, w http.ResponseWriter, r *http.Request, display int, control bool, acted func())
}

type Deps struct {
	Screen Screen
	Audit  Recorder
	// Private says whether a display shows the owner's own sign-in, which nobody else may see.
	Private func(display int) bool
	Now     func() time.Time
	// Q keeps links across a restart: only hashes of their secrets, never the secrets. Nil keeps them in memory.
	Q *db.Queries
}

type link struct {
	Link
	token   [32]byte
	helper  [32]byte
	claimed bool
	ctx     context.Context
	cancel  context.CancelFunc
	timer   *time.Timer
	conns   int
}

// Service holds at most one help link; making another ends the one before. A link outlives a restart of the server.
type Service struct {
	d      Deps
	mu     sync.Mutex
	cur    *link
	recent []Link
	// owed are ended links whose end the database did not take yet.
	owed []Link
}

func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Private == nil {
		d.Private = func(int) bool { return false }
	}
	return &Service{d: d}
}

func secret() (string, [32]byte) {
	b := make([]byte, tokenBytes)
	_, _ = rand.Read(b)
	s := base64.RawURLEncoding.EncodeToString(b)
	return s, sha256.Sum256([]byte(s))
}

func (s *Service) save(l Link, token, helper [32]byte) error {
	if s.d.Q == nil {
		return nil
	}
	p := db.SaveHelpLinkParams{ID: l.ID, Mode: l.Mode, Display: int64(l.Display), CreatedAt: l.Created, ExpiresAt: l.Expires, OpenedAt: l.Opened, TokenHash: []byte{}, HelperHash: []byte{}, State: l.State, Ended: l.Ended, Inputs: int64(l.Inputs)}
	if l.State != StateEnded {
		p.TokenHash, p.HelperHash = token[:], helper[:]
	}
	ctx := context.Background()
	if err := s.d.Q.SaveHelpLink(ctx, p); err != nil {
		return err
	}
	_ = s.d.Q.PruneHelpLinks(ctx)
	return nil
}

func (s *Service) saveEnd(l Link) error {
	if err := s.save(l, [32]byte{}, [32]byte{}); err != nil {
		s.mu.Lock()
		s.owed = append(s.owed, l)
		s.mu.Unlock()
		return ErrStore
	}
	return nil
}

func (s *Service) settle() {
	s.mu.Lock()
	owed := s.owed
	s.owed = nil
	s.mu.Unlock()
	for _, l := range owed {
		_ = s.saveEnd(l)
	}
}

// Load takes up the links of the last run: one still in time goes on, with the helper who opened it; the rest end.
func (s *Service) Load(ctx context.Context) error {
	if s.d.Q == nil {
		return nil
	}
	rows, err := s.d.Q.ListHelpLinks(ctx)
	if err != nil {
		return err
	}
	now := s.d.Now()
	var ended []Link
	for _, r := range rows {
		l := Link{ID: r.ID, Mode: r.Mode, Display: int(r.Display), Created: r.CreatedAt, Expires: r.ExpiresAt, Opened: r.OpenedAt, State: r.State, Ended: r.Ended, Inputs: int(r.Inputs)}
		if l.State == StateEnded {
			ended = append(ended, l)
			continue
		}
		var token, helper [32]byte
		if copy(token[:], r.TokenHash) != len(token) || now.Unix() >= l.Expires || s.cur != nil {
			why := "expired"
			if s.cur != nil && now.Unix() < l.Expires {
				why = "replaced"
			}
			l.State, l.Ended = StateEnded, why
			_ = s.saveEnd(l)
			s.record(l.ID, "help-"+why)
			ended = append(ended, l)
			continue
		}
		claimed := copy(helper[:], r.HelperHash) == len(helper) && helper != [32]byte{}
		c := &link{Link: l, token: token, helper: helper, claimed: claimed}
		c.ctx, c.cancel = context.WithCancel(context.Background())
		s.mu.Lock()
		s.cur = c
		c.timer = time.AfterFunc(time.Unix(l.Expires, 0).Sub(now), func() { _ = s.end(c, "expired") })
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.recent = append(s.recent, ended...)
	if len(s.recent) > maxRecent {
		s.recent = s.recent[:maxRecent]
	}
	s.mu.Unlock()
	return nil
}

func (s *Service) record(id, action string) {
	if s.d.Audit != nil {
		_ = s.d.Audit.Record(context.Background(), "helper:"+id, action, id, http.StatusOK)
	}
}

// Create makes a new link and ends the one before. It answers the link and its secret, which only the owner gets, once.
func (s *Service) Create(mode string, minutes, display int) (Link, string, error) {
	if mode == "" {
		mode = ModeView
	}
	if minutes == 0 {
		minutes = DefaultMinutes
	}
	if (mode != ModeView && mode != ModeControl) || minutes < 1 || minutes > MaxMinutes || display < 0 {
		return Link{}, "", ErrInvalid
	}
	tok, hash := secret()
	now := s.d.Now()
	l := &link{ID: ids.New("hl_"), Mode: mode, Display: display, Created: now.Unix(), Expires: now.Add(time.Duration(minutes) * time.Minute).Unix(), State: StateWaiting, token: hash}
	l.ctx, l.cancel = context.WithCancel(context.Background())
	s.mu.Lock()
	old := s.cur
	s.cur = l
	l.timer = time.AfterFunc(time.Duration(minutes)*time.Minute, func() { _ = s.end(l, "expired") })
	out := l.Link
	s.mu.Unlock()
	_ = s.save(out, hash, [32]byte{})
	if old != nil {
		why := "replaced"
		if now.Unix() >= old.Expires {
			why = "expired"
		}
		_ = s.end(old, why)
	}
	return out, tok, nil
}

func (s *Service) end(l *link, why string) error {
	s.mu.Lock()
	if l.State == StateEnded {
		s.mu.Unlock()
		return nil
	}
	l.State, l.Ended, l.Watching = StateEnded, why, false
	l.timer.Stop()
	if s.cur == l {
		s.cur = nil
	}
	s.recent = append([]Link{l.Link}, s.recent...)
	if len(s.recent) > maxRecent {
		s.recent = s.recent[:maxRecent]
	}
	out := l.Link
	s.mu.Unlock()
	l.cancel()
	err := s.saveEnd(out)
	s.record(l.ID, "help-"+why)
	return err
}

// Revoke ends a link at once, and the helper's screen with it. ErrStore says a restart could still bring the link back.
func (s *Service) Revoke(id string) error {
	s.mu.Lock()
	l := s.cur
	s.mu.Unlock()
	if l == nil || l.ID != id {
		return ErrGone
	}
	return s.end(l, "revoked")
}

// Links is the current link, if any, and the ones that ended lately.
func (s *Service) Links() (*Link, []Link) {
	s.settle()
	s.mu.Lock()
	defer s.mu.Unlock()
	var cur *Link
	if s.cur != nil {
		c := s.cur.Link
		cur = &c
	}
	return cur, append([]Link(nil), s.recent...)
}

// Helping says how a helper sees the phone now: view, control or nobody ("").
func (s *Service) Helping() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil || !s.cur.Watching {
		return ""
	}
	return s.cur.Mode
}

func (s *Service) live(now time.Time) *link {
	if s.cur == nil || s.cur.State == StateEnded || now.Unix() >= s.cur.Expires {
		return nil
	}
	return s.cur
}

// Claim opens the link for the first person who brings its secret, and gives them their own key for the screen. Anyone
// after them, with the same secret, gets ErrGone.
func (s *Service) Claim(token string) (Link, string, error) {
	h := sha256.Sum256([]byte(token))
	s.mu.Lock()
	l := s.live(s.d.Now())
	if l == nil || subtle.ConstantTimeCompare(h[:], l.token[:]) != 1 || l.claimed {
		s.mu.Unlock()
		return Link{}, "", ErrGone
	}
	key, kh := secret()
	l.claimed, l.helper, l.Opened, l.State = true, kh, s.d.Now().Unix(), StateOpen
	out, th := l.Link, l.token
	s.mu.Unlock()
	_ = s.save(out, th, kh)
	s.record(l.ID, "help-opened")
	return out, key, nil
}

// Helper finds the link of a helper's key.
func (s *Service) Helper(key string) (Link, bool) {
	l := s.byKey(key)
	if l == nil {
		return Link{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return l.Link, true
}

func (s *Service) byKey(key string) *link {
	if key == "" {
		return nil
	}
	h := sha256.Sum256([]byte(key))
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.live(s.d.Now())
	if l == nil || !l.claimed || subtle.ConstantTimeCompare(h[:], l.helper[:]) != 1 {
		return nil
	}
	return l
}

// Watch shows the screen to the helper with this key until the link ends or they leave.
func (s *Service) Watch(w http.ResponseWriter, r *http.Request, key string) error {
	l := s.byKey(key)
	if l == nil {
		return ErrGone
	}
	if s.d.Private(l.Display) {
		return ErrPrivate
	}
	s.mu.Lock()
	l.conns++
	l.Watching = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		l.conns--
		l.Watching = l.conns > 0 && l.State != StateEnded
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(l.ctx, cancel)
	defer stop()
	go func() {
		t := time.NewTicker(privateCheck)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if s.d.Private(l.Display) {
					cancel()
					return
				}
			}
		}
	}()
	acted := func() {
		s.mu.Lock()
		l.Inputs++
		n := l.Inputs
		s.mu.Unlock()
		if s.d.Q != nil {
			_ = s.d.Q.SetHelpLinkInputs(context.Background(), db.SetHelpLinkInputsParams{Inputs: int64(n), ID: l.ID})
		}
		if n <= maxInputsLogged {
			s.record(l.ID, "help-input")
		}
	}
	s.d.Screen.Helper(ctx, w, r, l.Display, l.Mode == ModeControl, acted)
	return nil
}
