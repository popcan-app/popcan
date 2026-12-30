// Package googletest is a small Google Drive.
package googletest

import (
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
)

const (
	Account    = "0123456789"
	Mail       = "owner@example.com"
	folderType = "application/vnd.google-apps.folder"
	api        = "www.googleapis.com"
)

// server names every file by an id. The ids of twins end in another number, and the world has them as name~2.
type server struct {
	*cloudtest.World
	mu      sync.Mutex
	n       int
	at      map[string]string
	order   []string
	uploads map[string]*upload
}

type meta struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Type    string   `json:"mimeType"`
	Parents []string `json:"parents"`
}

type upload struct {
	meta
	size int64
	b    []byte
	done bool
}

func New(t testing.TB) *cloudtest.World {
	s := &server{at: map[string]string{"root": ""}, uploads: map[string]*upload{}}
	s.World = &cloudtest.World{Auth: cloudtest.Auth{Code: "ABCD-EFGH"}, Hosts: []string{"oauth2.googleapis.com", api}}
	return cloudtest.New(t, s.World, s)
}

func no(w http.ResponseWriter, status int, reason string) {
	cloudtest.Answer(w, status, map[string]any{"error": map[string]any{"code": status, "errors": []map[string]string{{"reason": reason}}}})
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host == "oauth2.googleapis.com" {
		switch r.URL.Path {
		case "/device/code":
			s.Auth.Device(w, r, "verification_url", "https://www.google.com/device")
		case "/token":
			s.Auth.Token(w, r, nil)
		case "/revoke":
			s.Auth.TakeBack()
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/session/") {
		s.piece(w, r)
		return
	}
	if !s.Auth.Good(r) {
		no(w, http.StatusUnauthorized, "authError")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := path.Base(r.URL.Path)
	switch {
	case r.URL.Path == "/drive/v3/about":
		cloudtest.Answer(w, 200, map[string]any{
			"user":         map[string]string{"permissionId": Account, "emailAddress": Mail},
			"storageQuota": map[string]string{"limit": strconv.FormatInt(s.Total, 10), "usage": strconv.FormatInt(s.Used(), 10)},
		})
	case id == "generateIds":
		ids := make([]string, 3)
		for i := range ids {
			s.n++
			ids[i] = "id" + strconv.Itoa(s.n)
		}
		cloudtest.Answer(w, 200, map[string]any{"ids": ids})
	case strings.HasPrefix(r.URL.Path, "/upload/"):
		s.upload(w, r, id)
	case r.URL.Path == "/drive/v3/files" && r.Method == http.MethodGet:
		s.list(w, r)
	case r.URL.Path == "/drive/v3/files":
		var m meta
		if json.Unmarshal(cloudtest.Body(r), &m) != nil || m.Type != folderType {
			no(w, 400, "invalid")
			return
		}
		s.keep(w, m, nil)
	case r.Method == http.MethodDelete:
		at, ok := s.at[id]
		if !ok || !s.Delete(at) {
			no(w, 404, "notFound")
			return
		}
		delete(s.at, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		b, ok := s.Get(s.at[id])
		if !ok || r.URL.Query().Get("alt") != "media" {
			no(w, 404, "notFound")
			return
		}
		cloudtest.Send(w, r, b)
	}
}

// keep puts a file or a folder where its parent is.
func (s *server) keep(w http.ResponseWriter, m meta, b []byte) {
	if _, there := s.at[m.ID]; there {
		no(w, http.StatusConflict, "fileIdInUse")
		return
	}
	if len(m.Parents) != 1 || s.at[m.Parents[0]] == "" && m.Parents[0] != "root" {
		no(w, 404, "notFound")
		return
	}
	at := path.Join(s.at[m.Parents[0]], m.Name)
	for i := 2; ; i++ {
		_, file := s.Get(at)
		if !file && !s.IsFolder(at) {
			break
		}
		at = path.Join(s.at[m.Parents[0]], m.Name) + "~" + strconv.Itoa(i)
	}
	if m.Type == folderType {
		s.Folder(at)
	} else if !s.Put(at, b) {
		no(w, 403, "storageQuotaExceeded")
		return
	}
	s.at[m.ID] = at
	s.order = append(s.order, m.ID)
	cloudtest.Answer(w, 200, map[string]string{"id": m.ID})
}

var (
	inForm   = regexp.MustCompile(`'([^']+)' in parents`)
	nameForm = regexp.MustCompile(`name = '([^']+)'`)
)

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	folders := strings.Contains(q, "mimeType = '"+folderType+"'")
	name := nameForm.FindStringSubmatch(q)
	type file struct {
		ID      string   `json:"id"`
		Name    string   `json:"name"`
		Size    string   `json:"size,omitempty"`
		Parents []string `json:"parents"`
	}
	all := []file{}
	for _, id := range s.order {
		at, ok := s.at[id]
		if !ok || s.IsFolder(at) != folders {
			continue
		}
		b, there := s.Get(at)
		if !folders && !there {
			continue
		}
		plain, _, _ := strings.Cut(path.Base(at), "~")
		if name != nil && name[1] != plain {
			continue
		}
		for _, p := range inForm.FindAllStringSubmatch(q, -1) {
			if up, ok := s.at[p[1]]; ok && strings.Trim(path.Dir("/"+at), "/") == up {
				f := file{ID: id, Name: plain, Parents: []string{p[1]}}
				if !folders {
					f.Size = strconv.Itoa(len(b))
				}
				all = append(all, f)
			}
		}
	}
	from, _ := strconv.Atoi(r.URL.Query().Get("pageToken"))
	const page = 7
	out := map[string]any{"files": all[min(from, len(all)):min(from+page, len(all))]}
	if from+page < len(all) {
		out["nextPageToken"] = strconv.Itoa(from + page)
	}
	cloudtest.Answer(w, 200, out)
}

func (s *server) upload(w http.ResponseWriter, r *http.Request, id string) {
	switch r.URL.Query().Get("uploadType") {
	case "media":
		if at := s.at[id]; at == "" || !s.Put(at, cloudtest.Body(r)) {
			no(w, 403, "storageQuotaExceeded")
		}
	case "multipart":
		_, p, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			no(w, 400, "invalid")
			return
		}
		parts := multipart.NewReader(r.Body, p["boundary"])
		var m meta
		var b []byte
		for i := range 2 {
			part, err := parts.NextPart()
			if err != nil {
				no(w, 400, "invalid")
				return
			}
			raw, _ := io.ReadAll(part)
			if i == 0 {
				_ = json.Unmarshal(raw, &m)
			} else {
				b = raw
			}
		}
		s.keep(w, m, b)
	case "resumable":
		var u upload
		_ = json.Unmarshal(cloudtest.Body(r), &u.meta)
		if _, there := s.at[u.ID]; there {
			no(w, http.StatusConflict, "fileIdInUse")
			return
		}
		u.size, _ = strconv.ParseInt(r.Header.Get("X-Upload-Content-Length"), 10, 64)
		s.uploads[u.ID] = &u
		w.Header().Set("Location", "https://"+api+"/session/"+u.ID)
	}
}

func (s *server) piece(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.uploads[path.Base(r.URL.Path)]
	if u == nil {
		no(w, 404, "notFound")
		return
	}
	if u.done {
		cloudtest.Answer(w, 200, map[string]string{"id": u.ID})
		return
	}
	b := cloudtest.Body(r)
	if from, ok := cloudtest.Begins(r); ok {
		if from != int64(len(u.b)) || from+int64(len(b)) < u.size && len(b)%(256<<10) != 0 {
			no(w, 400, "badRequest")
			return
		}
		u.b = append(u.b, b...)
	}
	if int64(len(u.b)) == u.size {
		u.done = true
		s.keep(w, u.meta, u.b)
		return
	}
	if len(u.b) > 0 {
		w.Header().Set("Range", "bytes=0-"+strconv.Itoa(len(u.b)-1))
	}
	w.WriteHeader(http.StatusPermanentRedirect)
}
