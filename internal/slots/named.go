package slots

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxNamedKeys = 16
	maxKeyLen    = 200
)

var namedPrefixes = []string{"line:", "alias:", "account:", "app:"}

// ValidKey reports whether k names a server-level resource: line:, alias:, account: or app:.
func ValidKey(k string) bool {
	if len(k) > maxKeyLen {
		return false
	}
	i := slices.IndexFunc(namedPrefixes, func(p string) bool { return strings.HasPrefix(k, p) })
	if i < 0 || len(k) == len(namedPrefixes[i]) {
		return false
	}
	for _, r := range k {
		if r <= ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

type NamedLease struct {
	ID       string    `json:"id"`
	Holder   Holder    `json:"holder"`
	Keys     []string  `json:"keys"`
	Acquired time.Time `json:"acquired"`
}

type NamedWaiter struct {
	ID       string    `json:"id"`
	Holder   Holder    `json:"holder"`
	Keys     []string  `json:"keys"`
	Since    time.Time `json:"since"`
	Position int       `json:"position"`
	Reason   string    `json:"reason"`
}

type NamedSnapshot struct {
	Leases []NamedLease  `json:"leases"`
	Queue  []NamedWaiter `json:"queue"`
}

// Named queues server-level resources shared by every device: phone lines, mailboxes,
// accounts. Same priority classes and aging as Core, no displays and no budget.
type Named struct {
	now func() time.Time

	mu      sync.Mutex
	leases  map[string]*NamedLease
	queue   []*NamedWaiter
	waiting map[string]chan *NamedLease
	seq     int
}

func NewNamed(now func() time.Time) *Named {
	return &Named{now: now, leases: map[string]*NamedLease{}, waiting: map[string]chan *NamedLease{}}
}

func (n *Named) holderOf(key string) *NamedLease {
	for _, l := range n.sorted() {
		if slices.Contains(l.Keys, key) {
			return l
		}
	}
	return nil
}

func (n *Named) sorted() []*NamedLease {
	out := make([]*NamedLease, 0, len(n.leases))
	for _, l := range n.leases {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b *NamedLease) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (n *Named) free(keys []string) bool {
	return !slices.ContainsFunc(keys, func(k string) bool { return n.holderOf(k) != nil })
}

func (n *Named) grant(h Holder, keys []string, now time.Time) *NamedLease {
	n.seq++
	l := &NamedLease{ID: fmt.Sprintf("n%d", n.seq), Holder: h, Keys: slices.Clone(keys), Acquired: now}
	n.leases[l.ID] = l
	return l
}

func (n *Named) reorder(now time.Time) {
	slices.SortStableFunc(n.queue, func(a, b *NamedWaiter) int {
		ea, eb := Effective(a.Holder.Kind, a.Since, now), Effective(b.Holder.Kind, b.Since, now)
		if ea != eb {
			return eb - ea
		}
		if !a.Since.Equal(b.Since) {
			return a.Since.Compare(b.Since)
		}
		return strings.Compare(a.ID, b.ID)
	})
	for i, w := range n.queue {
		w.Position = i + 1
		w.Reason = ""
		for _, k := range w.Keys {
			if l := n.holderOf(k); l != nil {
				w.Reason = k + " is held by " + l.Holder.Name
				break
			}
		}
	}
}

func (n *Named) pump(now time.Time) {
	n.reorder(now)
	for i := 0; i < len(n.queue); {
		w := n.queue[i]
		if !n.free(w.Keys) {
			i++
			continue
		}
		l := n.grant(w.Holder, w.Keys, now)
		n.queue = slices.Delete(n.queue, i, i+1)
		if ch, ok := n.waiting[w.ID]; ok {
			ch <- l
			delete(n.waiting, w.ID)
		} else {
			delete(n.leases, l.ID)
		}
	}
	n.reorder(now)
}

type NamedTicket struct {
	n      *Named
	lease  *NamedLease
	waiter string
	ch     chan *NamedLease
}

type NamedHandle struct {
	n     *Named
	lease NamedLease
}

func (h *NamedHandle) ID() string     { return h.lease.ID }
func (h *NamedHandle) Keys() []string { return slices.Clone(h.lease.Keys) }

func (h *NamedHandle) Release() {
	h.n.mu.Lock()
	defer h.n.mu.Unlock()
	if _, ok := h.n.leases[h.lease.ID]; ok {
		delete(h.n.leases, h.lease.ID)
		h.n.pump(h.n.now())
	}
}

func (t *NamedTicket) Granted() bool  { return t.ch == nil }
func (t *NamedTicket) Waiter() string { return t.waiter }

// Enqueue asks for every key at once, all or nothing, without blocking.
func (n *Named) Enqueue(h Holder, keys []string) (*NamedTicket, error) {
	keys = slices.Compact(slices.Sorted(slices.Values(keys)))
	if h.Kind.Priority() == 0 || h.ID == "" || len(keys) == 0 || len(keys) > maxNamedKeys || slices.ContainsFunc(keys, func(k string) bool { return !ValidKey(k) }) {
		return nil, ErrInvalid
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	now := n.now()
	if n.free(keys) {
		return &NamedTicket{n: n, lease: n.grant(h, keys, now)}, nil
	}
	if len(n.queue) >= maxQueue {
		return nil, ErrQueueFull
	}
	n.seq++
	w := &NamedWaiter{ID: fmt.Sprintf("nw%d", n.seq), Holder: h, Keys: keys, Since: now}
	n.queue = append(n.queue, w)
	ch := make(chan *NamedLease, 1)
	n.waiting[w.ID] = ch
	n.reorder(now)
	return &NamedTicket{n: n, waiter: w.ID, ch: ch}, nil
}

func (t *NamedTicket) Wait(ctx context.Context) (*NamedHandle, error) {
	l := t.lease
	if t.ch != nil {
		select {
		case l = <-t.ch:
		case <-ctx.Done():
			t.Cancel()
			return nil, ctx.Err()
		}
	}
	return &NamedHandle{n: t.n, lease: *l}, nil
}

func (t *NamedTicket) Cancel() {
	if t.ch == nil {
		return
	}
	n := t.n
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.waiting, t.waiter)
	if i := slices.IndexFunc(n.queue, func(w *NamedWaiter) bool { return w.ID == t.waiter }); i >= 0 {
		n.queue = slices.Delete(n.queue, i, i+1)
		n.reorder(n.now())
		return
	}
	select {
	case l := <-t.ch:
		delete(n.leases, l.ID)
		n.pump(n.now())
	default:
	}
}

func (n *Named) Acquire(ctx context.Context, h Holder, keys []string) (*NamedHandle, error) {
	t, err := n.Enqueue(h, keys)
	if err != nil {
		return nil, err
	}
	return t.Wait(ctx)
}

// Blockers are the holders a waiting ticket waits for.
func (n *Named) Blockers(waiter string) []Holder {
	n.mu.Lock()
	defer n.mu.Unlock()
	i := slices.IndexFunc(n.queue, func(w *NamedWaiter) bool { return w.ID == waiter })
	if i < 0 {
		return nil
	}
	var out []Holder
	for _, k := range n.queue[i].Keys {
		if l := n.holderOf(k); l != nil && !slices.Contains(out, l.Holder) {
			out = append(out, l.Holder)
		}
	}
	return out
}

func (n *Named) Waiting(waiter string) (NamedWaiter, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, w := range n.queue {
		if w.ID == waiter {
			return *w, true
		}
	}
	return NamedWaiter{}, false
}

func (n *Named) Snapshot() NamedSnapshot {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.reorder(n.now())
	s := NamedSnapshot{Leases: []NamedLease{}, Queue: []NamedWaiter{}}
	for _, l := range n.sorted() {
		s.Leases = append(s.Leases, *l)
	}
	for _, w := range n.queue {
		s.Queue = append(s.Queue, *w)
	}
	return s
}
