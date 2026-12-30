// Package bell tells open panels over server-sent events that something changed.
package bell

import (
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	MaxListeners = 64
	Life         = 15 * time.Minute
	beatEvery    = 25 * time.Second
	quiet        = 100 * time.Millisecond
	writeWithin  = 10 * time.Second
)

type Bell struct {
	mu     sync.Mutex
	subs   map[string]map[chan struct{}]bool
	n      int
	closed bool
}

func (b *Bell) Ring(topic string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs[topic] {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (b *Bell) Heard() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.n > 0
}

// Listens says whether somebody listens to a topic.
func (b *Bell) Listens(topic string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs[topic]) > 0
}

// Listen answers false when too many listen already or the bell is closed. The channel closes when the topic ends.
func (b *Bell) Listen(topic string) (<-chan struct{}, func(), bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.n >= MaxListeners {
		return nil, nil, false
	}
	c := make(chan struct{}, 1)
	if b.subs == nil {
		b.subs = map[string]map[chan struct{}]bool{}
	}
	if b.subs[topic] == nil {
		b.subs[topic] = map[chan struct{}]bool{}
	}
	b.subs[topic][c] = true
	b.n++
	return c, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.subs[topic][c] {
			b.drop(topic, c)
		}
	}, true
}

func (b *Bell) drop(topic string, c chan struct{}) {
	delete(b.subs[topic], c)
	if len(b.subs[topic]) == 0 {
		delete(b.subs, topic)
	}
	b.n--
	close(c)
}

func (b *Bell) End(topic string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs[topic] {
		b.drop(topic, c)
	}
}

func (b *Bell) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for topic, cs := range b.subs {
		for c := range cs {
			b.drop(topic, c)
		}
	}
}

func (b *Bell) Serve(w http.ResponseWriter, r *http.Request, topic string, life time.Duration) {
	changed, leave, ok := b.Listen(topic)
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
		_ = rc.SetWriteDeadline(time.Now().Add(writeWithin))
		if _, err := io.WriteString(w, text); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send("retry: 2000\n\n") {
		return
	}
	end := time.NewTimer(life)
	defer end.Stop()
	beat := time.NewTicker(beatEvery)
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
			case <-time.After(quiet):
			}
		}
	}
}
