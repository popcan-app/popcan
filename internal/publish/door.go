package publish

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/visitorpage"
	"github.com/popcan-app/popcan/internal/webui"
)

// policy leaves a page the freedom of an ordinary website: it lives under a host of its own, where nobody is signed in.
const policy = "base-uri 'none'; object-src 'none'; frame-ancestors 'none'"

// cannotSend stands above a preview, never in a published page.
const cannotSend = `Preview: this page sends mail or SMS, and your answers let nothing out without asking you. Visitors cannot wait for that, so these calls will fail. To let them through, choose "Up to a daily limit" for "Send mail and SMS" in "What agents may do".`

// Handler answers visitors. It reads no cookie and no header with a key, and a body only for a call of a server function
// (call) or to cancel a booking. Everything it does not serve is the same 404, whether it never was there, ended or was
// withdrawn; what could not be read now is the same 503.
func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch ok, err := s.serve(w, r); {
		case err != nil:
			visitorpage.Resting(w)
		case !ok:
			visitorpage.Nothing(w)
		}
	})
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request) (bool, error) {
	ctx := r.Context()
	calls := r.Method == http.MethodPost
	if !calls && !reading(r) || r.Header.Get("Service-Worker") != "" {
		return false, nil
	}
	// Under the panel's host name a page would share its cookies and its storage, whatever the port.
	if own := api.NameOf(s.d.Origin(ctx)); own == "" || api.HostName(r.Host) != own {
		return false, nil
	}
	if reading(r) {
		if wait := s.opens.take(s.visitor(r), s.d.Now()); wait > 0 {
			visitorpage.Busy(w, wait)
			return true, nil
		}
	}
	root, rest, slash := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if root == bookings.Root {
		key, file, whole := strings.Cut(rest, "/")
		if !whole || s.d.Bookings == nil {
			return false, nil
		}
		return s.d.Bookings.Serve(w, r, key, file)
	}
	at, draft := root, root == previewRoot
	if draft || root == secretRoot {
		at, rest, slash = strings.Cut(rest, "/")
		if at == "" || len(at) > 64 {
			return false, nil
		}
	}
	p, err := s.find(ctx, root, at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if calls {
		dir, name, _ := strings.Cut(rest, "/")
		return !draft && dir == callRoot && s.call(w, r, p.Name, name), nil
	}
	switch {
	case !slash:
		w.Header().Set("Location", at+"/")
		w.WriteHeader(http.StatusFound)
		return true, nil
	case rest == "":
		if err := s.document(w, r, p, draft); err != nil {
			return false, err
		}
		if draft && r.Method == http.MethodGet {
			s.noteOpened(p)
		}
		return true, nil
	case rest == p.Script():
		return s.script(w, r, p, draft)
	}
	return false, nil
}

// find answers sql.ErrNoRows for every link that opens nothing.
func (s *Service) find(ctx context.Context, root, at string) (publicpage.Page, error) {
	now := s.d.Now().Unix()
	switch root {
	case previewRoot:
		if p, ok := s.previewed(at); ok {
			return p, nil
		}
		return publicpage.Page{}, sql.ErrNoRows
	case secretRoot:
		r, err := s.d.Q.PageAtKey(ctx, db.PageAtKeyParams{KeyHash: hashOf(at), Now: now})
		return publicpage.Page{Name: r.Name, Version: r.Version, Title: r.Title, Description: r.Description}, err
	}
	if !validPath.MatchString(at) {
		return publicpage.Page{}, sql.ErrNoRows
	}
	r, err := s.d.Q.PageAtPath(ctx, db.PageAtPathParams{Path: at, Now: now})
	return publicpage.Page{Name: r.Name, Version: r.Version, Title: r.Title, Description: r.Description}, err
}

func open(w http.ResponseWriter, kind string) {
	h := w.Header()
	h.Set("Content-Type", kind+"; charset=utf-8")
	h.Set("Content-Security-Policy", policy)
	h.Set("Referrer-Policy", "strict-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
}

func (s *Service) document(w http.ResponseWriter, r *http.Request, p publicpage.Page, draft bool) error {
	note := ""
	if draft && s.cannotSend(r.Context(), p.Functions) {
		note = cannotSend
	}
	text, err := p.Document(note)
	if err != nil {
		return err
	}
	open(w, "text/html")
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(text))
	return nil
}

// script asks the browser to check its copy each time, so that a withdrawn page is gone at once.
func (s *Service) script(w http.ResponseWriter, r *http.Request, p publicpage.Page, draft bool) (bool, error) {
	var body io.ReadSeeker = strings.NewReader(p.Browser)
	packed := false
	if !draft {
		b, err := s.d.Q.PublishedScript(r.Context(), db.PublishedScriptParams{Name: p.Name, Version: p.Version})
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		packed = webui.Accepts(strings.Join(r.Header.Values("Accept-Encoding"), ","), "gzip")
		if !packed {
			if b, err = unpack(b); err != nil {
				return false, err
			}
		}
		body = bytes.NewReader(b)
	}
	open(w, "text/javascript")
	h := w.Header()
	h.Set("Cache-Control", "private, no-cache")
	h.Set("Vary", "Accept-Encoding")
	tag := p.Version
	if packed {
		h.Set("Content-Encoding", "gzip")
		tag += "-gz"
	}
	h.Set("ETag", `"`+tag+`"`)
	http.ServeContent(w, r, "", time.Time{}, body)
	return true, nil
}

func unpack(b []byte) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(z)
}
