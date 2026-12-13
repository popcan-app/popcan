package slots

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

type DisplayOps interface {
	CreateDisplay(ctx context.Context, device string) (int, error)
	RemoveDisplay(ctx context.Context, device string, display int) error
}

type ProfileOps interface {
	EnsureClone(ctx context.Context, device, slotName, pkg string) (int, error)
	FreezeApp(ctx context.Context, device, pkg string, user int, frozen bool) error
}

type Manager struct {
	ops      DisplayOps
	profiles ProfileOps
	now      func() time.Time

	mu      sync.Mutex
	devices map[string]*device
}

type device struct {
	core    *Core
	waiting map[string]chan Decision
	changed chan struct{}
}

func NewManager(ops DisplayOps, now func() time.Time) *Manager {
	return &Manager{ops: ops, now: now, devices: map[string]*device{}}
}

func (m *Manager) SetProfileOps(p ProfileOps) {
	m.mu.Lock()
	m.profiles = p
	m.mu.Unlock()
}

func (m *Manager) dev(id string) *device {
	d, ok := m.devices[id]
	if !ok {
		d = &device{core: NewCore(0), waiting: map[string]chan Decision{}, changed: make(chan struct{})}
		m.devices[id] = d
	}
	return d
}

func (m *Manager) SetBudget(device string, p Profile) {
	m.mu.Lock()
	d := m.dev(device)
	d.core.MaxDisplays = p.MaxDisplays()
	d.core.MaxClones = p.MaxClones
	m.deliver(device, d, d.core.Pump(m.now()))
	m.mu.Unlock()
}

func (m *Manager) notify(d *device) {
	close(d.changed)
	d.changed = make(chan struct{})
}

func (m *Manager) deliver(id string, d *device, ds []Decision) {
	for _, dec := range ds {
		if dec.Waiter == nil {
			continue
		}
		if ch, ok := d.waiting[dec.Waiter.ID]; ok {
			ch <- dec
			delete(d.waiting, dec.Waiter.ID)
		} else if dec.Lease != nil {
			_, _ = d.core.Release(dec.Lease.ID, m.now())
		}
	}
	m.notify(d)
}

type Handle struct {
	m      *Manager
	device string
	lease  Lease
}

func (h *Handle) Display() int   { return h.lease.Display }
func (h *Handle) ID() string     { return h.lease.ID }
func (h *Handle) Device() string { return h.device }
func (h *Handle) Holder() Holder { return h.lease.Holder }

// Lease is the current state of the lease; false once it is released.
func (h *Handle) Lease() (Lease, bool) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.m.dev(h.device).core.Lease(h.lease.ID)
}

func (h *Handle) Check() error {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.m.dev(h.device).core.Check(h.lease.ID, h.m.now())
}

// Active waits while the owner has the lease paused and returns Check's answer otherwise.
func (h *Handle) Active(ctx context.Context) error {
	for {
		h.m.mu.Lock()
		d := h.m.dev(h.device)
		err := d.core.Check(h.lease.ID, h.m.now())
		changed := d.changed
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

// EnterAtomic starts a section a preemption waits for, at most the lease's AtomicMax.
func (h *Handle) EnterAtomic() {
	h.m.mu.Lock()
	h.m.dev(h.device).core.EnterAtomic(h.lease.ID, h.m.now())
	h.m.mu.Unlock()
}

func (h *Handle) LeaveAtomic() {
	h.m.mu.Lock()
	h.m.dev(h.device).core.LeaveAtomic(h.lease.ID)
	h.m.mu.Unlock()
}

func (h *Handle) Release() {
	h.m.mu.Lock()
	d := h.m.dev(h.device)
	snap, _ := d.core.Lease(h.lease.ID)
	profiles := h.m.profiles
	ds, err := d.core.Release(h.lease.ID, h.m.now())
	if err == nil {
		h.m.deliver(h.device, d, ds)
	}
	h.m.mu.Unlock()
	if err == nil && profiles != nil && snap.Display > 0 && len(snap.Apps) > 0 {
		fctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		for _, pkg := range snap.Apps {
			user := snap.Users[pkg]
			_ = profiles.FreezeApp(fctx, h.device, pkg, user, true)
		}
	}
}

// Ticket is a submitted request: granted at once or waiting in the queue.
type Ticket struct {
	m      *Manager
	device string
	dec    Decision
	waiter string
	ch     chan Decision
}

func (t *Ticket) Granted() bool { return t.dec.Lease != nil && t.ch == nil }

// Waiter is the queue id while the ticket waits.
func (t *Ticket) Waiter() string { return t.waiter }

// Enqueue submits a request without blocking.
func (m *Manager) Enqueue(device string, r Request) (*Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.dev(device)
	dec, err := d.core.Submit(r, m.now())
	if err != nil {
		return nil, err
	}
	return m.ticket(device, d, dec), nil
}

func (m *Manager) ticket(device string, d *device, dec Decision) *Ticket {
	t := &Ticket{m: m, device: device, dec: dec}
	if dec.Lease == nil {
		t.ch = make(chan Decision, 1)
		t.waiter = dec.Waiter.ID
		d.waiting[t.waiter] = t.ch
	}
	m.notify(d)
	return t
}

// Wait blocks until the ticket is granted or ctx ends; on ctx's end the waiter leaves the queue.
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
	d := m.dev(t.device)
	l := *dec.Lease
	if dec.CreateDisplay {
		placeholder := l.Display
		m.mu.Unlock()
		real, err := m.ops.CreateDisplay(ctx, t.device)
		m.mu.Lock()
		if err != nil {
			d.core.Forget(placeholder)
			ds, _ := d.core.Release(l.ID, m.now())
			m.deliver(t.device, d, ds)
			m.mu.Unlock()
			return nil, err
		}
		_ = d.core.BindDisplay(placeholder, real)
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
			user, err := profiles.EnsureClone(ctx, t.device, fmt.Sprintf("slot-%d", slot), pkg)
			if err != nil {
				m.mu.Lock()
				d := m.dev(t.device)
				ds, _ := d.core.Release(l.ID, m.now())
				m.deliver(t.device, d, ds)
				m.mu.Unlock()
				return nil, err
			}
			m.mu.Lock()
			m.dev(t.device).core.SetAppUser(l.ID, pkg, user)
			m.mu.Unlock()
			if l.Users == nil {
				l.Users = map[string]int{}
			}
			l.Users[pkg] = user
		}
	}
	return &Handle{m: m, device: t.device, lease: l}, nil
}

// Cancel leaves the queue; a grant that raced with it is given back.
func (t *Ticket) Cancel() {
	if t.ch == nil {
		return
	}
	m := t.m
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.dev(t.device)
	delete(d.waiting, t.waiter)
	if !d.core.Cancel(t.waiter) {
		select {
		case dec := <-t.ch:
			if dec.Lease != nil {
				ds, _ := d.core.Release(dec.Lease.ID, m.now())
				m.deliver(t.device, d, ds)
			}
		default:
		}
	}
	m.notify(d)
}

// Acquire blocks until the request is granted, the context ends, or creating a display
// fails. Position updates are visible through Snapshot while it waits.
func (m *Manager) Acquire(ctx context.Context, device string, r Request) (*Handle, error) {
	t, err := m.Enqueue(device, r)
	if err != nil {
		return nil, err
	}
	return t.Wait(ctx)
}

// Blockers are the holders a waiting ticket waits for.
func (m *Manager) Blockers(device, waiter string) []Holder {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dev(device).core.Blockers(waiter)
}

// Waiting is the queue entry of a waiting ticket.
func (m *Manager) Waiting(device, waiter string) (Waiter, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, w := range m.dev(device).core.queue {
		if w.ID == waiter {
			return *w, true
		}
	}
	return Waiter{}, false
}

// AppHolder is the holder of pkg on device, if any.
func (m *Manager) AppHolder(device, pkg string) (Holder, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.dev(device).core.AppHolder(pkg)
	return l.Holder, ok
}

func (m *Manager) Snapshot(device string) Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dev(device).core.Snapshot(m.now())
}

func (m *Manager) Devices() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.devices))
	for id := range m.devices {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (m *Manager) OwnerActivity(device string) {
	m.mu.Lock()
	m.dev(device).core.OwnerActivity(m.now())
	m.mu.Unlock()
}

func (m *Manager) PinOwner(device string, on bool) {
	m.mu.Lock()
	d := m.dev(device)
	d.core.PinOwner(on)
	m.deliver(device, d, d.core.Pump(m.now()))
	m.mu.Unlock()
}

func (m *Manager) leaseOn(d *device, display int) *Lease {
	return d.core.holderOf(display)
}

type Action string

const (
	ActionPause    Action = "pause"
	ActionResume   Action = "resume"
	ActionStop     Action = "stop"
	ActionTakeover Action = "takeover"
	ActionRelease  Action = "release"
)

func (m *Manager) OwnerAction(device string, display int, a Action) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.dev(device)
	pin := a == ActionTakeover || a == ActionRelease
	if pin && display == 0 {
		d.core.PinOwner(a == ActionTakeover)
	}
	l := m.leaseOn(d, display)
	if l == nil {
		if pin {
			d.core.PinOwner(a == ActionTakeover)
			m.deliver(device, d, d.core.Pump(m.now()))
			return nil
		}
		return ErrUnknown
	}
	var err error
	switch a {
	case ActionPause, ActionTakeover:
		err = d.core.Pause(l.ID, true)
		if a == ActionTakeover {
			d.core.OwnerActivity(m.now())
		}
	case ActionResume, ActionRelease:
		err = d.core.Pause(l.ID, false)
	case ActionStop:
		err = d.core.Revoke(l.ID)
	default:
		err = ErrInvalid
	}
	m.notify(d)
	return err
}

func (m *Manager) DisplaysPresent(device string, present []int) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.dev(device)
	for _, id := range present {
		d.core.AddDisplay(id)
	}
	lost := d.core.DisplaysLost(present)
	m.notify(d)
	return lost
}

// Sweep removes idle virtual displays from every device; run it every half minute.
func (m *Manager) Sweep(ctx context.Context) {
	m.mu.Lock()
	type job struct {
		device  string
		display int
	}
	var jobs []job
	for _, id := range sortedKeys(m.devices) {
		d := m.devices[id]
		for _, disp := range d.core.Idle(m.now()) {
			d.core.Forget(disp)
			jobs = append(jobs, job{id, disp})
		}
		m.deliver(id, d, d.core.Pump(m.now()))
	}
	m.mu.Unlock()
	for _, j := range jobs {
		_ = m.ops.RemoveDisplay(ctx, j.device, j.display)
	}
}

func sortedKeys[V any](mp map[string]V) []string {
	out := make([]string, 0, len(mp))
	for k := range mp {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// AddDisplay makes an existing device display known before the next sync lists it.
func (m *Manager) AddDisplay(device string, id int) {
	m.mu.Lock()
	m.dev(device).core.AddDisplay(id)
	m.mu.Unlock()
}
