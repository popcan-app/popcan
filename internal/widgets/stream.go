package widgets

import (
	"net/http"

	"github.com/popcan-app/popcan/internal/bell"
)

// Ring tells the open panels to look again, for a page that changed.
func (s *Service) Ring() { s.bell.Ring("") }

// CloseStreams ends every open stream, so a server that stops does not wait for the panels.
func (s *Service) CloseStreams() { s.bell.Close() }

func (s *Service) stream(w http.ResponseWriter, r *http.Request) { s.bell.Serve(w, r, "", bell.Life) }
