package assets

import (
	"bytes"
	"errors"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/api"
)

const Path = "/media/"

func Register(s *api.Server, svc *Service) {
	h := s.Raw("widgets.read", svc.serve)
	s.Mux.Handle("GET "+Path+"{id}", h)
	s.Mux.Handle("HEAD "+Path+"{id}", h)
	s.Mux.Handle("GET "+Path+"{id}/blur", s.Raw("widgets.read", svc.serveBlur))
}

func safeHeaders(h http.Header, mime string) {
	h.Set("Content-Type", mime)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Disposition", "inline")
}

func (s *Service) serveBlur(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	g, err := s.Glass(r.Context(), id)
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrInvalid), errors.Is(err, ErrTooLarge):
		http.Error(w, "not found", http.StatusNotFound)
		return
	case err != nil:
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	safeHeaders(w.Header(), "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(g.JPEG))
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request) {
	a, f, err := s.Open(r.Context(), r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	h := w.Header()
	safeHeaders(h, a.MIME)
	etag := a.ID
	switch a.Upgrade {
	case UpgradePending:
		h.Set("Cache-Control", "private, no-cache")
	case UpgradeDone:
		etag += "-u"
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	default:
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	h.Set("ETag", `"`+etag+`"`)
	http.ServeContent(w, r, "", time.Time{}, f)
}
