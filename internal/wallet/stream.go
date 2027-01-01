package wallet

import (
	"net/http"

	"github.com/popcan-app/popcan/internal/bell"
)

func (s *Service) touch() {
	s.changes.Add(1)
	s.bell.Ring("")
}

// CloseStreams ends every open stream, so a server that stops does not wait for the panels.
func (s *Service) CloseStreams() { s.bell.Close() }

func (s *Service) stream(w http.ResponseWriter, r *http.Request) { s.bell.Serve(w, r, "", bell.Life) }
