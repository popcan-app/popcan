package agreements

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
)

type State string

const (
	StateOff      State = "off"
	StateOn       State = "on"
	StateWaiting  State = "waiting"
	StateApplying State = "applying"
	StateOldImage State = "old-image"
	StateFailed   State = "failed"

	DefaultEvery = 15 * time.Second
	callWait     = 75 * time.Second
	readWait     = 20 * time.Second
	lookWait     = 3 * time.Second
	retryFirst   = 10 * time.Second
	retryMax     = 10 * time.Minute
)

var errOther = errors.New("agreements: the phone kept another state")

type Phone interface {
	Get(ctx context.Context) (fleet.Device, error)
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
}

type KeeperOptions struct {
	Phone   Phone
	Now     func() time.Time
	Log     *slog.Logger
	Changed func()
}

type kept struct {
	known  bool
	on     bool
	fails  int
	next   time.Time
	code   string
	forced bool
}

// Keeper holds the phone to the owner's word. It alone calls services.configure.
type Keeper struct {
	s *Service
	o KeeperOptions

	signal chan struct{}
	scan   sync.Mutex

	mu       sync.Mutex
	kept     map[ServiceID]*kept
	up       bool
	old      bool
	leftover bool
	versions map[string]string
	users    []int
	shown    []Seen
}

func NewKeeper(s *Service, o KeeperOptions) *Keeper {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	k := &Keeper{s: s, o: o, signal: make(chan struct{}, 1), kept: map[ServiceID]*kept{}}
	for _, a := range s.o.Agreements {
		k.kept[a.Service] = &kept{forced: true}
	}
	s.OnChange(func() {
		k.again(false)
		k.Kick()
	})
	return k
}

// again forgets the failures, and what the phone said when it may have become another phone.
func (k *Keeper) again(fresh bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, x := range k.kept {
		x.fails, x.next, x.code = 0, time.Time{}, ""
		if fresh {
			x.known, x.forced = false, true
		}
	}
}

func (k *Keeper) Kick() {
	select {
	case k.signal <- struct{}{}:
	default:
	}
}

// Event hears what the phone and its connection report. A change of the services alone never ends a pause after a failure,
// since a failed call reports one too.
func (k *Keeper) Event(ev deviceapi.Event) {
	switch ev.Name {
	case fleet.EventReconnected, deviceapi.EventDeviceReady:
		k.again(true)
		k.Kick()
	case deviceapi.EventServicesChanged:
		k.Kick()
	}
}

func (k *Keeper) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = DefaultEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		k.Scan(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-k.signal:
		}
	}
}

// phone never waits long: the panel opens only after it has the answer.
func (k *Keeper) phone(ctx context.Context) (fleet.Device, error) {
	ctx, cancel := context.WithTimeout(ctx, lookWait)
	defer cancel()
	return k.o.Phone.Get(ctx)
}

func reachable(d fleet.Device) bool { return d.Connected && d.Ready }

// Scan compares the phone with the owner's word once and repairs what differs.
func (k *Keeper) Scan(ctx context.Context) {
	k.scan.Lock()
	defer k.scan.Unlock()
	defer k.tell(ctx)
	d, err := k.phone(ctx)
	if err != nil || !reachable(d) {
		k.mu.Lock()
		k.up = false
		k.mu.Unlock()
		return
	}
	k.mu.Lock()
	fresh := !k.up
	k.up, k.old = true, !slices.Contains(d.Features, deviceapi.FeatureServices)
	old := k.old
	k.mu.Unlock()
	if fresh {
		k.again(true)
	}
	if old {
		if fresh {
			k.look(ctx)
		}
		return
	}
	k.mu.Lock()
	k.leftover = false
	k.mu.Unlock()
	if err := k.read(ctx); err != nil {
		k.o.Log.Debug("state of the phone's services", "err", err)
		for _, a := range k.s.o.Agreements {
			k.failed(a.Service, err)
		}
		k.unknown()
		return
	}
	for _, on := range []bool{false, true} {
		for _, a := range k.s.o.Agreements {
			k.apply(ctx, a.Service, on)
		}
	}
}

// look finds the Google services an owner installed themselves on an image without them.
func (k *Keeper) look(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, readWait)
	defer cancel()
	found := false
	_ = k.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		ps, err := c.Packages(ctx, false)
		found = slices.ContainsFunc(ps, func(p deviceapi.Package) bool {
			return p.Package == deviceapi.PackageGoogleServices && p.Enabled
		})
		return err
	})
	k.mu.Lock()
	k.leftover = found
	k.mu.Unlock()
}

func (k *Keeper) read(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, readWait)
	defer cancel()
	var st deviceapi.ServicesState
	var users []int
	err := k.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		if st, err = c.ServicesState(ctx); err != nil || !c.Hello().Has(deviceapi.FeatureProfiles) {
			return err
		}
		ps, err := c.Profiles(ctx)
		for _, p := range ps {
			users = append(users, p.User)
		}
		return err
	})
	if err != nil {
		return err
	}
	k.saw(st)
	k.mu.Lock()
	defer k.mu.Unlock()
	if slices.ContainsFunc(users, func(u int) bool { return !slices.Contains(k.users, u) }) {
		for _, x := range k.kept {
			x.forced = true
		}
	}
	k.users = users
	return nil
}

// unknown drops what the phone said before once it failed to say it again. One miss proves nothing.
func (k *Keeper) unknown() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, x := range k.kept {
		if x.fails > 1 {
			x.known = false
		}
	}
}

func (k *Keeper) saw(st deviceapi.ServicesState) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.versions = st.Versions
	for id, x := range k.kept {
		x.known, x.on = true, isOn(st, id)
	}
}

func isOn(st deviceapi.ServicesState, id ServiceID) bool {
	if id == MicroG {
		return st.MicroG
	}
	return st.Store
}

// wants reads the owner's word right before it is used. When it cannot be read, the service is off.
func (k *Keeper) wants(ctx context.Context, id ServiceID) bool { return k.s.Allowed(ctx, id) == nil }

func (k *Keeper) apply(ctx context.Context, id ServiceID, on bool) {
	if ctx.Err() != nil || k.wants(ctx, id) != on {
		return
	}
	k.mu.Lock()
	x := k.kept[id]
	need := x.forced || !x.known || x.on != on
	due := !k.o.Now().Before(x.next)
	if !need {
		x.fails, x.next, x.code = 0, time.Time{}, ""
	}
	k.mu.Unlock()
	if !need || !due {
		return
	}
	p := deviceapi.ServicesConfigure{Store: &on}
	if id == MicroG {
		p = deviceapi.ServicesConfigure{MicroG: &on}
	}
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	var st deviceapi.ServicesState
	err := k.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		st, err = c.ConfigureServices(ctx, p)
		return err
	})
	if err == nil {
		k.saw(st)
		if isOn(st, id) != on {
			err = errOther
		}
	}
	if err != nil {
		k.failed(id, err)
		return
	}
	k.mu.Lock()
	changed := !x.forced || x.fails > 0
	x.fails, x.next, x.code, x.forced = 0, time.Time{}, "", false
	k.mu.Unlock()
	if changed {
		k.o.Log.Info("service of the phone switched", "service", string(id), "on", on)
	}
}

func (k *Keeper) failed(id ServiceID, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	x := k.kept[id]
	if k.o.Now().Before(x.next) {
		return
	}
	wait := retryMax
	if x.fails < 6 {
		wait = min(retryFirst<<x.fails, retryMax)
	}
	x.fails++
	x.next = k.o.Now().Add(wait)
	x.code = "failed"
	if errors.Is(err, context.DeadlineExceeded) || deviceapi.Code(err) == "timeout" {
		x.code = "timeout"
	}
	if x.fails == 1 {
		k.o.Log.Warn("service of the phone not switched", "service", string(id), "err", err)
	}
}

// Seen is what the owner is shown about one service.
type Seen struct {
	Service ServiceID
	State   State
	Code    string
	Version string
}

// Report says what is known about the phone now. leftover are Google services an older image has from before.
func (k *Keeper) Report(ctx context.Context) (seen []Seen, leftover bool, err error) {
	list, err := k.s.Standings(ctx)
	if err != nil {
		return nil, false, err
	}
	d, derr := k.phone(ctx)
	k.mu.Lock()
	defer k.mu.Unlock()
	up := derr == nil && reachable(d) && k.up
	for _, st := range list {
		x := k.kept[st.Service]
		s := Seen{Service: st.Service}
		if len(st.Packages) > 0 {
			s.Version = k.versions[st.Packages[0]]
		}
		on := st.Allowed()
		switch {
		case !up && !on && x.known && !x.on:
			s.State = StateOff
		case !up:
			s.State = StateWaiting
		case k.old:
			s.State = StateOldImage
		case x.known && x.on == on && on:
			s.State = StateOn
		case x.known && x.on == on:
			s.State = StateOff
		case x.fails > 0:
			s.State, s.Code = StateFailed, x.code
		default:
			s.State = StateApplying
		}
		seen = append(seen, s)
	}
	return seen, up && k.old && k.leftover, nil
}

// State is how one service stands on the phone now.
func (k *Keeper) State(ctx context.Context, id ServiceID) (State, error) {
	seen, _, err := k.Report(ctx)
	if err != nil {
		return "", err
	}
	if i := slices.IndexFunc(seen, func(s Seen) bool { return s.Service == id }); i >= 0 {
		return seen[i].State, nil
	}
	return StateOff, nil
}

// Running says whether the phone itself reported the service on, with the owner's word for it.
func (k *Keeper) Running(ctx context.Context, id ServiceID) error {
	if err := k.s.Allowed(ctx, id); err != nil {
		return err
	}
	st, err := k.State(ctx, id)
	if err == nil && st != StateOn {
		return ErrPhone
	}
	return err
}

// OldImage is a phone whose image has none of the services, so nothing there is under an agreement.
func (k *Keeper) OldImage() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.up && k.old
}

func (k *Keeper) tell(ctx context.Context) {
	if k.o.Changed == nil {
		return
	}
	now, _, err := k.Report(ctx)
	if err != nil {
		return
	}
	k.mu.Lock()
	same := slices.Equal(now, k.shown)
	k.shown = now
	k.mu.Unlock()
	if !same {
		k.o.Changed()
	}
}

func (k *Keeper) Owns(pkg string) (ServiceID, bool) { return k.s.Owns(pkg) }

func (k *Keeper) Allowed(ctx context.Context, id ServiceID) error { return k.s.Allowed(ctx, id) }
