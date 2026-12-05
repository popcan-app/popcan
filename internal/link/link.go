package link

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/sign"

	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrOff        = errors.New("link: switched off")
	ErrUnpinned   = errors.New("link: no pinned root key")
	ErrRollback   = errors.New("link: older document refused")
	ErrNoIdentity = errors.New("link: no popcan.app identity")
	ErrNotFound   = errors.New("link: not found")
	ErrFetch      = errors.New("link: portal unreachable")
	ErrDocument   = errors.New("link: document refused")
)

const (
	kindBundle = "bundle"
	kindState  = "state"
	Channel    = "stable"
	MaxNews    = 50
)

type Switches struct {
	Enabled      bool
	News         bool
	Achievements bool
	Portal       string
}

func (s Switches) news() bool         { return s.Enabled && s.News }
func (s Switches) achievements() bool { return s.Enabled && s.Achievements }

type Fetcher interface {
	Bundle(ctx context.Context, portal string) ([]byte, error)
	State(ctx context.Context, portal string, signer sign.Signer) ([]byte, error)
}

type Identity interface {
	Signer(ctx context.Context) (sign.Signer, error)
}

type Options struct {
	Q        *db.Queries
	Root     ed25519.PublicKey
	Fetch    Fetcher
	Identity Identity
	Switches func(context.Context) Switches
	Now      func() time.Time
	Log      *slog.Logger
}

type Service struct {
	opt Options

	mu        sync.Mutex
	bundle    *bundle.Bundle
	state     *bundle.State
	loaded    bool
	lastError string
	lastTry   time.Time
}

func New(opt Options) *Service {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	if opt.Switches == nil {
		opt.Switches = func(context.Context) Switches { return Switches{} }
	}
	return &Service{opt: opt}
}

func (s *Service) pinned() bool { return len(s.opt.Root) == ed25519.PublicKeySize }

func (s *Service) openBundle(raw []byte) (bundle.Bundle, error) {
	env, err := bundle.DecodeEnvelope(raw)
	if err != nil {
		return bundle.Bundle{}, ErrDocument
	}
	b, err := bundle.OpenBundle(s.opt.Root, env, s.opt.Now())
	if err != nil {
		return bundle.Bundle{}, ErrDocument
	}
	return b, nil
}

func (s *Service) openState(raw []byte, want string) (bundle.State, error) {
	env, err := bundle.DecodeEnvelope(raw)
	if err != nil {
		return bundle.State{}, ErrDocument
	}
	st, err := bundle.OpenState(s.opt.Root, env, s.opt.Now(), want)
	if err != nil {
		return bundle.State{}, ErrDocument
	}
	return st, nil
}

func (s *Service) load(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded || !s.pinned() {
		return
	}
	s.loaded = true
	if row, err := s.opt.Q.LinkDocumentGet(ctx, kindBundle); err == nil {
		if b, err := s.openBundle(row.Raw); err == nil {
			s.bundle = &b
		}
	}
	if s.opt.Identity == nil {
		return
	}
	signer, err := s.opt.Identity.Signer(ctx)
	if err != nil {
		return
	}
	if row, err := s.opt.Q.LinkDocumentGet(ctx, kindState); err == nil {
		if st, err := s.openState(row.Raw, signer.ID()); err == nil {
			s.state = &st
		}
	}
}

func (s *Service) current(ctx context.Context) (*bundle.Bundle, *bundle.State) {
	s.load(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bundle, s.state
}

func (s *Service) Refresh(ctx context.Context) error {
	sw := s.opt.Switches(ctx)
	if !sw.news() && !sw.achievements() {
		return ErrOff
	}
	if !s.pinned() {
		return ErrUnpinned
	}
	if s.opt.Fetch == nil {
		return ErrFetch
	}
	s.load(ctx)
	err := s.refreshBundle(ctx, sw.Portal)
	if err == nil && sw.achievements() && s.opt.Identity != nil {
		err = s.refreshState(ctx, sw.Portal)
		if errors.Is(err, ErrNoIdentity) {
			err = nil
		}
	}
	s.mu.Lock()
	s.lastTry = s.opt.Now()
	s.lastError = code(err)
	s.mu.Unlock()
	if err != nil {
		s.opt.Log.Info("popcan.app refresh failed", "code", code(err))
	}
	return err
}

func code(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrRollback):
		return "rollback"
	case errors.Is(err, ErrDocument):
		return "document"
	case errors.Is(err, ErrFetch):
		return "unreachable"
	}
	return "failed"
}

func (s *Service) refreshBundle(ctx context.Context, portal string) error {
	raw, err := s.opt.Fetch.Bundle(ctx, portal)
	if err != nil {
		return ErrFetch
	}
	b, err := s.openBundle(raw)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bundle != nil && b.Version < s.bundle.Version {
		return ErrRollback
	}
	if err := s.opt.Q.LinkDocumentPut(ctx, db.LinkDocumentPutParams{Kind: kindBundle, Version: b.Version, Raw: raw, FetchedAt: s.opt.Now().Unix()}); err != nil {
		return err
	}
	s.bundle = &b
	return nil
}

func (s *Service) refreshState(ctx context.Context, portal string) error {
	signer, err := s.opt.Identity.Signer(ctx)
	if err != nil {
		return ErrNoIdentity
	}
	raw, err := s.opt.Fetch.State(ctx, portal, signer)
	if err != nil {
		return ErrFetch
	}
	if raw == nil {
		return nil
	}
	st, err := s.openState(raw, signer.ID())
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != nil && s.state.ID == st.ID && st.Revision < s.state.Revision {
		return ErrRollback
	}
	if err := s.opt.Q.LinkDocumentPut(ctx, db.LinkDocumentPutParams{Kind: kindState, Version: st.Revision, Raw: raw, FetchedAt: s.opt.Now().Unix()}); err != nil {
		return err
	}
	s.state = &st
	return nil
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	_ = s.Refresh(ctx)
	tk := time.NewTicker(every)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			_ = s.Refresh(ctx)
		}
	}
}

type LinkStatus struct {
	Enabled       bool   `json:"enabled"`
	News          bool   `json:"news"`
	Achievements  bool   `json:"achievements"`
	Pinned        bool   `json:"pinned"`
	Identity      bool   `json:"identity"`
	BundleVersion int64  `json:"bundleVersion"`
	FetchedAt     int64  `json:"fetchedAt,omitempty"`
	LastTry       int64  `json:"lastTry,omitempty"`
	LastError     string `json:"lastError,omitempty" enum:"rollback,document,unreachable,failed"`
}

func (s *Service) Status(ctx context.Context) LinkStatus {
	sw := s.opt.Switches(ctx)
	b, _ := s.current(ctx)
	out := LinkStatus{Enabled: sw.Enabled, News: sw.news(), Achievements: sw.achievements(), Pinned: s.pinned()}
	if s.opt.Identity != nil {
		_, err := s.opt.Identity.Signer(ctx)
		out.Identity = err == nil
	}
	if b != nil {
		out.BundleVersion = b.Version
		if row, err := s.opt.Q.LinkDocumentGet(ctx, kindBundle); err == nil {
			out.FetchedAt = row.FetchedAt
		}
	}
	s.mu.Lock()
	out.LastError = s.lastError
	if !s.lastTry.IsZero() {
		out.LastTry = s.lastTry.Unix()
	}
	s.mu.Unlock()
	return out
}

func (s *Service) Forget(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bundle, s.state, s.loaded = nil, nil, false
	if err := s.opt.Q.LinkDocumentsClear(ctx); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}
