// Package cloudtest has what the ways to clouds are tested with: accounts in memory with their faults, and the tests all of
// them pass.
package cloudtest

import (
	"context"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// World is the account of one owner at one cloud.
type World struct {
	Auth Auth
	// Hosts are those the cloud has. Any other one fails the test.
	Hosts []string

	t    testing.TB
	at   string
	mu   sync.Mutex
	file map[string][]byte
	dirs map[string]bool
	// Total is the room of the account.
	Total int64
	// fault is asked before each request; true means that it answered.
	fault func(w http.ResponseWriter, r *http.Request) bool
	// after is asked when a request was done; true cuts the answer.
	after func(r *http.Request) bool
	slow  time.Duration
	asked []string
}

// New starts the account behind serve.
func New(t testing.TB, w *World, serve http.Handler) *World {
	t.Helper()
	w.t, w.file, w.dirs = t, map[string][]byte{}, map[string]bool{}
	if w.Total == 0 {
		w.Total = 1 << 40
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		fault, after, slow := w.fault, w.after, w.slow
		w.asked = append(w.asked, r.Method+" "+r.Host+r.URL.Path)
		w.mu.Unlock()
		if slow > 0 {
			time.Sleep(slow)
		}
		if fault != nil && fault(rw, r) {
			return
		}
		if after == nil {
			serve.ServeHTTP(rw, r)
			return
		}
		rec := httptest.NewRecorder()
		serve.ServeHTTP(rec, r)
		if after(r) {
			panic(http.ErrAbortHandler) //nolint:forbidigo // so net/http cuts an answer
		}
		maps.Copy(rw.Header(), rec.Header())
		rw.WriteHeader(rec.Code)
		_, _ = rw.Write(rec.Body.Bytes())
	}))
	t.Cleanup(srv.Close)
	w.at = srv.Listener.Addr().String()
	return w
}

type route struct {
	w    *World
	base http.RoundTripper
}

func (r route) RoundTrip(q *http.Request) (*http.Response, error) {
	if len(r.w.Hosts) > 0 && !slices.Contains(r.w.Hosts, q.URL.Host) || len(r.w.Hosts) > 0 && q.URL.Scheme != "https" {
		r.w.t.Errorf("a request goes to %s", q.URL.Redacted())
	}
	q = q.Clone(q.Context())
	q.Host, q.URL.Scheme = q.URL.Host, "http"
	return r.base.RoundTrip(q)
}

// Client leads every host here and follows no redirect.
func (w *World) Client() *http.Client {
	base := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", w.at)
	}}
	w.t.Cleanup(base.CloseIdleConnections)
	return &http.Client{Transport: route{w, base}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// Fault answers requests in place of the cloud while f says true.
func (w *World) Fault(f func(rw http.ResponseWriter, r *http.Request) bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fault = f
}

// Lose cuts the answers of requests that were done while f says true.
func (w *World) Lose(f func(r *http.Request) bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.after = f
}

func (w *World) Slow(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.slow = d
}

// Asked are the requests since the last call.
func (w *World) Asked() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.asked
	w.asked = nil
	return out
}

func clean(name string) string { return strings.Trim(path.Clean("/"+name), "/") }

func (w *World) Get(name string) ([]byte, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.file[clean(name)]
	return b, ok
}

// Put keeps a file and makes its folders. It is false when the account is full.
func (w *World) Put(name string, b []byte) bool {
	name = clean(name)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.used()+int64(len(b)) > w.Total {
		return false
	}
	w.file[name] = slices.Clone(b)
	w.folder(path.Dir(name))
	return true
}

func (w *World) Folder(name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.folder(clean(name))
}

func (w *World) folder(name string) {
	for ; name != "." && name != "" && name != "/"; name = path.Dir(name) {
		w.dirs[name] = true
	}
}

func (w *World) IsFolder(name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return clean(name) == "" || w.dirs[clean(name)]
}

func (w *World) Delete(name string) bool {
	name = clean(name)
	w.mu.Lock()
	defer w.mu.Unlock()
	_, ok := w.file[name]
	ok = ok || w.dirs[name]
	in := func(at string) bool { return at == name || strings.HasPrefix(at, name+"/") }
	maps.DeleteFunc(w.file, func(at string, _ []byte) bool { return in(at) })
	maps.DeleteFunc(w.dirs, func(at string, _ bool) bool { return in(at) })
	return ok
}

func (w *World) used() int64 {
	n := int64(0)
	for _, b := range w.file {
		n += int64(len(b))
	}
	return n
}

func (w *World) Used() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.used()
}

func (w *World) Fill() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.Total = w.used()
}

func (w *World) Room(n int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.Total = n
}

// Entry is a file or a folder.
type Entry struct {
	Path string
	Dir  bool
	Size int64
}

// List has what lies in a folder, with deep also below it, by name.
func (w *World) List(folder string, deep bool) []Entry {
	folder = clean(folder)
	w.mu.Lock()
	defer w.mu.Unlock()
	in := func(at string) bool {
		if deep {
			return folder == "" || strings.HasPrefix(at, folder+"/")
		}
		return strings.Trim(path.Dir("/"+at), "/") == folder
	}
	var out []Entry
	for at := range w.dirs {
		if in(at) {
			out = append(out, Entry{Path: at, Dir: true})
		}
	}
	for at, b := range w.file {
		if in(at) {
			out = append(out, Entry{Path: at, Size: int64(len(b))})
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// Paths are the names of all files.
func (w *World) Paths() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Sorted(maps.Keys(w.file))
}

func Body(r *http.Request) []byte {
	b, err := io.ReadAll(r.Body)
	if err != nil || r.ContentLength >= 0 && int64(len(b)) != r.ContentLength {
		panic(http.ErrAbortHandler) //nolint:forbidigo // so net/http cuts an answer
	}
	return b
}

// Send answers a file or the part of it that is asked for.
func Send(w http.ResponseWriter, r *http.Request, b []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(b)))
}

// Begins is where the piece of an upload begins; false for one that only asks how far it is.
func Begins(r *http.Request) (int64, bool) {
	from, _, ok := strings.Cut(strings.TrimPrefix(r.Header.Get("Content-Range"), "bytes "), "-")
	n, err := strconv.ParseInt(from, 10, 64)
	return n, ok && err == nil
}
