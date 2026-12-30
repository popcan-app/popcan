package rest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

// shelf keeps objects in memory and answers fail instead when it is set.
type shelf struct {
	mu   sync.Mutex
	has  map[string][]byte
	fail error
}

func (s *shelf) set(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = err
}

func (s *shelf) get(name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.has[name]
	if s.fail == nil && !ok {
		return nil, engine.ErrNotFound
	}
	return b, s.fail
}

func (s *shelf) List(_ context.Context, folder string) ([]File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []File
	for name, b := range s.has {
		if strings.HasPrefix(name, folder+"/") {
			out = append(out, File{name, int64(len(b))})
		}
	}
	return out, s.fail
}

func (s *shelf) Stat(_ context.Context, name string) (File, error) {
	b, err := s.get(name)
	return File{name, int64(len(b))}, err
}

func (s *shelf) Open(_ context.Context, name string, offset, length int64) (io.ReadCloser, error) {
	b, err := s.get(name)
	if err != nil {
		return nil, err
	}
	if b = b[offset:]; length > 0 {
		b = b[:min(length, int64(len(b)))]
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (s *shelf) Put(_ context.Context, name string, size int64, from io.Reader) error {
	b, err := io.ReadAll(from)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	if err != nil {
		return err
	}
	if int64(len(b)) != size {
		return errors.New("another size")
	}
	s.has[name] = b
	return nil
}

func (s *shelf) Remove(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.has, name)
	return s.fail
}

type rig struct {
	t *testing.T
	*shelf
	run *Run
	c   *http.Client
}

func rigged(t *testing.T, now func() time.Time) *rig {
	t.Helper()
	d := New(now)
	t.Cleanup(d.Close)
	s := &shelf{has: map[string][]byte{}}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return d.Dial(ctx) }}
	t.Cleanup(tr.CloseIdleConnections)
	return &rig{t, s, d.Open(s), &http.Client{Transport: tr}}
}

func (r *rig) ask(method, at string, body []byte, head ...string) (int, []byte) {
	r.t.Helper()
	q, err := http.NewRequestWithContext(r.t.Context(), method, strings.TrimPrefix(r.run.URL(), "rest:")+at, bytes.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	for i := 0; i < len(head); i += 2 {
		q.Header.Set(head[i], head[i+1])
	}
	res, err := r.c.Do(q)
	if err != nil {
		return 0, nil
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, b
	}
	return res.StatusCode, b
}

func id(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestObjectsGoInAndOut(t *testing.T) {
	t.Parallel()
	r := rigged(t, time.Now)
	b := bytes.Repeat([]byte("words"), 40_000)
	name := id(b)
	for _, c := range []struct {
		method, at string
		body       []byte
		code       int
	}{
		{"POST", "?create=true", nil, 200},
		{"HEAD", "config", nil, 404},
		{"POST", "config", []byte("c"), 200},
		{"POST", "config", []byte("d"), 403},
		{"POST", "data/" + name, b, 200},
		{"POST", "data/" + id([]byte("x")), b, 400},
		{"POST", "data/" + name[:63], b, 404},
		{"POST", "keys/" + id(make([]byte, maxLock+1)), make([]byte, maxLock+1), 413},
		{"GET", "data/../config", nil, 404},
		{"GET", "other/" + name, nil, 404},
		{"PUT", "data/" + name, b, 405},
		{"GET", "", nil, 404},
	} {
		if code, _ := r.ask(c.method, c.at, c.body); code != c.code {
			t.Errorf("%s %.20s: %d, want %d", c.method, c.at, code, c.code)
		}
	}
	if len(r.has) != 2 || !bytes.Equal(r.has[Path("data", name)], b) {
		t.Fatalf("%d objects", len(r.has))
	}
	if code, got := r.ask("GET", "data/"+name, nil); code != 200 || !bytes.Equal(got, b) {
		t.Error(code, len(got))
	}
	for part, want := range map[string]string{"bytes=0-4": "words", "bytes=199997-": "rds"} {
		if code, got := r.ask("GET", "data/"+name, nil, "Range", part); code != 206 || string(got) != want {
			t.Error(part, code, string(got))
		}
	}
	if code, _ := r.ask("GET", "data/"+name, nil, "Range", "bytes=199997-200100"); code != 0 {
		t.Error("an answer that is too short looks whole", code)
	}
	r.has["data/zz/no"] = nil
	r.has["data/00/"+name] = b
	if code, got := r.ask("GET", "data/", nil); code != 200 || string(got) != `[{"name":"`+name+`","size":200000}]`+"\n" {
		t.Error(code, string(got))
	}
	if code, _ := r.ask("DELETE", "data/"+name, nil); code != 200 || r.has[Path("data", name)] != nil {
		t.Error(code)
	}
}

func TestTheFirstCauseIsKept(t *testing.T) {
	t.Parallel()
	for err, code := range map[error]int{
		engine.ErrSignedOut: 401, engine.ErrRefused: 403, engine.ErrNoSpace: 507, engine.ErrLimited: 503, engine.ErrPlaceGone: 503,
	} {
		r := rigged(t, time.Now)
		if r.ask("GET", "locks/", nil); r.run.Why() != nil {
			t.Fatal(r.run.Why())
		}
		r.set(err)
		if got, _ := r.ask("GET", "locks/", nil); got != code || !errors.Is(r.run.Why(), err) {
			t.Errorf("%v answered %d and kept %v", err, got, r.run.Why())
		}
		r.set(nil)
		r.ask("GET", "locks/", nil)
		if kept := r.run.Why() != nil; kept != lasting(err) {
			t.Errorf("after %v something else went well: %v", err, r.run.Why())
		}
	}
	r := rigged(t, time.Now)
	r.set(errors.New("words of a cloud"))
	if r.ask("GET", "locks/", nil); !errors.Is(r.run.Why(), engine.ErrPlaceGone) || strings.Contains(r.run.Why().Error(), "words") {
		t.Error(r.run.Why())
	}
	r.set(nil)
	r.ask("GET", "locks/", nil)
	if r.ask("HEAD", "config", nil); r.run.Why() != nil {
		t.Error("what is not there is no failure", r.run.Why())
	}
}

func TestARunEndsByItself(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	at := time.Now()
	r := rigged(t, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return at
	})
	later := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		at = at.Add(d)
	}
	for range 3 {
		later(stays - time.Minute)
		if code, _ := r.ask("GET", "locks/", nil); code != 200 {
			t.Fatal(code)
		}
	}
	later(stays + time.Minute)
	if code, _ := r.ask("GET", "locks/", nil); code != 403 {
		t.Fatal(code)
	}
	r.run.d.Open(r.shelf)
	if n := len(r.run.d.runs); n != 1 {
		t.Errorf("%d runs are kept", n)
	}
}

func TestWhatIsCutIsNoObject(t *testing.T) {
	t.Parallel()
	r := rigged(t, time.Now)
	c, err := r.run.d.Dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	b := bytes.Repeat([]byte("words"), 1000)
	at := strings.TrimPrefix(r.run.URL(), "rest:http://"+Host+":8000")
	if _, err := io.WriteString(c, "POST "+at+"data/"+id(b)+" HTTP/1.1\r\nHost: x\r\nContent-Length: 5000\r\n\r\n"+string(b[:4999])); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	r.run.d.Close()
	if len(r.has) != 0 {
		t.Error("it was kept")
	}
}

func FuzzPart(f *testing.F) {
	for _, s := range []string{"", "bytes=0-1", "bytes=5-", "bytes=-5", "bytes=9-1", "bytes=9223372036854775807-"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if from, length, ok := part(s); ok && (from < 0 || length < 0 || length > maxPack) {
			t.Fatal(from, length)
		}
	})
}
