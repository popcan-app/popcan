package apps

import (
	"context"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/bell"
)

const lookEvery = 2 * time.Second

// Changed tells open panels to look again.
func (s *Service) Changed() { s.bell.Ring("") }

// CloseStreams ends every open stream, so a server that stops does not wait for the panels.
func (s *Service) CloseStreams() { s.bell.Close() }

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
	if !s.bell.Heard() {
		return last
	}
	now, err := s.print(ctx)
	if err != nil || now == last {
		return last
	}
	s.bell.Ring("")
	return now
}

func (s *Service) stream(w http.ResponseWriter, r *http.Request) { s.bell.Serve(w, r, "", bell.Life) }
