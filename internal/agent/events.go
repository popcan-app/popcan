package agent

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/bell"
)

// chatStreamLife is how long a chat stream lasts; tests shorten it while streams of the test before may still read it.
var chatStreamLife atomic.Int64

func init() { chatStreamLife.Store(int64(bell.Life)) }

// Ring tells the panels that watch a chat to read it again: its messages, status or waiting requests changed.
func (s *Service) Ring(chat string) {
	if chat != "" {
		s.bells.Ring(chat)
	}
}

// gone rings a chat that no longer exists one last time and ends its streams.
func (s *Service) gone(chat string) {
	if s.d.Usage != nil {
		_ = s.d.Usage.ForgetChat(context.Background(), chat)
	}
	s.bells.Ring(chat)
	s.bells.End(chat)
	s.mu.Lock()
	s.dropHint(chat)
	fs := slices.Clone(s.left)
	s.mu.Unlock()
	for _, f := range fs {
		f()
	}
}

// OnGone is told after a chat was deleted.
func (s *Service) OnGone(f func()) {
	s.mu.Lock()
	s.left = append(s.left, f)
	s.mu.Unlock()
}

// CloseStreams ends every open stream of chats, so a server that stops does not wait for the panels.
func (s *Service) CloseStreams() { s.bells.Close() }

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
	if p, ok := api.PrincipalFrom(r.Context()); ok && p.Kind == "owner" {
		s.hint(id, true)
	}
	s.bells.Serve(w, r, id, time.Duration(chatStreamLife.Load()))
}

// RegisterStream serves the events of a chat to whoever may read chats.
func RegisterStream(s *api.Server, svc *Service) {
	s.Mux.Handle("GET /api/v1/agent/chats/{id}/events", s.Raw("agent.read", svc.stream))
}
