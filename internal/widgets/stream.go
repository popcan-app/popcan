package widgets

import (
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	maxListeners = 64
	streamLife   = 15 * time.Minute
	streamBeat   = 25 * time.Second
	streamQuiet  = 100 * time.Millisecond
	streamWrite  = 10 * time.Second
)

// bell tells open panels that some widget changed. It carries nothing about it: they ask for the widgets with their own
// rights.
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

// stream is the server-sent events of widgets. It ends by itself after a while, and the panel comes back with a session
// that is checked again.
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
			select {
			case <-r.Context().Done():
				return
			case <-time.After(streamQuiet):
			}
		}
	}
}

// Ring tells the open panels to look again, for a page that changed.
func (s *Service) Ring() { s.bell.ring() }
