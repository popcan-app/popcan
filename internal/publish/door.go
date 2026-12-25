package publish

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/webui"
)

// policy leaves a page the freedom of an ordinary website: it lives under a host of its own, where nobody is signed in.
const policy = "base-uri 'none'; object-src 'none'; frame-ancestors 'none'"

// cannotSend stands above a preview, never in a published page.
const cannotSend = `Preview: this page sends mail or SMS, and your answers let nothing out without asking you. Visitors cannot wait for that, so these calls will fail. To let them through, choose "Up to a daily limit" for "Send mail and SMS" in "What agents may do".`

// Handler answers visitors. It reads no cookie and no header with a key, and a body only for a call of a server function
// (call) or to cancel a booking. Everything it does not serve is the same 404, whether it never was there, ended or was withdrawn.
func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.serve(w, r) {
			http.NotFound(w, r)
		}
	})
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request) bool {
	ctx := r.Context()
	calls := r.Method == http.MethodPost
	if !calls && r.Method != http.MethodGet && r.Method != http.MethodHead || r.Header.Get("Service-Worker") != "" {
		return false
	}
	// Under the panel's host name a page would share its cookies and its storage, whatever the port.
	if own := api.NameOf(s.d.Origin(ctx)); own == "" || api.HostName(r.Host) != own {
		return false
	}
	root, rest, slash := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if root == bookings.Root {
		key, file, whole := strings.Cut(rest, "/")
		return whole && s.d.Bookings != nil && s.d.Bookings.Serve(w, r, key, file)
	}
	at, draft := root, root == previewRoot
	if draft || root == secretRoot {
		at, rest, slash = strings.Cut(rest, "/")
		if at == "" || len(at) > 64 {
			return false
		}
	}
	p, ok := s.find(ctx, root, at)
	if !ok {
		return false
	}
	if calls {
		dir, name, _ := strings.Cut(rest, "/")
		return !draft && dir == callRoot && s.call(w, r, p.Name, name)
	}
	switch {
	case !slash:
		w.Header().Set("Location", at+"/")
		w.WriteHeader(http.StatusFound)
		return true
	case rest == "":
		if !s.document(w, r, p, draft) {
			return false
		}
		if draft && r.Method == http.MethodGet {
			s.opens(p)
		}
		return true
	case rest == p.Script():
		return s.script(w, r, p, draft)
	}
	return false
}

func (s *Service) find(ctx context.Context, root, at string) (publicpage.Page, bool) {
	now := s.d.Now().Unix()
	switch root {
	case previewRoot:
		return s.previewed(at)
	case secretRoot:
		r, err := s.d.Q.PageAtKey(ctx, db.PageAtKeyParams{KeyHash: hashOf(at), Now: now})
		return publicpage.Page{Name: r.Name, Version: r.Version, Title: r.Title, Description: r.Description}, err == nil
	}
	if !validPath.MatchString(at) {
		return publicpage.Page{}, false
	}
	r, err := s.d.Q.PageAtPath(ctx, db.PageAtPathParams{Path: at, Now: now})
	return publicpage.Page{Name: r.Name, Version: r.Version, Title: r.Title, Description: r.Description}, err == nil
}

func open(w http.ResponseWriter, kind string) {
	h := w.Header()
	h.Set("Content-Type", kind+"; charset=utf-8")
	h.Set("Content-Security-Policy", policy)
	h.Set("Referrer-Policy", "strict-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
}

func (s *Service) document(w http.ResponseWriter, r *http.Request, p publicpage.Page, draft bool) bool {
	note := ""
	if draft && s.cannotSend(r.Context(), p.Functions) {
		note = cannotSend
	}
	text, err := p.Document(note)
	if err != nil {
		return false
	}
	open(w, "text/html")
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(text))
	return true
}

// script asks the browser to check its copy each time, so that a withdrawn page is gone at once.
func (s *Service) script(w http.ResponseWriter, r *http.Request, p publicpage.Page, draft bool) bool {
	var body io.ReadSeeker = strings.NewReader(p.Browser)
	packed := false
	if !draft {
		b, err := s.d.Q.PublishedScript(r.Context(), db.PublishedScriptParams{Name: p.Name, Version: p.Version})
		if err != nil {
			return false
		}
		packed = webui.Accepts(strings.Join(r.Header.Values("Accept-Encoding"), ","), "gzip")
		if !packed {
			if b, err = unpack(b); err != nil {
				return false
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
	return true
}

func unpack(b []byte) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(z)
}
