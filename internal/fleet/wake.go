package fleet

import (
	"context"
	"hash/fnv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

type Wake string

const (
	WakeOff     Wake = "off"
	WakeEvery15 Wake = "every15"
	WakeEvery30 Wake = "every30"
	WakeEvery60 Wake = "every60"

	wakeQuiet   = 30 * time.Second
	wakeBootMax = 5 * time.Minute
)

var wakeEvery = map[Wake]time.Duration{WakeOff: 0, WakeEvery15: 15 * time.Minute, WakeEvery30: 30 * time.Minute, WakeEvery60: time.Hour}

type WakeStatus struct {
	Active    bool      `json:"active" doc:"A wake window is open now"`
	Next      time.Time `json:"next,omitzero" doc:"When the device starts next to receive notifications"`
	Last      time.Time `json:"last,omitzero" doc:"When the last wake window ended"`
	LastNotes int       `json:"lastNotes" doc:"Notifications that arrived in the last wake window"`
}

type window struct {
	started  time.Time
	readyAt  time.Time
	lastNote time.Time
	notes    int
	minutes  int
}

type wakeState struct {
	mu    sync.Mutex
	next  map[string]time.Time
	every map[string]time.Duration
	up    map[string]time.Time
	open  map[string]*window
	last  map[string]WakeStatus
	holds map[string]int
}

func newWakeState() *wakeState {
	return &wakeState{
		next: map[string]time.Time{}, every: map[string]time.Duration{}, up: map[string]time.Time{},
		open: map[string]*window{}, last: map[string]WakeStatus{}, holds: map[string]int{},
	}
}

func wakeOffset(id string, every time.Duration) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	return int64(h.Sum64() % uint64(every/time.Second))
}

func nextSlot(t time.Time, every time.Duration, off int64) time.Time {
	sec := int64(every / time.Second)
	k := (t.Unix() - off) / sec
	if t.Unix()-off < 0 {
		k--
	}
	return time.Unix((k+1)*sec+off, 0)
}

// schedule picks a device's next wake: the first slot of its interval, offset by a hash of its
// id, at least half an interval after it was last up, so devices that went to sleep together
// do not wake together.
func (w *wakeState) schedule(id string, every time.Duration, now time.Time) time.Time {
	off := wakeOffset(id, every)
	if u, ok := w.up[id]; ok {
		if t := nextSlot(u.Add(every/2), every, off); t.After(now) {
			return t
		}
		return now
	}
	return nextSlot(now, every, off)
}

func (m *Manager) Asleep(ctx context.Context) bool {
	r, err := m.row(ctx)
	if err != nil {
		return false
	}
	m.mu.Lock()
	d, ok := m.cache[PhoneID]
	m.mu.Unlock()
	return r.State != desiredRunning && (!ok || d.State != devices.Running)
}

func (m *Manager) Hold() func() {
	w := m.wake
	w.mu.Lock()
	w.holds[PhoneID]++
	w.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			w.mu.Lock()
			if w.holds[PhoneID]--; w.holds[PhoneID] <= 0 {
				delete(w.holds, PhoneID)
			}
			w.mu.Unlock()
		})
	}
}

func (m *Manager) inWindow(id string) bool {
	m.wake.mu.Lock()
	defer m.wake.mu.Unlock()
	_, ok := m.wake.open[id]
	return ok
}

func (m *Manager) Noted() {
	m.wake.mu.Lock()
	defer m.wake.mu.Unlock()
	if w, ok := m.wake.open[PhoneID]; ok {
		w.notes++
		w.lastNote = m.now()
	}
}

func (m *Manager) WakeStatus() WakeStatus {
	w := m.wake
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.last[PhoneID]
	_, s.Active = w.open[PhoneID]
	if !s.Active {
		s.Next = w.next[PhoneID]
	}
	return s
}

// Ready says that the phone answers its device API.
func (m *Manager) Ready() bool { return m.ready(PhoneID) }

func (m *Manager) ready(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.conns[id]
	return ok && c.isReady()
}

type wakeStep int

const (
	wakeNone wakeStep = iota
	wakeStart
	wakeStop
)

func (m *Manager) WakeForPush(ctx context.Context, leases func() int) {
	p, err := m.Prefs(ctx)
	if err != nil {
		return
	}
	now := m.now()
	m.mu.Lock()
	d, known := m.cache[PhoneID]
	m.mu.Unlock()
	n := 0
	if leases != nil {
		n = leases()
	}
	m.act.Lock()
	a := m.activity[PhoneID]
	m.act.Unlock()
	switch m.wakeStep(PhoneID, p, d, known, a, n, now) {
	case wakeStart:
		if err := m.Start(ctx); err != nil {
			m.log.Warn("wake for notifications failed", "device", PhoneID)
			m.wake.mu.Lock()
			m.wake.next[PhoneID] = m.wake.schedule(PhoneID, wakeEvery[p.WakeForPush], now)
			m.wake.mu.Unlock()
			return
		}
		m.wake.mu.Lock()
		m.wake.open[PhoneID] = &window{started: now, minutes: p.WakeMinutes}
		delete(m.wake.next, PhoneID)
		m.wake.mu.Unlock()
		m.log.Info("device woken for notifications", "device", PhoneID)
	case wakeStop:
		if err := m.Stop(ctx); err != nil {
			m.log.Warn("wake window did not stop the device", "device", PhoneID)
			return
		}
		m.act.Lock()
		delete(m.activity, PhoneID)
		m.act.Unlock()
		m.wake.mu.Lock()
		notes := m.closeWindow(PhoneID, now)
		m.wake.up[PhoneID] = now
		m.wake.mu.Unlock()
		m.log.Info("wake window closed", "device", PhoneID, "notifications", notes)
	}
}

func (m *Manager) closeWindow(id string, now time.Time) int {
	w, ok := m.wake.open[id]
	if !ok {
		return 0
	}
	delete(m.wake.open, id)
	m.wake.last[id] = WakeStatus{Last: now, LastNotes: w.notes}
	return w.notes
}

func (m *Manager) wakeStep(id string, p Prefs, d devices.Device, known bool, a activity, leases int, now time.Time) wakeStep {
	ready := m.ready(id)
	w := m.wake
	w.mu.Lock()
	defer w.mu.Unlock()
	running := known && (d.State == devices.Running || d.State == devices.Starting)
	if win, ok := w.open[id]; ok {
		if !running {
			m.closeWindow(id, now)
			w.up[id] = now
			return wakeNone
		}
		if a.viewers > 0 || leases > 0 || a.last.After(win.started) || p.Mode == ModeAlwaysOn {
			m.closeWindow(id, now)
			m.log.Info("woken device kept up for use", "device", id)
			return wakeNone
		}
		if w.holds[id] > 0 {
			return wakeNone
		}
		if win.readyAt.IsZero() {
			if ready {
				win.readyAt = now
				return wakeNone
			}
			if now.Sub(win.started) >= wakeBootMax {
				return wakeStop
			}
			return wakeNone
		}
		up := now.Sub(win.readyAt)
		span := time.Duration(win.minutes) * time.Minute
		quiet := win.lastNote.IsZero() || now.Sub(win.lastNote) >= wakeQuiet
		if (up >= span && quiet) || up >= 2*span {
			return wakeStop
		}
		return wakeNone
	}
	if running {
		w.up[id] = now
		delete(w.next, id)
		return wakeNone
	}
	every := wakeEvery[p.WakeForPush]
	if !known || d.State != devices.Stopped || p.Mode == ModeAlwaysOn || every == 0 {
		delete(w.next, id)
		return wakeNone
	}
	next, ok := w.next[id]
	if !ok || w.every[id] != every {
		w.next[id] = w.schedule(id, every, now)
		w.every[id] = every
		return wakeNone
	}
	if now.Before(next) {
		return wakeNone
	}
	if w.holds[id] > 0 || leases > 0 {
		w.next[id] = w.schedule(id, every, now)
		return wakeNone
	}
	return wakeStart
}
