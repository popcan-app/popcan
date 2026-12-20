package repair

import (
	"slices"
	"sync"
	"time"
)

const (
	// OfflineHosts different hosts failing for a passing reason within OfflineWindow, none answering, mark the server offline.
	OfflineHosts  = 3
	OfflineWindow = 10 * time.Minute
)

// Offline tells whether the server itself has lost the network, from what the hosts its runs ask answer.
type Offline struct {
	mu     sync.Mutex
	now    func() time.Time
	failed map[string]time.Time
	down   bool
	since  time.Time
	back   []func()
}

func NewOffline(now func() time.Time) *Offline {
	if now == nil {
		now = time.Now
	}
	return &Offline{now: now, failed: map[string]time.Time{}}
}

// Reach is one answer of a host, or (ok false) a request to it that failed for a passing reason.
func (o *Offline) Reach(host string, ok bool) {
	if o == nil || host == "" {
		return
	}
	now := o.now()
	o.mu.Lock()
	if ok {
		clear(o.failed)
		if !o.down {
			o.mu.Unlock()
			return
		}
		o.down, o.since = false, time.Time{}
		fs := slices.Clone(o.back)
		o.mu.Unlock()
		for _, f := range fs {
			f()
		}
		return
	}
	o.failed[host] = now
	for h, at := range o.failed {
		if now.Sub(at) > OfflineWindow {
			delete(o.failed, h)
		}
	}
	if !o.down && len(o.failed) >= OfflineHosts {
		o.down, o.since = true, now
	}
	o.mu.Unlock()
}

func (o *Offline) Offline() bool {
	if o == nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.down
}

// Since is when the server went offline; zero while it is online.
func (o *Offline) Since() time.Time {
	if o == nil {
		return time.Time{}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.since
}

// OnBack runs when the first host answers after the server was offline.
func (o *Offline) OnBack(f func()) {
	o.mu.Lock()
	o.back = append(o.back, f)
	o.mu.Unlock()
}
