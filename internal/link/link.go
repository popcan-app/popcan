package link

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/ingest"
	"github.com/popcan-app/contracts/sign"

	"github.com/popcan-app/popcan/internal/link/assets"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrOff        = errors.New("link: switched off")
	ErrUnpinned   = errors.New("link: no pinned root key")
	ErrRollback   = errors.New("link: older document refused")
	ErrNoIdentity = errors.New("link: no popcan.app identity")
	ErrNotFound   = errors.New("link: not found")
	ErrFetch      = errors.New("link: portal unreachable")
	ErrNoService  = errors.New("link: the portal's site has no link service")
	ErrDocument   = errors.New("link: document refused")
	ErrMerged     = errors.New("link: this ID was merged into another")
	ErrDeleted    = errors.New("link: this ID was deleted")
	ErrInput      = errors.New("link: invalid input")
)

type Busy struct{ After time.Duration }

func (b *Busy) Error() string { return "link: popcan.app asks to retry later" }

const (
	kindBundle = "bundle"
	kindState  = "state"
	MaxNews    = 50
)

type Switches struct {
	Enabled bool
	Portal  string
}

type Fetcher interface {
	Bundle(ctx context.Context, portal string) ([]byte, error)
	State(ctx context.Context, portal string, signer sign.Signer) ([]byte, error)
	Asset(ctx context.Context, a bundle.Asset, limit int64) ([]byte, error)
	Delete(ctx context.Context, portal string, signer sign.Signer) error
	Export(ctx context.Context, portal string, signer sign.Signer, body []byte) error
	ExportRead(ctx context.Context, portal string, signer sign.Signer) ([]byte, error)
	Merge(ctx context.Context, portal string, from, into sign.Signer, body []byte) error
	// Batch and EraseStatistics fail only without an answer that can be read.
	Batch(ctx context.Context, portal string, signer sign.Signer, body []byte, at time.Time) (ingest.Answer, error)
	EraseStatistics(ctx context.Context, portal string, signer sign.Signer, at time.Time) (ingest.Answer, error)
	// Letter and Box fail only without an answer that can be read. A 404 is an answer: there is no box.
	Letter(ctx context.Context, portal string, signer sign.Signer, body []byte) (ingest.Answer, error)
	Box(ctx context.Context, portal string, signer sign.Signer) ([]byte, ingest.Answer, error)
}

type Identity interface {
	Signer(ctx context.Context) (sign.Signer, error)
}

type Options struct {
	Q        *db.Queries
	Root     ed25519.PublicKey
	Fetch    Fetcher
	Identity Identity
	Assets   *assets.Cache
	Switches func(context.Context) Switches
	// Counts says whether statistics are on.
	Counts func(context.Context) bool
	// IDChanged is told after the server got another ID, lost it or asked popcan.app to delete it.
	IDChanged func(context.Context)
	Now       func() time.Time
	Rand      io.Reader
	Log       *slog.Logger
}

type Service struct {
	opt Options

	mu        sync.Mutex
	bundle    *bundle.Bundle
	state     *bundle.State
	loaded    bool
	lastError string
	lastTry   time.Time
	notBefore time.Time

	fetches fetches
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
	if opt.Rand == nil {
		opt.Rand = rand.Reader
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
	signer, err := s.signer(ctx)
	if err != nil {
		return
	}
	if row, err := s.opt.Q.LinkDocumentGet(ctx, kindState); err == nil {
		if st, err := s.openState(row.Raw, signer.ID()); err == nil {
			s.state = &st
		}
	}
}

func (s *Service) signer(ctx context.Context) (sign.Signer, error) {
	if s.opt.Identity == nil {
		return nil, ErrNoIdentity
	}
	signer, err := s.opt.Identity.Signer(ctx)
	if err != nil || signer == nil {
		return nil, ErrNoIdentity
	}
	return signer, nil
}

func (s *Service) current(ctx context.Context) (*bundle.Bundle, *bundle.State) {
	s.load(ctx)
	s.mu.Lock()
	b, st := s.bundle, s.state
	s.mu.Unlock()
	if st != nil {
		if signer, err := s.signer(ctx); err != nil || signer.ID() != st.ID {
			st = nil
		}
	}
	return b, st
}

func (s *Service) gate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if wait := s.notBefore.Sub(s.opt.Now()); wait > 0 {
		return &Busy{After: wait}
	}
	return nil
}

func (s *Service) remote(err error) error {
	var busy *Busy
	switch {
	case err == nil:
		return nil
	case errors.As(err, &busy):
		after := min(max(busy.After, time.Minute), 7*24*time.Hour)
		s.mu.Lock()
		s.notBefore = s.opt.Now().Add(after)
		s.mu.Unlock()
		return &Busy{After: after}
	case errors.Is(err, ErrMerged), errors.Is(err, ErrDeleted), errors.Is(err, ErrDocument):
		return err
	}
	return ErrFetch
}

func (s *Service) Refresh(ctx context.Context) error {
	sw := s.opt.Switches(ctx)
	if !sw.Enabled {
		return ErrOff
	}
	if !s.pinned() {
		return ErrUnpinned
	}
	if s.opt.Fetch == nil {
		return ErrFetch
	}
	if err := s.gate(); err != nil {
		return err
	}
	s.load(ctx)
	err := s.refreshBundle(ctx, sw.Portal)
	if err == nil {
		err = s.refreshState(ctx, sw.Portal)
		if errors.Is(err, ErrNoIdentity) {
			err = nil
		}
	}
	s.mu.Lock()
	s.lastTry = s.opt.Now()
	s.lastError = code(err)
	s.mu.Unlock()
	if err != nil && !errors.Is(err, ErrNoService) {
		s.opt.Log.Info("popcan.app refresh failed", "code", code(err))
	}
	return err
}

func code(err error) string {
	var busy *Busy
	switch {
	case err == nil:
		return ""
	case errors.As(err, &busy):
		return "busy"
	case errors.Is(err, ErrRollback):
		return "rollback"
	case errors.Is(err, ErrDocument):
		return "document"
	case errors.Is(err, ErrMerged):
		return "merged"
	case errors.Is(err, ErrDeleted):
		return "deleted"
	case errors.Is(err, ErrNoService):
		return "no-service"
	case errors.Is(err, ErrFetch):
		return "unreachable"
	}
	return "failed"
}

func (s *Service) refreshBundle(ctx context.Context, portal string) error {
	s.mu.Lock()
	held := s.bundle != nil
	s.mu.Unlock()
	raw, err := s.opt.Fetch.Bundle(ctx, portal)
	if errors.Is(err, ErrNoService) && !held {
		return ErrNoService
	}
	if err != nil {
		return s.remote(err)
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
	if s.opt.Assets != nil {
		refs := referenced(&b)
		s.opt.Assets.Retain(func(sha string) bool { _, ok := refs[sha]; return ok })
	}
	return nil
}

func (s *Service) refreshState(ctx context.Context, portal string) error {
	signer, err := s.signer(ctx)
	if err != nil {
		return err
	}
	raw, err := s.opt.Fetch.State(ctx, portal, signer)
	if err != nil {
		return s.remote(err)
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
	if now, err := s.signer(ctx); err != nil || now.ID() != st.ID {
		return nil
	}
	if s.state != nil && s.state.ID == st.ID && st.Revision < s.state.Revision {
		return ErrRollback
	}
	if err := s.opt.Q.LinkDocumentPut(ctx, db.LinkDocumentPutParams{Kind: kindState, Version: st.Revision, Raw: raw, FetchedAt: s.opt.Now().Unix()}); err != nil {
		return err
	}
	s.state = &st
	return nil
}

type LinkStatus struct {
	Enabled           bool     `json:"enabled" doc:"Off only when the server was started with POPCAN_APP_LINK=off"`
	Receives          []string `json:"receives" enum:"news-request,id-request,statistics" doc:"What popcan.app gets by itself, besides the internet address it comes from: news-request, a request without anything about this server; id-request, a request signed by the popcan.app ID for its own achievements, only while there is an ID; statistics, how Popcan is used, signed by the same ID, as stats-get says"`
	Pinned            bool     `json:"pinned"`
	Identity          bool     `json:"identity"`
	WordsKept         bool     `json:"wordsKept" doc:"The owner said that the 12 words of the ID are written down; false without an ID"`
	ID                string   `json:"id,omitempty"`
	ShortID           string   `json:"shortId,omitempty"`
	BundleVersion     int64    `json:"bundleVersion"`
	FetchedAt         int64    `json:"fetchedAt,omitempty"`
	LastTry           int64    `json:"lastTry,omitempty"`
	LastError         string   `json:"lastError,omitempty" enum:"busy,rollback,document,merged,deleted,no-service,unreachable,failed" doc:"no-service: the site answers, but nothing behind it serves the link yet"`
	RetryAt           int64    `json:"retryAt,omitempty"`
	ExportRequestedAt int64    `json:"exportRequestedAt,omitempty"`
}

func (s *Service) Status(ctx context.Context) LinkStatus {
	sw := s.opt.Switches(ctx)
	b, _ := s.current(ctx)
	out := LinkStatus{Enabled: sw.Enabled, Receives: []string{}, Pinned: s.pinned()}
	if sw.Enabled {
		out.Receives = append(out.Receives, "news-request")
	}
	if signer, err := s.signer(ctx); err == nil {
		if sw.Enabled {
			out.Receives = append(out.Receives, "id-request")
			if s.opt.Counts != nil && s.opt.Counts(ctx) {
				out.Receives = append(out.Receives, "statistics")
			}
		}
		out.Identity = true
		out.ID = signer.ID()
		out.ShortID = shortID(signer.ID())
		if row, err := s.opt.Q.LinkIdentityGet(ctx); err == nil {
			out.WordsKept = row.WordsKeptAt > 0
		}
	}
	if b != nil {
		out.BundleVersion = b.Version
		if row, err := s.opt.Q.LinkDocumentGet(ctx, kindBundle); err == nil {
			out.FetchedAt = row.FetchedAt
		}
	}
	if at, err := s.opt.Q.LinkExportLatest(ctx); err == nil && s.opt.Now().Sub(time.Unix(at, 0)) < exportLifetime {
		out.ExportRequestedAt = at
	}
	s.mu.Lock()
	out.LastError = s.lastError
	if !s.lastTry.IsZero() {
		out.LastTry = s.lastTry.Unix()
	}
	if s.notBefore.After(s.opt.Now()) {
		out.RetryAt = s.notBefore.Unix()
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
	if err := s.opt.Q.LinkExportsClear(ctx); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if s.opt.Assets != nil {
		s.opt.Assets.Clear()
	}
	if k, ok := s.opt.Identity.(IdentityStore); ok {
		return k.Forget(ctx)
	}
	return nil
}

func retrySeconds(err error) string {
	if busy, ok := errors.AsType[*Busy](err); ok {
		return strconv.Itoa(max(1, int(busy.After.Round(time.Second)/time.Second)))
	}
	return ""
}
