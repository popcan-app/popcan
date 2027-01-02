package slots

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

type DisplayOps interface {
	CreateDisplay(ctx context.Context, s Shape) (int, error)
	RemoveDisplay(ctx context.Context, display int) error
}

type ProfileOps interface {
	EnsureClone(ctx context.Context, slotName, pkg string) (int, error)
	// FreezeApp answers ErrShown instead of freezing the app the main screen shows.
	FreezeApp(ctx context.Context, pkg string, user int, frozen bool) error
	// Shown is the app in front on a display.
	Shown(ctx context.Context, display int) (pkg string, user int, ok bool)
	// CloseApp closes an app the way a swipe in the recent apps does and answers what kept it open, if something did. An
	// app in front on a display of watched stays. ErrCannot says that this phone does not know how.
	CloseApp(ctx context.Context, pkg string, user int, watched []int) (kept string, err error)
	// Open are the apps with a task and the displays they are on.
	Open(ctx context.Context) (map[string][]int, error)
	// Watched are the displays somebody looks at now.
	Watched() []int
}

// Opened knows what automations left open (internal/opened). Apps are package or package@user.
type Opened interface {
	Due(ctx context.Context) []string
	// Waits says whether an app still waits to be closed: somebody may have opened it since Due.
	Waits(app string) bool
	Closed(ctx context.Context, app string)
	// Touched is told of the app in front on a display somebody worked on by hand.
	Touched(ctx context.Context, app string, display int)
	Owner(ctx context.Context)
	Any() bool
	// Follows says whether it matters what somebody opens by hand.
	Follows() bool
}

type Manager struct {
	ops      DisplayOps
	profiles ProfileOps
	now      func() time.Time

	// ice lets one freeze or thaw run at a time, each after a look at the leases there are by then. It is taken before mu.
	ice sync.Mutex

	mu       sync.Mutex
	takeover func()
	core     *Core
	waiting  map[string]chan Decision
	changed  chan struct{}
	placed   map[copyOf]place
	opened   Opened
	// kept are the apps the phone would not close when it was asked last, stays those an automation leaves open. Neither
	// is frozen, and a display with one of them stays.
	kept, stays map[copyOf]bool
	// serves are the apps that only a foreground service keeps.
	serves map[copyOf]serving
	// closing is the app the phone is asked to close now, and closed ends with that.
	closing copyOf
	closed  chan struct{}
	// taken are the displays the owner took over, and when they were last touched or looked at.
	taken map[int]time.Time
	// touched are the displays whose app in front is looked at, and whether somebody worked there by hand since the last look.
	touched map[int]bool
}

func NewManager(ops DisplayOps, now func() time.Time) *Manager {
	return &Manager{
		ops:     ops,
		now:     now,
		core:    NewCore(0),
		waiting: map[string]chan Decision{},
		changed: make(chan struct{}),
		placed:  map[copyOf]place{},
		touched: map[int]bool{},
		kept:    map[copyOf]bool{},
		stays:   map[copyOf]bool{},
		serves:  map[copyOf]serving{},
		taken:   map[int]time.Time{},
	}
}

func (m *Manager) SetProfileOps(p ProfileOps) {
	m.mu.Lock()
	m.profiles = p
	m.mu.Unlock()
}

// SetOpened is called once, before the first lease.
func (m *Manager) SetOpened(o Opened) {
	m.mu.Lock()
	m.opened = o
	m.mu.Unlock()
}

func (m *Manager) SetBudget(p Profile) {
	m.mu.Lock()
	m.core.MaxDisplays = p.MaxDisplays()
	m.core.MaxClones = p.MaxClones
	m.deliver(m.core.Pump(m.now()))
	m.mu.Unlock()
}

func (m *Manager) notify() {
	close(m.changed)
	m.changed = make(chan struct{})
}

func (m *Manager) deliver(ds []Decision) {
	for _, dec := range ds {
		if dec.Waiter == nil {
			continue
		}
		if ch, ok := m.waiting[dec.Waiter.ID]; ok {
			ch <- dec
			delete(m.waiting, dec.Waiter.ID)
		} else if dec.Lease != nil {
			_, _ = m.core.Release(dec.Lease.ID, m.now())
		}
	}
	m.notify()
}

type Handle struct {
	m     *Manager
	lease Lease
}

func (h *Handle) Display() int   { return h.lease.Display }
func (h *Handle) ID() string     { return h.lease.ID }
func (h *Handle) Holder() Holder { return h.lease.Holder }

func (h *Handle) Lease() (Lease, bool) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.m.core.Lease(h.lease.ID)
}

func (h *Handle) Check() error {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.m.core.Check(h.lease.ID, h.m.now())
}

func (h *Handle) Active(ctx context.Context) error {
	for {
		h.m.mu.Lock()
		err := h.m.core.Check(h.lease.ID, h.m.now())
		changed := h.m.changed
		h.m.mu.Unlock()
		if !errors.Is(err, ErrPaused) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

func (h *Handle) Atomic(fn func() error) error {
	h.EnterAtomic()
	defer h.LeaveAtomic()
	return fn()
}

func (h *Handle) EnterAtomic() {
	h.m.mu.Lock()
	h.m.core.EnterAtomic(h.lease.ID, h.m.now())
	h.m.mu.Unlock()
}

func (h *Handle) LeaveAtomic() {
	h.m.mu.Lock()
	h.m.core.LeaveAtomic(h.lease.ID)
	h.m.mu.Unlock()
}

func (h *Handle) Release() {
	h.m.mu.Lock()
	snap, _ := h.m.core.Lease(h.lease.ID)
	ds, err := h.m.core.Release(h.lease.ID, h.m.now())
	if err == nil {
		h.m.deliver(ds)
	}
	h.m.mu.Unlock()
	if err == nil {
		h.m.rest(snap)
	}
}

type Ticket struct {
	m      *Manager
	dec    Decision
	waiter string
	ch     chan Decision
}

func (t *Ticket) Granted() bool { return t.dec.Lease != nil && t.ch == nil }

func (t *Ticket) Waiter() string { return t.waiter }

func (m *Manager) Enqueue(r Request) (*Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	dec, err := m.core.Submit(r, m.now())
	if err != nil {
		return nil, err
	}
	return m.ticket(dec), nil
}

func (m *Manager) ticket(dec Decision) *Ticket {
	t := &Ticket{m: m, dec: dec}
	if dec.Lease == nil {
		t.ch = make(chan Decision, 1)
		t.waiter = dec.Waiter.ID
		m.waiting[t.waiter] = t.ch
	}
	m.notify()
	return t
}

func (t *Ticket) Wait(ctx context.Context) (*Handle, error) {
	m := t.m
	dec := t.dec
	if t.ch != nil {
		select {
		case dec = <-t.ch:
		case <-ctx.Done():
			t.Cancel()
			return nil, ctx.Err()
		}
	}
	m.mu.Lock()
	l := *dec.Lease
	if dec.CreateDisplay {
		placeholder := l.Display
		m.mu.Unlock()
		real, err := m.ops.CreateDisplay(ctx, dec.Shape)
		m.mu.Lock()
		if err != nil {
			m.core.Forget(placeholder)
			ds, _ := m.core.Release(l.ID, m.now())
			m.deliver(ds)
			m.mu.Unlock()
			return nil, err
		}
		_ = m.core.BindDisplay(placeholder, real)
		l.Display = real
	}
	profiles := m.profiles
	m.mu.Unlock()
	if profiles != nil && len(l.CloneSlots) > 0 {
		for _, pkg := range l.Apps {
			slot := l.CloneSlots[pkg]
			if slot <= 0 || l.Users[pkg] > 0 {
				continue
			}
			user, err := profiles.EnsureClone(ctx, fmt.Sprintf("slot-%d", slot), pkg)
			if err != nil {
				m.mu.Lock()
				ds, _ := m.core.Release(l.ID, m.now())
				m.deliver(ds)
				m.mu.Unlock()
				return nil, err
			}
			m.mu.Lock()
			m.core.SetAppUser(l.ID, pkg, user)
			m.mu.Unlock()
			if l.Users == nil {
				l.Users = map[string]int{}
			}
			l.Users[pkg] = user
		}
	}
	m.wake(ctx)
	m.mu.Lock()
	if live := m.core.leases[l.ID]; live != nil {
		live.ready = true
	}
	m.mu.Unlock()
	return &Handle{m: m, lease: l}, nil
}

func (t *Ticket) Cancel() {
	if t.ch == nil {
		return
	}
	m := t.m
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.waiting, t.waiter)
	if !m.core.Cancel(t.waiter) {
		select {
		case dec := <-t.ch:
			if dec.Lease != nil {
				ds, _ := m.core.Release(dec.Lease.ID, m.now())
				m.deliver(ds)
			}
		default:
		}
	}
	m.notify()
}

func (m *Manager) Acquire(ctx context.Context, r Request) (*Handle, error) {
	t, err := m.Enqueue(r)
	if err != nil {
		return nil, err
	}
	return t.Wait(ctx)
}

func (m *Manager) Blockers(waiter string) []Holder {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.core.Blockers(waiter)
}

func (m *Manager) Waiting(waiter string) (Waiter, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, w := range m.core.queue {
		if w.ID == waiter {
			return *w, true
		}
	}
	return Waiter{}, false
}

func (m *Manager) Why(waiter string) (Wait, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.core.Why(waiter, m.now())
}

// Give is the owner's word that this holder may have the main screen now, whatever the owner touched before.
func (m *Manager) Give(holder string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ds, err := m.core.Give(holder, m.now())
	if err == nil {
		m.deliver(ds)
	}
	return err
}

// Shows says whether the main screen shows one of these apps.
func (m *Manager) Shows(ctx context.Context, apps []string) (string, bool) {
	m.mu.Lock()
	profiles := m.profiles
	m.mu.Unlock()
	if profiles == nil || len(apps) == 0 {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, freezeLimit)
	defer cancel()
	pkg, user, ok := profiles.Shown(ctx, MainDisplay)
	if !ok {
		return "", false
	}
	for _, a := range apps {
		p, u, ok := deviceapi.ParseAppTarget(a)
		if !ok {
			p, u = a, 0
		}
		if p == pkg && u == user {
			return a, true
		}
	}
	return "", false
}

// Rests says whether an app is frozen.
func (m *Manager) Rests(target string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.placed[copyFrom(target)].frozen
}

func (m *Manager) AppHolder(pkg string) (Holder, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.core.AppHolder(pkg)
	return l.Holder, ok
}

func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.core.Snapshot(m.now())
}

func (m *Manager) OwnerActivity() {
	m.mu.Lock()
	m.core.OwnerActivity(m.now())
	m.ownerLocked()
	m.mu.Unlock()
}

// ownerLocked tells that the owner uses the main screen.
func (m *Manager) ownerLocked() {
	if m.opened != nil {
		m.opened.Owner(context.Background())
	}
}

func (m *Manager) PinOwner(on bool) {
	m.mu.Lock()
	m.core.PinOwner(on)
	if on {
		m.ownerLocked()
	}
	m.deliver(m.core.Pump(m.now()))
	m.mu.Unlock()
}

func (m *Manager) leaseOn(display int) *Lease {
	return m.core.holderOf(display)
}

type Action string

const (
	ActionPause    Action = "pause"
	ActionResume   Action = "resume"
	ActionStop     Action = "stop"
	ActionTakeover Action = "takeover"
	ActionRelease  Action = "release"
)

// OnTakeover is told when the owner took a display from an agent or a skill that held it. It must not wait.
func (m *Manager) OnTakeover(f func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.takeover = f
}

func (m *Manager) OwnerAction(display int, a Action) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pin := a == ActionTakeover || a == ActionRelease
	switch a {
	case ActionTakeover:
		m.ownerLocked()
		if display != MainDisplay {
			m.taken[display] = m.now()
		}
	case ActionRelease, ActionResume:
		delete(m.taken, display)
	}
	if pin && display == 0 {
		m.core.PinOwner(a == ActionTakeover)
	}
	l := m.leaseOn(display)
	if l == nil {
		if pin {
			m.core.PinOwner(a == ActionTakeover)
			m.deliver(m.core.Pump(m.now()))
			return nil
		}
		return ErrUnknown
	}
	var err error
	switch a {
	case ActionPause, ActionTakeover:
		err = m.core.Pause(l.ID, true)
		if a == ActionTakeover {
			m.core.OwnerActivity(m.now())
		}
	case ActionResume, ActionRelease:
		err = m.core.Pause(l.ID, false)
	case ActionStop:
		err = m.core.Revoke(l.ID)
	default:
		err = ErrInvalid
	}
	if a == ActionTakeover && err == nil && m.takeover != nil {
		m.takeover()
	}
	m.notify()
	return err
}

func (m *Manager) DisplaysPresent(present []int) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range present {
		m.core.AddDisplay(id)
	}
	lost := m.core.DisplaysLost(present)
	maps.DeleteFunc(m.taken, func(d int, _ time.Time) bool { return !slices.Contains(present, d) })
	for a, p := range m.placed {
		if !slices.Contains(present, p.display) {
			m.placed[a] = place{frozen: p.frozen}
		}
	}
	m.notify()
	return lost
}

// Sweep removes displays nobody held for a while, but none with an app that is left open.
func (m *Manager) Sweep(ctx context.Context) {
	needed, known := m.inUse(ctx)
	m.mu.Lock()
	m.lookingLocked()
	var displays []int
	for _, disp := range m.core.Idle(m.now()) {
		if needed[disp] || !known {
			continue
		}
		m.core.Forget(disp)
		delete(m.taken, disp)
		displays = append(displays, disp)
	}
	m.deliver(m.core.Pump(m.now()))
	m.mu.Unlock()
	for _, disp := range displays {
		_ = m.ops.RemoveDisplay(ctx, disp)
	}
}

func (m *Manager) AddDisplay(id int) {
	m.mu.Lock()
	m.core.AddDisplay(id)
	m.mu.Unlock()
}
