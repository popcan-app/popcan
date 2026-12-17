package hooks

import (
	"context"
	"errors"
	"sync"
	"time"
)

var ErrTimeout = errors.New("hooks: nothing like that arrived in time")

const (
	hubKeep = 10 * time.Minute
	hubSize = 500
)

type seen struct {
	e  Event
	at time.Time
}

// Hub keeps what arrived in the last minutes in memory, for runs that wait for it.
type Hub struct {
	now  func() time.Time
	mu   sync.Mutex
	ring []seen
	wake chan struct{}
}

func NewHub(now func() time.Time) *Hub { return &Hub{now: now, wake: make(chan struct{})} }

func (h *Hub) Add(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	from := 0
	for from < len(h.ring) && (now.Sub(h.ring[from].at) > hubKeep || len(h.ring)-from >= hubSize) {
		from++
	}
	h.ring = append(h.ring[from:len(h.ring):len(h.ring)], seen{e: e, at: now})
	close(h.wake)
	h.wake = make(chan struct{})
}

func (h *Hub) find(since time.Time, take func(Event) bool) (Event, bool, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.ring {
		if !s.at.Before(since) && take(s.e) {
			return s.e, true, nil
		}
	}
	return Event{}, false, h.wake
}

// Wait answers the first event since a time that take accepts. take runs under a lock and must be quick.
func (h *Hub) Wait(ctx context.Context, since time.Time, timeout time.Duration, take func(Event) bool) (Event, error) {
	t := time.NewTimer(timeout)
	defer t.Stop()
	for {
		e, ok, wake := h.find(since, take)
		if ok {
			return e, nil
		}
		select {
		case <-wake:
		case <-ctx.Done():
			return Event{}, ctx.Err()
		case <-t.C:
			return Event{}, ErrTimeout
		}
	}
}
