// Package watch looks for the next version of Popcan and says what this one is.
package watch

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/release"
	"github.com/popcan-app/popcan/internal/release/signed"
)

const (
	// first leaves a server that just started alone.
	first = 5 * time.Minute
	every = 24 * time.Hour
	again = time.Hour
	limit = 2 * time.Minute
)

// Kinds of a version, and why the last look found nothing it may trust.
const (
	KindRelease = "release"
	KindMain    = "main"
	KindOwn     = "own"

	ProblemAway      = "away"
	ProblemSignature = "signature"
)

// ReleaseNext is a version that is newer than the one that runs. Its signature fits.
type ReleaseNext struct {
	Version string `json:"version,omitempty" doc:"Absent for a newer build of main, which has no number"`
	Digest  string `json:"digest"`
}

// ReleaseStatus is what runs and what comes.
type ReleaseStatus struct {
	Version   string                `json:"version"`
	Kind      string                `json:"kind" enum:"release,main,own" doc:"main: a test version of the last push. own: built by the owner, so Popcan looks for nothing newer"`
	Digest    string                `json:"digest,omitempty" doc:"The image of the server; absent for one that was built here"`
	Tested    release.ReleaseTested `json:"tested" doc:"What this version was tried with. A release uses exactly these, unless a setting names another image; main uses the newest phone and the newest program for speech"`
	Next      *ReleaseNext          `json:"next,omitempty" doc:"Absent while nothing newer is known. popcan-server on the machine installs it"`
	CheckedAt int64                 `json:"checkedAt,omitempty" doc:"When Popcan last looked, in Unix seconds"`
	Problem   string                `json:"problem,omitempty" enum:"away,signature" doc:"Why the last look found nothing. away: the registry did not answer. signature: what is offered was not built by Popcan, or is older, and is not installed"`
}

// Finder is a signed.Checker.
type Finder interface {
	Find(ctx context.Context, ref string) (string, error)
	Next(ctx context.Context) (signed.Release, error)
}

// Options of a Service. Own names the published image that runs, and fails for one that was built here.
type Options struct {
	Finder  Finder
	Version string
	Own     func(context.Context) (string, error)
	Now     func() time.Time
	Log     *slog.Logger
}

// Service looks once a day.
type Service struct {
	o       Options
	looking sync.Mutex
	mu      sync.Mutex
	seen    seen
}

type seen struct {
	next    *ReleaseNext
	at      int64
	problem string
}

func New(o Options) *Service { return &Service{o: o} }

func (s *Service) kind(own string) string {
	switch {
	case own == "":
		return KindOwn
	case release.Is(s.o.Version):
		return KindRelease
	case strings.HasPrefix(s.o.Version, "main-"):
		return KindMain
	}
	return KindOwn
}

func (s *Service) own(ctx context.Context) string {
	if s.o.Own == nil {
		return ""
	}
	digest, err := s.o.Own(ctx)
	if err != nil {
		return ""
	}
	return digest
}

// Status asks no network.
func (s *Service) Status(ctx context.Context) ReleaseStatus { return s.status(s.own(ctx)) }

func (s *Service) status(own string) ReleaseStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ReleaseStatus{Version: s.o.Version, Kind: s.kind(own), Digest: own, Tested: release.Tested, Next: s.seen.next, CheckedAt: s.seen.at, Problem: s.seen.problem}
}

// Look asks the registry now. Two looks at once are one after the other.
func (s *Service) Look(ctx context.Context) (ReleaseStatus, error) {
	s.looking.Lock()
	defer s.looking.Unlock()
	own := s.own(ctx)
	kind := s.kind(own)
	if kind == KindOwn {
		return s.status(own), nil
	}
	asked, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	next, err := s.newer(asked, kind, own)
	if ctx.Err() != nil {
		return ReleaseStatus{}, ctx.Err()
	}
	now := seen{next: next, at: s.o.Now().Unix()}
	switch {
	case errors.Is(err, signed.ErrNone):
	case errors.Is(err, signed.ErrRefused):
		s.o.Log.Warn("a newer version is not taken", "why", err)
		now.problem = ProblemSignature
	case err != nil:
		now.problem = ProblemAway
	}
	s.mu.Lock()
	if now.problem == ProblemAway {
		now.next = s.seen.next
	}
	s.seen = now
	s.mu.Unlock()
	return s.status(own), nil
}

func (s *Service) newer(ctx context.Context, kind, own string) (*ReleaseNext, error) {
	if kind == KindMain {
		image, err := s.o.Finder.Find(ctx, signed.Server+":main")
		if err != nil {
			return nil, err
		}
		if _, digest, _ := strings.Cut(image, "@"); digest != own {
			return &ReleaseNext{Digest: digest}, nil
		}
		return nil, nil
	}
	next, err := s.o.Finder.Next(ctx)
	if err != nil || !release.Newer(next.Version, s.o.Version) {
		return nil, err
	}
	return &ReleaseNext{Version: next.Version, Digest: next.Digest}, nil
}

// Run looks once a day until ctx ends, and sooner after a look the registry did not answer.
func (s *Service) Run(ctx context.Context) {
	for wait := first; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		if r, err := s.Look(ctx); err != nil || r.Problem == ProblemAway {
			wait = again
		}
	}
}
