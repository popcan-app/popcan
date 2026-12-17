package apps

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	maxListeners = 64
	streamLife   = 15 * time.Minute
	streamBeat   = 25 * time.Second
	streamWrite  = 10 * time.Second
	lookEvery    = 2 * time.Second
)

// bell tells open panels that the list changed. It says nothing about it: they ask again with their own rights.
type bell struct {
	mu     sync.Mutex
	subs   map[chan struct{}]bool
	closed bool
}

func (b *bell) ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (b *bell) heard() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs) > 0
}

func (b *bell) listen() (<-chan struct{}, func(), bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || len(b.subs) >= maxListeners {
		return nil, nil, false
	}
	c := make(chan struct{}, 1)
	if b.subs == nil {
		b.subs = map[chan struct{}]bool{}
	}
	b.subs[c] = true
	return c, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.subs[c] {
			delete(b.subs, c)
			close(c)
		}
	}, true
}

// Changed tells open panels to look again.
func (s *Service) Changed() { s.bell.ring() }

// CloseStreams ends every open stream, so a server that stops does not wait for the panels.
func (s *Service) CloseStreams() {
	s.bell.mu.Lock()
	defer s.bell.mu.Unlock()
	s.bell.closed = true
	for c := range s.bell.subs {
		delete(s.bell.subs, c)
		close(c)
	}
}

// Watch compares the list with itself every two seconds, only while a panel listens.
func (s *Service) Watch(ctx context.Context) {
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	var last [32]byte
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			last = s.look(ctx, last)
		}
	}
}

func (s *Service) look(ctx context.Context, last [32]byte) [32]byte {
	if !s.bell.heard() {
		return last
	}
	now, err := s.print(ctx)
	if err != nil || now == last {
		return last
	}
	s.bell.ring()
	return now
}

func (s *Service) stream(w http.ResponseWriter, r *http.Request) {
	changed, leave, ok := s.bell.listen()
	if !ok {
		http.Error(w, "too many open panels", http.StatusServiceUnavailable)
		return
	}
	defer leave()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	send := func(text string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(streamWrite))
		if _, err := io.WriteString(w, text); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send("retry: 2000\n\n") {
		return
	}
	end := time.NewTimer(streamLife)
	defer end.Stop()
	beat := time.NewTicker(streamBeat)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-end.C:
			return
		case <-beat.C:
			if !send(": \n\n") {
				return
			}
		case _, open := <-changed:
			if !open || !send("event: changed\ndata: 1\n\n") {
				return
			}
		}
	}
}
