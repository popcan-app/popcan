// Package webdavtest is a small WebDAV server.
package webdavtest

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
)

const (
	Address  = "http://dav.example"
	User     = "owner"
	Password = "app-password"
)

type server struct {
	*cloudtest.World
	// under is the path the files begin at; a Nextcloud also answers status.php.
	under string
}

func New(t testing.TB, nextcloud bool) *cloudtest.World {
	s := &server{World: &cloudtest.World{}}
	if nextcloud {
		s.under = "/remote.php/dav/files/" + User
	}
	return cloudtest.New(t, s.World, s)
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/status.php" && s.under != "" {
		cloudtest.Answer(w, 200, map[string]any{"installed": true, "versionstring": "32.0.1"})
		return
	}
	at, ok := strings.CutPrefix(r.URL.Path, s.under)
	if user, pass, _ := r.BasicAuth(); user != User || pass != Password {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	at = strings.Trim(at, "/")
	b, file := s.Get(at)
	switch r.Method {
	case "PROPFIND":
		s.list(w, r, at, len(b), file)
	case "MKCOL":
		switch {
		case file || s.IsFolder(at):
			w.WriteHeader(http.StatusMethodNotAllowed)
		case !s.IsFolder(path.Dir("/" + at)):
			w.WriteHeader(http.StatusConflict)
		default:
			s.Folder(at)
			w.WriteHeader(http.StatusCreated)
		}
	case http.MethodPut:
		if !s.IsFolder(path.Dir("/" + at)) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if !s.Put(at, cloudtest.Body(r)) {
			w.WriteHeader(http.StatusInsufficientStorage)
			return
		}
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		if !file {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		cloudtest.Send(w, r, b)
	case http.MethodDelete:
		if !s.Delete(at) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "MOVE":
		s.move(w, r, at, b, file)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *server) move(w http.ResponseWriter, r *http.Request, at string, b []byte, file bool) {
	u, err := url.Parse(r.Header.Get("Destination"))
	if err != nil || !file {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	to := strings.TrimPrefix(u.Path, s.under)
	if _, there := s.Get(to); there && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	s.Delete(at)
	s.Put(to, b)
	w.WriteHeader(http.StatusCreated)
}

func (s *server) list(w http.ResponseWriter, r *http.Request, at string, size int, file bool) {
	if !file && !s.IsFolder(at) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, xml.Header, `<d:multistatus xmlns:d="DAV:">`)
	say := func(name string, dir bool, size int64) {
		href, kind := (&url.URL{Path: s.under + "/" + name}).EscapedPath(), ""
		if dir {
			href, kind = strings.TrimSuffix(href, "/")+"/", `<d:collection/>`
		}
		more := ""
		if !dir {
			more = fmt.Sprintf(`<d:getcontentlength>%d</d:getcontentlength>`, size)
		}
		if name == "" {
			more = fmt.Sprintf(`<d:quota-available-bytes>%d</d:quota-available-bytes><d:quota-used-bytes>%d</d:quota-used-bytes>`, s.Total-s.Used(), s.Used())
		}
		_, _ = fmt.Fprintf(w, `<d:response><d:href>%s</d:href><d:propstat><d:prop><d:resourcetype>%s</d:resourcetype><d:getlastmodified>%s</d:getlastmodified>%s</d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`,
			href, kind, time.Now().UTC().Format(http.TimeFormat), more)
	}
	say(at, !file, int64(size))
	if r.Header.Get("Depth") == "1" && !file {
		for _, e := range s.List(at, false) {
			say(e.Path, e.Dir, e.Size)
		}
	}
	_, _ = fmt.Fprint(w, `</d:multistatus>`)
}
