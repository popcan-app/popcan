package packs

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/packs/check"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

// From is where packs are read, internal/packs/sources.
type From interface {
	List(ctx context.Context) ([]sources.Source, error)
	Packs(ctx context.Context) ([]sources.Listed, error)
	Pack(ctx context.Context, source, id string) (packfile.Pack, error)
	Withdrawn(ctx context.Context, source string) ([]packfile.Withdrawal, error)
	Look(ctx context.Context, id string) (sources.Source, error)
}

// Code is internal/skills as packs need it.
type Code interface {
	check.Skills
	LandPack(ctx context.Context, c skills.Caller, l skills.PackLanding) (skills.PackLanded, error)
	PackBase(ctx context.Context, pack string) (map[string]string, error)
	SetPackBase(ctx context.Context, pack string, files map[string]string) error
	PausePack(ctx context.Context, slugs []string, why string) error
	Settings(ctx context.Context, slug string) ([]skills.SkillSetting, error)
	SetSettings(ctx context.Context, slug string, values map[string]any) error
	Delete(ctx context.Context, slug, author string) error
}

// Workspace is what is on main below some folders, by path, without what Popcan writes there itself.
type Workspace interface {
	Files(ctx context.Context, folders []string) (map[string]string, error)
}

// Declares reads the settings code asks for before it has landed, by module.
type Declares interface {
	Declared(ctx context.Context, files map[string]string) (map[string][]skills.SkillSetting, error)
}

// AppHere is the app of a pack as the phone has it.
type AppHere struct {
	There    bool
	Version  string
	Code     int64
	Language string
	Signers  []string
}

type Phone interface {
	App(ctx context.Context, pkg string) (AppHere, error)
	// Install fetches the app from its store and returns once it is there.
	Install(ctx context.Context, pkg, name string) error
}

// Runs runs functions of a pack that landed.
type Runs interface {
	// Ready runs a function that only reads.
	Ready(ctx context.Context, ref string) (bool, error)
	// First runs one that stops before it pays, sends or deletes.
	First(ctx context.Context, ref string) error
}

// ServerLook is what a compose file of a pack would do here.
type ServerLook struct {
	Wishes []spec.Wish
	// Misfit says that the owner's own changes of the setup do not fit this file.
	Misfit bool
	// Refused is why Popcan does not run this file, empty when it does.
	Refused string
}

// Server is internal/serverapps. What it starts it follows to the end; ErrWaits says that the owner is asked something there.
type Server interface {
	Has(ctx context.Context, app string) (bool, error)
	Look(ctx context.Context, app string, f serverapps.PackFiles) (ServerLook, error)
	Install(ctx context.Context, app string) error
	Update(ctx context.Context, app string) error
	Back(ctx context.Context, app string) error
	Remove(ctx context.Context, app string, data bool) error
}

// Conflict is one file both sides changed, in its three versions. nil is a file that is not there.
type Conflict struct {
	Path             string
	Base, Mine, Next *string
}

// Joining is what an agent is asked to do in a chat of the owner.
type Joining struct {
	Title string
	Text  string
	// Files is the state the draft of the chat begins with, and Gone what it takes away.
	Files map[string]string
	Gone  []string
}

type Chats interface {
	Begin(ctx context.Context, j Joining) (chat string, err error)
	// Draft is what these folders hold in the draft of the chat.
	Draft(ctx context.Context, chat string, folders []string) (map[string]string, error)
}

type TellKind string

const (
	TellAsks      TellKind = "asks"
	TellNewer     TellKind = "newer"
	TellWithdrawn TellKind = "withdrawn"
	// TellServer is a server app the source took back: it goes on.
	TellServer TellKind = "withdrawn-server"
)

type Tell struct {
	Kind             TellKind
	Source, Pack     string
	Name, SourceName string
	Version          int
	Why, By          string
}

type Options struct {
	Store     *store.Store
	From      From
	Code      Code
	Workspace Workspace
	Declares  Declares
	Phone     Phone
	Runs      Runs
	Server    Server
	Chats     Chats
	// Filled says whether the Stash has an entry for a slot.
	Filled func(ctx context.Context, slot string) bool
	Agreed func(ctx context.Context) int
	Agree  func(ctx context.Context, version int) error
	Tell   func(ctx context.Context, t Tell)
	// Version is that of Popcan and Processor that of this machine.
	Version, Processor string
	Now                func() time.Time
	Log                *slog.Logger
}

var (
	// ErrWaits is a step that goes on when the owner did something.
	ErrWaits = errors.New("packs: the owner has to do something first")
	// ErrNoStore is an app no store of this server has.
	ErrNoStore = errors.New("packs: no store of this server has the app")
)

type Service struct {
	o Options

	ctx  context.Context //nolint:containedctx // the life of the work begun by requests
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu   sync.Mutex
	runs map[string]*running
	// kept holds what was computed for a card, by everything it was computed from.
	kept  map[string]*card
	order []string
	// room keeps one card at a time busy with the engine.
	room chan struct{}
	// apps are the server apps read last, by source, pack and digest.
	apps map[string]readApp
}

type running struct {
	stop context.CancelFunc
	done chan struct{}
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Tell == nil {
		o.Tell = func(context.Context, Tell) {}
	}
	s := &Service{o: o, runs: map[string]*running{}, kept: map[string]*card{}, room: make(chan struct{}, 1)}
	s.ctx, s.stop = context.WithCancel(context.Background())
	return s
}

// Close stops the work. It goes on from the same step after the next start.
func (s *Service) Close() error {
	s.stop()
	s.wg.Wait()
	return nil
}
