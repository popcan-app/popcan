package slots

import (
	"context"
	"sort"
	"sync"
	"time"
)

type DisplayOps interface {
	CreateDisplay(ctx context.Context, device string) (int, error)
	RemoveDisplay(ctx context.Context, device string, display int) error
}

type Manager struct {
	ops DisplayOps
	now func() time.Time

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

func (h *Handle) Check() error {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.m.dev(h.device).core.Check(h.lease.ID, h.m.now())
}

func (h *Handle) Atomic(fn func() error) error {
	h.m.mu.Lock()
	h.m.dev(h.device).core.EnterAtomic(h.lease.ID, h.m.now())
	h.m.mu.Unlock()
	defer func() {
		h.m.mu.Lock()
		h.m.dev(h.device).core.LeaveAtomic(h.lease.ID)
		h.m.mu.Unlock()
	}()
	return fn()
}

func (h *Handle) Release() {
	h.m.mu.Lock()
	d := h.m.dev(h.device)
	ds, err := d.core.Release(h.lease.ID, h.m.now())
	if err == nil {
		h.m.deliver(h.device, d, ds)
	}
	h.m.mu.Unlock()
}

// Acquire blocks until the request is granted, the context ends, or creating a display
// fails. Position updates are visible through Snapshot while it waits.
func (m *Manager) Acquire(ctx context.Context, device string, r Request) (*Handle, error) {
	m.mu.Lock()
	d := m.dev(device)
	dec, err := d.core.Submit(r, m.now())
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.notify(d)
	if dec.Lease == nil {
		ch := make(chan Decision, 1)
		d.waiting[dec.Waiter.ID] = ch
		wid := dec.Waiter.ID
		m.mu.Unlock()
		select {
		case dec = <-ch:
		case <-ctx.Done():
			m.mu.Lock()
			delete(d.waiting, wid)
			if !d.core.Cancel(wid) {
				select {
				case dec = <-ch:
					if dec.Lease != nil {
						ds, _ := d.core.Release(dec.Lease.ID, m.now())
						m.deliver(device, d, ds)
					}
				default:
				}
			}
			m.notify(d)
			m.mu.Unlock()
			return nil, ctx.Err()
		}
		m.mu.Lock()
	}
	l := *dec.Lease
	if dec.CreateDisplay {
		placeholder := l.Display
		m.mu.Unlock()
		real, err := m.ops.CreateDisplay(ctx, device)
		m.mu.Lock()
		if err != nil {
			d.core.Forget(placeholder)
			ds, _ := d.core.Release(l.ID, m.now())
			m.deliver(device, d, ds)
			m.mu.Unlock()
			return nil, err
		}
		_ = d.core.BindDisplay(placeholder, real)
		l.Display = real
	}
	m.mu.Unlock()
	return &Handle{m: m, device: device, lease: l}, nil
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
