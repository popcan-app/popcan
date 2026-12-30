// Package holes compares what Popcan runs with the public database of known security holes, OSV.
package holes

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	NPM = "npm"
	Go  = "Go"

	KindPopcan  = "popcan"
	KindSkill   = "skill"
	KindService = "service"
	KindWidget  = "widget"
	KindPage    = "page"

	SettingCheck = "holes.check"
	SettingAgent = "holes.agent"
)

var (
	ErrOff      = errors.New("holes: the check is off")
	ErrNotFound = errors.New("holes: no such thing")
	ErrNothing  = errors.New("holes: nothing to do for an agent")
	// ErrNoAgent is an agent that may not take the work: the owner did not allow it, or no model is there.
	ErrNoAgent = errors.New("holes: no agent takes this")
	// ErrLater is work nobody can take now, as while somebody edits the skill.
	ErrLater = errors.New("holes: later")
	errAway  = errors.New("holes: the database does not answer")
	errWords = errors.New("holes: the database answers something else")
)

// Package is one version of a package, by the names OSV gives ecosystems.
type Package struct {
	Ecosystem string
	Name      string
	Version   string
	// Pinned packages are named by the thing itself, the others came with them.
	Pinned bool
	// Private packages are never asked about: their names may say who asks.
	Private bool
}

// Thing is something that is made of packages. ID is its own within its kind.
type Thing struct {
	Kind     string
	ID       string
	Name     string
	Packages []Package
	// NotRead names the parts whose packages are not known.
	NotRead []string
}

// Source lists the things of some kinds as they are now, without a network.
type Source interface {
	Things(ctx context.Context) ([]Thing, error)
}

type SourceFunc func(ctx context.Context) ([]Thing, error)

func (f SourceFunc) Things(ctx context.Context) ([]Thing, error) { return f(ctx) }

// Hands are what is done about a hole.
type Hands interface {
	// Tell puts one card for the thing before the owner, in the place of an earlier one.
	Tell(ctx context.Context, t HoleThing) error
	// Clear takes the card of a thing away.
	Clear(ctx context.Context, kind, id string) error
	// Give hands the holes of a thing to an agent and names its chat. It answers ErrNoAgent or ErrLater when none takes it.
	Give(ctx context.Context, t HoleThing, byOwner bool) (chat string, err error)
}

type Options struct {
	Q       *db.Queries
	Sources []Source
	Hands   Hands
	// On is the owner's switch; off, nothing is asked.
	On  func(context.Context) bool
	Now func() time.Time
	Log *slog.Logger
	// Client, OSV and Attacks are for tests; without them the public addresses are asked.
	Client  *http.Client
	OSV     string
	Attacks string
}

type Service struct {
	o       Options
	ask     asker
	looking sync.Mutex
	// attacksTried is when CISA was asked last; looking guards it.
	attacksTried time.Time
	// marks guards the rows of holes_things, which are read, changed and written.
	marks  sync.Mutex
	kicked chan struct{}
	mu     sync.Mutex
	busy   bool
	wanted bool
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o, ask: newAsker(o), kicked: make(chan struct{}, 1)}
}

func (s *Service) on(ctx context.Context) bool { return s.o.On == nil || s.o.On(ctx) }
