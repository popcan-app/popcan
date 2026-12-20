package agent

import (
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/api"
)

// chatStreamLife is how long a chat stream lasts; tests shorten it while streams of the test before may still read it.
var chatStreamLife atomic.Int64

func init() { chatStreamLife.Store(int64(15 * time.Minute)) }

const (
	maxChatListeners = 64
	chatStreamBeat   = 25 * time.Second
	chatStreamQuiet  = 100 * time.Millisecond
	chatStreamWrite  = 10 * time.Second
)

// bells tell the panels that watch a chat that it changed. They carry nothing about it: a panel asks for the chat with
// its own rights.
type bells struct {
	mu     sync.Mutex
	subs   map[string]map[chan struct{}]bool
	n      int
	closed bool
}

func (b *bells) ring(chat string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs[chat] {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (b *bells) listen(chat string) (<-chan struct{}, func(), bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.n >= maxChatListeners {
		return nil, nil, false
	}
	c := make(chan struct{}, 1)
	if b.subs == nil {
		b.subs = map[string]map[chan struct{}]bool{}
	}
	if b.subs[chat] == nil {
		b.subs[chat] = map[chan struct{}]bool{}
	}
	b.subs[chat][c] = true
	b.n++
	return c, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.subs[chat][c] {
			b.drop(chat, c)
		}
	}, true
}

func (b *bells) drop(chat string, c chan struct{}) {
	delete(b.subs[chat], c)
	if len(b.subs[chat]) == 0 {
		delete(b.subs, chat)
	}
	b.n--
	close(c)
}

func (b *bells) end(chat string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs[chat] {
		b.drop(chat, c)
	}
}

func (b *bells) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for chat, cs := range b.subs {
		for c := range cs {
			b.drop(chat, c)
		}
	}
}

// Ring tells the panels that watch a chat to read it again: its messages, status or waiting requests changed.
func (s *Service) Ring(chat string) {
	if chat != "" {
		s.bells.ring(chat)
	}
}

// gone rings a chat that no longer exists one last time and ends its streams.
func (s *Service) gone(chat string) {
	s.bells.ring(chat)
	s.bells.end(chat)
}

// CloseStreams ends every open stream of chats, so a server that stops does not wait for the panels.
func (s *Service) CloseStreams() { s.bells.close() }

// stream is the server-sent events of one chat: "changed" with no content. It ends by itself after a while, and the
// panel comes back with a session that is checked again.
func (s *Service) stream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if len(id) > 40 {
		http.Error(w, "chat not found", http.StatusNotFound)
		return
	}
	if _, err := s.Get(r.Context(), id); err != nil {
		if errors.Is(err, ErrNotFound) {
			http.Error(w, "chat not found", http.StatusNotFound)
		} else {
			http.Error(w, "the agent failed", http.StatusInternalServerError)
		}
		return
	}
	changed, leave, ok := s.bells.listen(id)
	if !ok {
		http.Error(w, "too many open chats", http.StatusServiceUnavailable)
		return
	}
	defer leave()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	send := func(text string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(chatStreamWrite))
		if _, err := io.WriteString(w, text); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send("retry: 2000\n\n") {
		return
	}
	end := time.NewTimer(time.Duration(chatStreamLife.Load()))
	defer end.Stop()
	beat := time.NewTicker(chatStreamBeat)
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
			case <-time.After(chatStreamQuiet):
			}
		}
	}
}

// RegisterStream serves the events of a chat to whoever may read chats.
func RegisterStream(s *api.Server, svc *Service) {
	s.Mux.Handle("GET /api/v1/agent/chats/{id}/events", s.Raw("agent.read", svc.stream))
}
