package opened

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	mainDisplay = 0
	// ownersMain stands in the displays of a chain for a main screen the owner used meanwhile.
	ownersMain = -1

	// Pile is the chain of what Popcan had left open before it noted what it opens.
	Pile = "pile"
)

// Chain is one automation that is not over.
type Chain struct {
	Name     string
	Chat     string
	Displays []int
}

type chain struct {
	chat string
	// before is what was open when the chain began. Nothing of a chain that could not find out is ever closed.
	before   map[string]bool
	known    bool
	displays []int
	idle     bool
}

type app struct {
	chain string
	over  int64
}

// Shown is an app with a task on a display.
type Shown struct {
	App     string
	Display int
}

type Options struct {
	Q   *db.Queries
	Now func() time.Time
	Log *slog.Logger
	// Skip are the apps that are never noted.
	Skip func(app string) bool
	// Soon says whether the same automation, or another that needs the app, starts within minutes.
	Soon func(ctx context.Context) func(app, chain string) bool
}

// Service knows which apps automations opened. It decides nothing about the phone and never calls it.
type Service struct {
	o Options

	mu     sync.Mutex
	chains map[string]*chain
	apps   map[string]app
}

func New(ctx context.Context, o Options) (*Service, error) {
	s := &Service{o: o, chains: map[string]*chain{}, apps: map[string]app{}}
	chains, err := o.Q.AppChains(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range chains {
		c := &chain{chat: r.Chat, before: map[string]bool{}}
		var before []string
		c.known = json.Unmarshal([]byte(r.Before), &before) == nil && before != nil
		for _, a := range before {
			c.before[a] = true
		}
		_ = json.Unmarshal([]byte(r.Displays), &c.displays)
		s.chains[r.Chain] = c
	}
	apps, err := o.Q.OpenedApps(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range apps {
		s.apps[r.App] = app{chain: r.Chain, over: r.OverAt}
	}
	return s, nil
}

func (s *Service) kept(what string, err error) {
	if err != nil && s.o.Log != nil {
		s.o.Log.Warn("opened apps: could not be stored", "what", what, "err", err)
	}
}

func (s *Service) putChain(ctx context.Context, name string, c *chain) {
	before := []byte("null")
	if c.known {
		before, _ = json.Marshal(append([]string{}, slices.Sorted(maps.Keys(c.before))...))
	}
	displays, _ := json.Marshal(append([]int{}, c.displays...))
	s.kept("chain", s.o.Q.PutAppChain(ctx, db.PutAppChainParams{Chain: name, Chat: c.chat, Before: string(before), Displays: string(displays)}))
}

func (s *Service) putApp(ctx context.Context, name string, a app) {
	s.apps[name] = a
	s.kept("app", s.o.Q.PutOpenedApp(ctx, db.PutOpenedAppParams{App: name, Chain: a.chain, OverAt: a.over}))
}

func (s *Service) dropApp(ctx context.Context, name string) {
	if _, ok := s.apps[name]; ok {
		delete(s.apps, name)
		s.kept("app", s.o.Q.DropOpenedApp(ctx, name))
	}
}

// Goes says whether a chain has begun and is not over.
func (s *Service) Goes(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chains[name] != nil
}

// Begin notes what is open when a chain gets the phone for the first time, and each display it gets. owner says that the
// owner uses the main screen. What an earlier automation left open is Popcan's and does not count as open.
func (s *Service) Begin(ctx context.Context, name, chat string, display int, owner bool, open func() ([]Shown, error)) {
	s.mu.Lock()
	c := s.chains[name]
	s.mu.Unlock()
	fresh := c == nil
	if fresh {
		c = &chain{before: map[string]bool{}}
		list, err := open()
		c.known = err == nil
		s.mu.Lock()
		for _, x := range list {
			if _, ours := s.apps[x.App]; !ours {
				c.before[x.App] = true
			}
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := s.chains[name]; now != nil {
		c, fresh = now, false
	}
	s.chains[name] = c
	c.idle = false
	if display == mainDisplay && (owner || slices.Contains(c.displays, ownersMain)) {
		display = ownersMain
	}
	if !fresh && slices.Contains(c.displays, display) && (chat == "" || c.chat == chat) {
		return
	}
	if chat != "" {
		c.chat = chat
	}
	if !slices.Contains(c.displays, display) {
		c.displays = append(c.displays, display)
	}
	s.putChain(ctx, name, c)
}

// Launching notes an app right before a chain opens it. What another automation has open and still needs stays that one's.
func (s *Service) Launching(ctx context.Context, name, target string) {
	if s.o.Skip(target) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.note(ctx, name, target)
}

func (s *Service) note(ctx context.Context, name, target string) {
	c := s.chains[name]
	if c == nil || !c.known || c.before[target] {
		return
	}
	if a, ok := s.apps[target]; ok && a.over == 0 && (a.chain == name || s.chains[a.chain] != nil) {
		return
	}
	s.putApp(ctx, target, app{chain: name})
}

// OwnerHas is told of an app that somebody opened themselves, or had opened while they wait for it. No automation closes it.
func (s *Service) OwnerHas(ctx context.Context, target string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropApp(ctx, target)
	for name, c := range s.chains {
		if c.known && !c.before[target] {
			c.before[target] = true
			s.putChain(ctx, name, c)
		}
	}
}

// Touched is told which app is in front after somebody worked on the phone by hand. While its automation goes on that is
// help, such as a sign-in, and says nothing about the app.
func (s *Service) Touched(ctx context.Context, target string) {
	s.mu.Lock()
	over := s.apps[target].over > 0
	s.mu.Unlock()
	if over {
		s.OwnerHas(ctx, target)
	}
}

// Owner is told that the owner uses the main screen. From then on only what a chain is known to have opened there is its.
func (s *Service) Owner(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, c := range s.chains {
		if i := slices.Index(c.displays, mainDisplay); i >= 0 {
			c.displays[i] = ownersMain
			s.putChain(ctx, name, c)
		}
	}
}

// Going are the chains that are not over.
func (s *Service) Going() []Chain {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Chain, 0, len(s.chains))
	for _, name := range slices.Sorted(maps.Keys(s.chains)) {
		out = append(out, s.chainOf(name))
	}
	return out
}

// Chain is one chain that is not over.
func (s *Service) Chain(name string) (Chain, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chains[name] == nil {
		return Chain{}, false
	}
	return s.chainOf(name), true
}

func (s *Service) chainOf(name string) Chain {
	c := s.chains[name]
	return Chain{Name: name, Chat: c.chat, Displays: slices.DeleteFunc(slices.Clone(c.displays), func(d int) bool { return d < 0 })}
}

// Idle is told whether anything of a chain is at work, and says whether nothing was twice in a row: between an answer of
// the owner and the run that goes on with it lies a moment with neither.
func (s *Service) Idle(name string, idle bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.chains[name]
	if c == nil {
		return false
	}
	twice := c.idle && idle
	c.idle = idle
	return twice
}

// Over ends a chain: what it opened may be closed. shown is what its displays have open now, also through a link.
func (s *Service) Over(ctx context.Context, name string, shown []Shown) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.chains[name]
	if c == nil {
		return
	}
	for _, x := range shown {
		if _, known := s.apps[x.App]; !known && slices.Contains(c.displays, x.Display) && !s.o.Skip(x.App) {
			s.note(ctx, name, x.App)
		}
	}
	now := s.o.Now().Unix()
	for _, target := range slices.Sorted(maps.Keys(s.apps)) {
		if a := s.apps[target]; a.chain == name && a.over == 0 {
			s.putApp(ctx, target, app{chain: name, over: now})
		}
	}
	s.dropChain(ctx, name)
}

// Leave ends a chain whose apps stay open, and says which they are.
func (s *Service) Leave(ctx context.Context, name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, target := range slices.Sorted(maps.Keys(s.apps)) {
		if s.apps[target].chain == name {
			s.dropApp(ctx, target)
			out = append(out, target)
		}
	}
	s.dropChain(ctx, name)
	return out
}

func (s *Service) dropChain(ctx context.Context, name string) {
	delete(s.chains, name)
	s.kept("chain", s.o.Q.DropAppChain(ctx, name))
}

// Adopt takes an app that Popcan left open before it noted such things.
func (s *Service) Adopt(ctx context.Context, target string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.apps[target]; !ok && !s.o.Skip(target) {
		s.putApp(ctx, target, app{chain: Pile, over: s.o.Now().Unix()})
	}
}

// Any says whether an app waits to be closed.
func (s *Service) Any() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.apps {
		if a.over > 0 {
			return true
		}
	}
	return false
}

// Waits says whether an app waits to be closed.
func (s *Service) Waits(target string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.apps[target].over > 0
}

// Due are the apps to close now: those of automations that are over, but none that is needed again soon.
func (s *Service) Due(ctx context.Context) []string {
	s.mu.Lock()
	over := map[string]string{}
	for target, a := range s.apps {
		if a.over > 0 {
			over[target] = a.chain
		}
	}
	s.mu.Unlock()
	if len(over) == 0 {
		return nil
	}
	soon := s.o.Soon(ctx)
	return slices.DeleteFunc(slices.Sorted(maps.Keys(over)), func(target string) bool { return soon(target, over[target]) })
}

// Closed forgets an app that is closed, or that cannot be.
func (s *Service) Closed(ctx context.Context, target string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.apps[target].over > 0 {
		s.dropApp(ctx, target)
	}
}

// TaskOf is the task of a chain, when it is one of a task.
func TaskOf(name string) (string, bool) { return strings.CutPrefix(name, taskChain) }

const (
	taskChain   = "task:"
	sourceChain = "source:"
	checkChain  = "check:"
	repairChain = "repair:"
)

func Task(id string) string    { return taskChain + id }
func Source(ref string) string { return sourceChain + ref }
func Check(id string) string   { return checkChain + id }
func Repair(chat string) string {
	return repairChain + chat
}
