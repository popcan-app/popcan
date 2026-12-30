// Package dropboxtest is a small Dropbox.
package dropboxtest

import (
	"encoding/json"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
)

const (
	Account = "dbid:owner"
	Mail    = "owner@example.com"
	api     = "api.dropboxapi.com"
	content = "content.dropboxapi.com"
	page    = 5
)

type server struct {
	*cloudtest.World
	writes atomic.Int32
	mu     sync.Mutex
	n      int
	open   map[string][]byte
}

func New(t testing.TB) *cloudtest.World {
	s := &server{open: map[string][]byte{}}
	s.World = &cloudtest.World{Auth: cloudtest.Auth{Code: "pasted-code"}, Hosts: []string{api, content}}
	return cloudtest.New(t, s.World, s)
}

func no(w http.ResponseWriter, sum string, more map[string]any) {
	if more == nil {
		more = map[string]any{".tag": sum}
	}
	cloudtest.Answer(w, http.StatusConflict, map[string]any{"error_summary": sum + "/..", "error": more})
}

type args struct {
	Path      string `json:"path"`
	Mode      string `json:"mode"`
	Recursive bool   `json:"recursive"`
	Cursor    any    `json:"cursor"`
	Commit    *args  `json:"commit"`
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	what := strings.TrimPrefix(r.URL.Path, "/2/")
	if r.URL.Path == "/oauth2/token" {
		s.Auth.Token(w, r, map[string]any{"account_id": Account})
		return
	}
	if !s.Auth.Good(r) {
		cloudtest.Answer(w, http.StatusUnauthorized, map[string]any{"error_summary": "expired_access_token/.."})
		return
	}
	raw, arg := cloudtest.Body(r), []byte(r.Header.Get("Dropbox-Api-Arg"))
	if r.Host == api {
		arg = raw
	}
	var a args
	if json.Unmarshal(arg, &a) != nil {
		http.Error(w, "bad arguments", http.StatusBadRequest)
		return
	}
	switch what {
	case "users/get_current_account":
		cloudtest.Answer(w, 200, map[string]string{"account_id": Account, "email": Mail})
	case "users/get_space_usage":
		cloudtest.Answer(w, 200, map[string]any{"used": s.Used(), "allocation": map[string]any{".tag": "individual", "allocated": s.Total}})
	case "auth/token/revoke":
		s.Auth.TakeBack()
		cloudtest.Answer(w, 200, nil)
	case "files/list_folder":
		if a.Path != "" && !s.IsFolder(a.Path) {
			no(w, "path/not_found", nil)
			return
		}
		s.list(w, a.Path, a.Recursive, 0)
	case "files/list_folder/continue":
		c, _ := a.Cursor.(string)
		p := strings.SplitN(c, "|", 3)
		from, _ := strconv.Atoi(p[0])
		s.list(w, p[2], p[1] == "true", from)
	case "files/get_metadata":
		if b, ok := s.Get(a.Path); ok {
			cloudtest.Answer(w, 200, map[string]any{".tag": "file", "name": path.Base(a.Path), "path_lower": strings.ToLower(a.Path), "size": len(b)})
		} else {
			no(w, "path/not_found", nil)
		}
	case "files/download":
		b, ok := s.Get(a.Path)
		if !ok {
			no(w, "path/not_found", nil)
			return
		}
		cloudtest.Send(w, r, b)
	case "files/upload":
		s.change(w, func() { s.keep(w, a, raw) })
	case "files/delete_v2":
		s.change(w, func() {
			if !s.Delete(a.Path) {
				no(w, "path_lookup/not_found", nil)
				return
			}
			cloudtest.Answer(w, 200, map[string]any{})
		})
	default:
		s.session(w, what, a, raw)
	}
}

// change refuses a second one at the same time, as Dropbox does.
func (s *server) change(w http.ResponseWriter, do func()) {
	defer s.writes.Add(-1)
	if s.writes.Add(1) > 1 {
		w.Header().Set("Retry-After", "1")
		cloudtest.Answer(w, http.StatusTooManyRequests, map[string]any{"error_summary": "too_many_write_operations/.."})
		return
	}
	do()
}

func (s *server) keep(w http.ResponseWriter, a args, b []byte) {
	if was, there := s.Get(a.Path); there && a.Mode == "add" && string(was) != string(b) {
		no(w, "path/conflict/file", nil)
		return
	}
	if !s.Put(a.Path, b) {
		no(w, "path/insufficient_space", nil)
		return
	}
	cloudtest.Answer(w, 200, map[string]any{"size": len(b)})
}

func (s *server) list(w http.ResponseWriter, folder string, deep bool, from int) {
	out := []map[string]any{}
	all := s.List(folder, deep)
	for _, e := range all[min(from, len(all)):min(from+page, len(all))] {
		tag := "file"
		if e.Dir {
			tag = "folder"
		}
		out = append(out, map[string]any{".tag": tag, "name": path.Base(e.Path), "path_lower": "/" + strings.ToLower(e.Path), "size": e.Size})
	}
	cloudtest.Answer(w, 200, map[string]any{
		"entries": out, "has_more": from+page < len(all), "cursor": strconv.Itoa(from+page) + "|" + strconv.FormatBool(deep) + "|" + folder,
	})
}

func (s *server) session(w http.ResponseWriter, what string, a args, b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if what == "files/upload_session/start" {
		s.n++
		id := "session" + strconv.Itoa(s.n)
		s.open[id] = []byte{}
		cloudtest.Answer(w, 200, map[string]string{"session_id": id})
		return
	}
	c, _ := a.Cursor.(map[string]any)
	id, _ := c["session_id"].(string)
	at, _ := c["offset"].(float64)
	has, ok := s.open[id]
	if !ok {
		no(w, "lookup_failed/not_found", nil)
		return
	}
	if int(at) != len(has) {
		no(w, "lookup_failed/incorrect_offset", map[string]any{".tag": "lookup_failed", "lookup_failed": map[string]any{".tag": "incorrect_offset", "correct_offset": len(has)}})
		return
	}
	switch what {
	case "files/upload_session/append_v2":
		s.open[id] = append(has, b...)
		cloudtest.Answer(w, 200, nil)
	case "files/upload_session/finish":
		s.change(w, func() {
			delete(s.open, id)
			s.keep(w, *a.Commit, append(has, b...))
		})
	}
}
