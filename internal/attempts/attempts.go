// Package attempts counts what somebody tried and got wrong, and says how long they wait for the next try.
package attempts

import (
	"net/netip"
	"slices"
	"sync"
	"time"
)

// Limits are for one window of time. A limit of 0 is none.
type Limits struct {
	Window time.Duration
	// Own is for one visitor, Near for the IPv6 /56 around them, which one ordinary connection may hold, All for everybody.
	Own, Near, All int
	// Keep is how many are remembered at most. The oldest goes first.
	Keep int
}

type Attempt struct {
	visitor, near, what string
	at                  time.Time
}

type List struct {
	limits Limits
	mu     sync.Mutex
	list   []*Attempt
}

func New(l Limits) *List { return &List{limits: l} }

// near is the /56 around a visitor named by a longer IPv6 prefix, and empty for anybody else.
func near(visitor string) string {
	p, err := netip.ParsePrefix(visitor)
	if err != nil || !p.Addr().Is6() || p.Bits() < 56 {
		return ""
	}
	return netip.PrefixFrom(p.Addr(), 56).Masked().String()
}

// Add counts an attempt before it is known how it ends, or says how long the visitor has to wait. what is the same for the same
// attempt made again, which counts once; empty is like no other.
func (l *List) Add(visitor, what string, now time.Time) (*Attempt, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut, wide := now.Add(-l.limits.Window), near(visitor)
	l.list = slices.DeleteFunc(l.list, func(a *Attempt) bool { return !a.at.After(cut) })
	var own, around, all []time.Time
	var again *Attempt
	for _, a := range l.list {
		all = append(all, a.at)
		if a.visitor == visitor {
			own = append(own, a.at)
			if what != "" && a.what == what {
				again = a
			}
		}
		if wide != "" && a.near == wide {
			around = append(around, a.at)
		}
	}
	if wait := max(l.until(own, l.limits.Own, now), l.until(around, l.limits.Near, now), l.until(all, l.limits.All, now)); wait > 0 {
		return nil, wait
	}
	if again != nil {
		return again, 0
	}
	a := &Attempt{visitor: visitor, near: wide, what: what, at: now}
	l.list = append(l.list, a)
	if k := l.limits.Keep; k > 0 && len(l.list) > k {
		l.list = slices.Delete(l.list, 0, len(l.list)-k)
	}
	return a, 0
}

// until says when fewer than limit of these attempts, oldest first, are in the window.
func (l *List) until(at []time.Time, limit int, now time.Time) time.Duration {
	if limit == 0 || len(at) < limit {
		return 0
	}
	return max(at[len(at)-limit].Add(l.limits.Window).Sub(now), time.Second)
}

// Forget takes an attempt back that was right.
func (l *List) Forget(a *Attempt) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.drop(a)
}

func (l *List) drop(a *Attempt) {
	if i := slices.Index(l.list, a); i >= 0 {
		l.list = slices.Delete(l.list, i, i+1)
	}
}

// Name says afterwards what an attempt was. One that was made before counts no second time.
func (l *List) Name(a *Attempt, what string) {
	if what == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if slices.ContainsFunc(l.list, func(b *Attempt) bool { return b != a && b.visitor == a.visitor && b.what == what }) {
		l.drop(a)
		return
	}
	a.what = what
}

func (l *List) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.list)
}
