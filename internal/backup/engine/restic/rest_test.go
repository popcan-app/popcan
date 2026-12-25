package restic

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

// store speaks restic's REST protocol from memory. With only, files other than locks can be added and never changed.
type store struct {
	mu    sync.Mutex
	files map[string][]byte
	only  bool
	shut  bool
	// last is a key that every list names at its end.
	last string
}

const listed = "application/vnd.x.restic.rest.v2"

func (s *store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shut {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	name, folder := path.Clean(r.URL.Path), strings.HasSuffix(r.URL.Path, "/")
	b, ok := s.files[name]
	switch {
	case r.Method == http.MethodPost && folder:
	case r.Method == http.MethodPost:
		b, err := io.ReadAll(r.Body)
		if err != nil || s.only && ok {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		s.files[name] = b
	case r.Method == http.MethodDelete:
		if s.only && !strings.Contains(name, "/locks/") {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		delete(s.files, name)
	case folder:
		type file struct {
			Name string `json:"name"`
			Size int    `json:"size"`
		}
		list := []file{}
		for at, b := range s.files {
			if path.Dir(at) == name {
				list = append(list, file{path.Base(at), len(b)})
			}
		}
		slices.SortFunc(list, func(a, b file) int {
			if a.Name == s.last || b.Name == s.last {
				return cmp.Compare(strconv.FormatBool(a.Name == s.last), strconv.FormatBool(b.Name == s.last))
			}
			return cmp.Compare(a.Name, b.Name)
		})
		w.Header().Set("Content-Type", listed)
		_ = json.NewEncoder(w).Encode(list)
	case !ok:
		http.NotFound(w, r)
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	}
}

func served(t *testing.T) (*store, engine.Area) {
	t.Helper()
	s := &store{files: map[string][]byte{}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	at, err := url.Parse(srv.URL)
	must(t, err)
	port, err := strconv.Atoi(at.Port())
	must(t, err)
	return s, engine.Area{Name: "far", Key: engine.NewSecret("key of all"), Reach: engine.Reach{
		URL: "rest:" + srv.URL + "/a/", Ends: []engine.End{{Host: at.Hostname(), Port: port}},
	}}
}

func TestAPlaceThatKeepsEverything(t *testing.T) {
	t.Parallel()
	_, f := trial(t)
	e, ctx := f.Engine, t.Context()
	s, a := served(t)
	must(t, e.Init(ctx, a, nil))
	all, err := e.Keys(ctx, a)
	must(t, err)
	a.Hint = all[0].ID
	s.mu.Lock()
	s.only, s.last = true, a.Hint
	s.mu.Unlock()

	src := random(t, 3, 100<<10)
	one, err := e.Backup(ctx, a, engine.Source{Folder: src}, nil, nil)
	must(t, err)
	_, err = e.Check(ctx, a, 1, 1)
	must(t, err)
	want(t, e.Forget(ctx, a, []string{one.ID}), engine.ErrRefused)
	theirs, err := e.AddKey(ctx, a, engine.NewSecret("key of a helper"), "helper")
	must(t, err)
	want(t, e.RemoveKey(ctx, a, theirs), engine.ErrRefused)

	s.mu.Lock()
	var key map[string]any
	err = json.Unmarshal(s.files["/a/keys/"+theirs], &key)
	key["N"] = 1024
	for i := range 60 {
		key["username"] = "helper " + strconv.Itoa(i)
		b, _ := json.Marshal(key)
		sum := sha256.Sum256(b)
		s.files["/a/keys/"+hex.EncodeToString(sum[:])] = b
	}
	s.mu.Unlock()
	must(t, err)
	got, err := e.List(ctx, a)
	must(t, err)
	if len(got) != 1 || got[0].ID != one.ID {
		t.Fatalf("%+v", got)
	}
	must(t, e.Restore(ctx, a, one.ID, "", engine.Target{Folder: t.TempDir()}, nil))
	if all, err = e.Keys(ctx, a); err != nil || len(all) != 62 {
		t.Fatal(len(all), err)
	}
	a.Hint = ""
	_, err = e.List(ctx, a)
	want(t, err, engine.ErrKey)
}

func TestCopiesGoToAPlaceAndComeBack(t *testing.T) {
	t.Parallel()
	_, f := trial(t)
	e, ctx := f.Engine, t.Context()
	_, far := served(t)
	near, back := f.Area("near"), f.Area("back")
	must(t, e.Init(ctx, near, nil))
	must(t, e.Init(ctx, far, &near))
	must(t, e.Init(ctx, back, &far))
	src := random(t, 3, 100<<10)
	s, err := e.Backup(ctx, near, engine.Source{Folder: src}, []string{"why:test"}, nil)
	must(t, err)
	must(t, e.Copy(ctx, near, far, []string{s.ID}))
	there, err := e.List(ctx, far)
	must(t, err)
	must(t, e.Copy(ctx, far, back, []string{there[0].ID}))
	got, err := e.List(ctx, back)
	must(t, err)
	if len(got) != 1 || !got[0].At.Equal(s.At) || !slices.Equal(got[0].Tags, s.Tags) {
		t.Fatalf("%+v, want %+v", got, s)
	}
	to := t.TempDir()
	must(t, e.Restore(ctx, back, got[0].ID, "", engine.Target{Folder: to}, nil))
	alike(t, src, to)
}

func TestAPlaceThatIsAway(t *testing.T) {
	t.Parallel()
	l, _ := trial(t)
	e := New(l)
	s, a := served(t)
	s.shut = true
	_, err := e.List(t.Context(), a)
	want(t, err, engine.ErrRefused)
	e.look = 2 * time.Second
	a.Reach.URL, a.Reach.Ends = "rest:http://127.0.0.1:1/a/", []engine.End{{Host: "127.0.0.1", Port: 1}}
	_, err = e.List(t.Context(), a)
	want(t, err, engine.ErrPlaceGone)
	a.Reach.URL = "sftp:me@nas.example:/a"
	for say, is := range map[string]error{engine.HostKeyChanged: engine.ErrHostKey, "no route": engine.ErrPlaceGone} {
		a.Reach.Options = []engine.Word{engine.Text("sftp.command=sh -c 'echo " + say + " >&2; sleep 1; exit 1'")}
		_, err = e.List(t.Context(), a)
		want(t, err, is)
	}
}
