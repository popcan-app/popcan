// Package onedrivetest is a small OneDrive.
package onedrivetest

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
)

const (
	Account = "drive-of-owner"
	Name    = "Owner"
	login   = "login.microsoftonline.com"
	graph   = "graph.microsoft.com"
	files   = "my.microsoftpersonalcontent.com"
	top     = "/v1.0/me/drive"
	app     = top + "/special/approot"
	page    = 5
)

type upload struct {
	to   string
	b    []byte
	size int64
}

type server struct {
	*cloudtest.World
	mu   sync.Mutex
	n    int
	open map[string]*upload
}

func New(t testing.TB) *cloudtest.World {
	s := &server{open: map[string]*upload{}}
	s.World = &cloudtest.World{Auth: cloudtest.Auth{Code: "ABCD1234", Rotates: true}, Hosts: []string{login, graph, files}}
	return cloudtest.New(t, s.World, s)
}

func no(w http.ResponseWriter, status int, code string) {
	cloudtest.Answer(w, status, map[string]any{"error": map[string]string{"code": code}})
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Host {
	case login:
		if strings.HasSuffix(r.URL.Path, "/devicecode") {
			s.Auth.Device(w, r, "verification_uri", "https://microsoft.com/devicelogin")
			return
		}
		s.Auth.Token(w, r, nil)
		return
	case files:
		s.outside(w, r)
		return
	}
	if !s.Auth.Good(r) {
		no(w, http.StatusUnauthorized, "InvalidAuthenticationToken")
		return
	}
	switch r.URL.Path {
	case top:
		cloudtest.Answer(w, 200, map[string]any{
			"owner": map[string]any{"user": map[string]string{"displayName": Name}}, "quota": map[string]int64{"used": s.Used(), "total": s.Total},
		})
		return
	case app:
		cloudtest.Answer(w, 200, map[string]any{"name": "Popcan", "folder": map[string]int{"childCount": 1}, "parentReference": map[string]string{"driveId": Account}})
		return
	}
	at, what := strings.TrimPrefix(r.URL.Path, app), ""
	if p, ok := strings.CutPrefix(at, ":"); ok {
		at, what, _ = strings.Cut(p, ":")
	} else {
		at, what = "", at
	}
	b, file := s.Get(at)
	switch {
	case what == "/children":
		s.list(w, r, at)
	case what == "/content" && r.Method == http.MethodGet && file:
		w.Header().Set("Location", "https://"+files+"/get?at="+url.QueryEscape(at))
		w.WriteHeader(http.StatusFound)
	case what == "/content" && r.Method == http.MethodPut:
		s.keep(w, at, cloudtest.Body(r), r.URL.Query().Get("@microsoft.graph.conflictBehavior") == "fail")
	case what == "/createUploadSession":
		var in struct {
			Item map[string]string `json:"item"`
		}
		if json.Unmarshal(cloudtest.Body(r), &in) != nil || in.Item["@microsoft.graph.conflictBehavior"] != "fail" {
			no(w, 400, "invalidRequest")
			return
		}
		if file {
			no(w, http.StatusConflict, "nameAlreadyExists")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.n++
		id := strconv.Itoa(s.n)
		s.open[id] = &upload{to: at}
		cloudtest.Answer(w, 200, map[string]any{"uploadUrl": "https://" + files + "/put/" + id, "nextExpectedRanges": []string{"0-"}})
	case what == "" && r.Method == http.MethodDelete:
		if !s.Delete(at) {
			no(w, 404, "itemNotFound")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case what == "" && file:
		cloudtest.Answer(w, 200, map[string]any{"name": path.Base(at), "size": len(b), "file": map[string]any{}})
	case what == "" && s.IsFolder(at):
		cloudtest.Answer(w, 200, map[string]any{"name": path.Base(at), "folder": map[string]any{"childCount": 1}})
	default:
		no(w, 404, "itemNotFound")
	}
}

func (s *server) keep(w http.ResponseWriter, at string, b []byte, fail bool) {
	if _, there := s.Get(at); there && fail {
		no(w, http.StatusConflict, "nameAlreadyExists")
		return
	}
	if !s.Put(at, b) {
		no(w, http.StatusInsufficientStorage, "quotaLimitReached")
		return
	}
	cloudtest.Answer(w, http.StatusCreated, map[string]any{"name": path.Base(at), "size": len(b), "file": map[string]any{}})
}

func (s *server) list(w http.ResponseWriter, r *http.Request, at string) {
	if !s.IsFolder(at) {
		no(w, 404, "itemNotFound")
		return
	}
	out, all := []map[string]any{}, s.List(at, false)
	from, _ := strconv.Atoi(r.URL.Query().Get("$skiptoken"))
	for _, e := range all[min(from, len(all)):min(from+page, len(all))] {
		it := map[string]any{"name": path.Base(e.Path), "size": e.Size, "file": map[string]any{}}
		if e.Dir {
			it = map[string]any{"name": path.Base(e.Path), "folder": map[string]any{"childCount": len(s.List(e.Path, false))}}
		}
		out = append(out, it)
	}
	answer := map[string]any{"value": out}
	if from+page < len(all) {
		answer["@odata.nextLink"] = "https://" + graph + r.URL.EscapedPath() + "?$skiptoken=" + strconv.Itoa(from+page)
	}
	cloudtest.Answer(w, 200, answer)
}

// outside is the host whose addresses are the permission. A token must not come here.
func (s *server) outside(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "" {
		no(w, http.StatusUnauthorized, "tokenWhereNoneBelongs")
		return
	}
	if r.URL.Path == "/get" {
		b, ok := s.Get(r.URL.Query().Get("at"))
		if !ok {
			no(w, 404, "itemNotFound")
			return
		}
		cloudtest.Send(w, r, b)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := path.Base(r.URL.Path)
	u := s.open[id]
	if u == nil {
		no(w, 404, "itemNotFound")
		return
	}
	if from, ok := cloudtest.Begins(r); ok {
		_, total, _ := strings.Cut(r.Header.Get("Content-Range"), "/")
		u.size, _ = strconv.ParseInt(total, 10, 64)
		b := cloudtest.Body(r)
		if from != int64(len(u.b)) {
			no(w, http.StatusRequestedRangeNotSatisfiable, "invalidRange")
			return
		}
		if from+int64(len(b)) < u.size && len(b)%(320<<10) != 0 {
			no(w, 400, "invalidRequest")
			return
		}
		if u.b = append(u.b, b...); int64(len(u.b)) == u.size {
			delete(s.open, id)
			s.keep(w, u.to, u.b, true)
			return
		}
	}
	cloudtest.Answer(w, http.StatusAccepted, map[string]any{"nextExpectedRanges": []string{strconv.Itoa(len(u.b)) + "-"}})
}
