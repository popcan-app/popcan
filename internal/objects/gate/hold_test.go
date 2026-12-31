package gate_test

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/gate"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
)

// blind is a table that can stop to know anything.
type blind struct {
	*objectstest.World
	off atomic.Bool
}

func (b *blind) Bucket(name string) (objects.Bucket, bool) {
	if b.off.Load() {
		return objects.Bucket{}, false
	}
	return b.World.Bucket(name)
}

func faked(t *testing.T) (objects.Gate, *blind, *objectstest.Store, *objectstest.Store) {
	t.Helper()
	w := &blind{World: objectstest.NewWorld()}
	a := w.Add(objects.Storage{ID: "sto_a", Can: allYes}, "files")
	b := w.Add(objects.Storage{ID: "sto_b", Can: allYes}, "new")
	w.Set(objects.Bucket{Name: "files", At: objects.Side{Storage: "sto_a", Bucket: "files", Gen: 1}})
	return gate.New(gate.Options{Table: w, Storages: w, Clients: w}), w, a, b
}

func write(ctx context.Context, g objects.Gate, key, text string) error {
	_, err := g.Inside().Put(ctx, "files", key, strings.NewReader(text), int64(len(text)), objects.Object{}, objects.Condition{})
	return err
}

func over(w *blind) func(context.Context) error {
	return func(ctx context.Context) error {
		b, _ := w.World.Bucket("files")
		return w.Switch(ctx, "files", b.At, objects.Side{Storage: "sto_b", Bucket: "new"}, func(*sql.Tx) error { return nil })
	}
}

func TestAHeldWriteGoesWhereTheBucketIsAfterwards(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, w, a, b := faked(t)
		must(t, write(t.Context(), g, "before", "1"))
		h, err := g.Hold(t.Context(), "files", 20*time.Second)
		must(t, err)
		_, err = g.Hold(t.Context(), "files", time.Second)
		want(t, err, objects.ErrState)
		done := make(chan error, 1)
		go func() { done <- write(t.Context(), g, "held", "2") }()
		time.Sleep(19 * time.Second)
		if text(t, g.Inside(), "files", "before") != "1" {
			t.Fatal("reads wait")
		}
		must(t, h.Switch(t.Context(), over(w)))
		must(t, <-done)
		if a.Files("files")["held"] != "" || b.Files("new")["held"] != "2" {
			t.Fatal(a.Files("files"), b.Files("new"))
		}
		want(t, h.Switch(t.Context(), over(w)), objects.ErrState)
		h.Release()
		must(t, write(t.Context(), g, "after", "3"))
	})
}

func TestAHoldEndsByNoClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, _, a, _ := faked(t)
		h, err := g.Hold(t.Context(), "files", time.Second)
		must(t, err)
		for range 20 {
			began := time.Now()
			want(t, write(t.Context(), g, "x", "1"), objects.ErrSlow)
			if waited := time.Since(began); waited != time.Second {
				t.Fatal("waited", waited)
			}
		}
		if len(a.Files("files")) != 0 {
			t.Fatal("a write went through")
		}
		h.Release()
		h.Release()
		must(t, write(t.Context(), g, "x", "1"))
	})
}

type slowly struct {
	io.Reader
	until chan struct{}
}

func (s slowly) Read(p []byte) (int, error) {
	<-s.until
	return s.Reader.Read(p)
}

func TestNoHoldWhileAWriteRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, _, a, _ := faked(t)
		until, done := make(chan struct{}), make(chan error, 1)
		ctx, stop := context.WithCancel(t.Context())
		go func() {
			_, err := g.Inside().Put(ctx, "files", "x", slowly{strings.NewReader("1"), until}, 1, objects.Object{}, objects.Condition{})
			done <- err
		}()
		synctest.Wait()
		_, err := g.Hold(t.Context(), "files", time.Minute)
		want(t, err, objects.ErrSlow)
		must(t, write(t.Context(), g, "y", "1"))
		stop()
		want(t, <-done, objects.ErrUnclear)
		if n, _ := g.Busy("files"); n != 1 {
			t.Fatal("a write nobody waits for does not count:", n)
		}
		_, err = g.Hold(t.Context(), "files", time.Second)
		want(t, err, objects.ErrSlow)
		close(until)
		h, err := g.Hold(t.Context(), "files", time.Second)
		must(t, err)
		h.Release()
		if len(a.Files("files")) != 1 {
			t.Fatal(a.Files("files"))
		}
	})
}

func TestWritesStayRefusedWhileNobodyKnowsWhatCommitDid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, w, a, b := faked(t)
		h, err := g.Hold(t.Context(), "files", 5*time.Second)
		must(t, err)
		early := make(chan error, 1)
		go func() { early <- write(t.Context(), g, "early", "1") }()
		lost := errors.New("nobody knows")
		want(t, h.Switch(t.Context(), func(ctx context.Context) error {
			must(t, over(w)(ctx))
			w.off.Store(true)
			return lost
		}), lost)
		if err := <-early; !errors.Is(err, objects.ErrSlow) {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		if err := write(t.Context(), g, "x", "1"); err == nil {
			t.Fatal("a write went through")
		}
		w.off.Store(false)
		must(t, write(t.Context(), g, "x", "1"))
		if len(a.Files("files")) != 0 || b.Files("new")["x"] != "1" {
			t.Fatal(a.Files("files"), b.Files("new"))
		}

		h, err = g.Hold(t.Context(), "files", time.Second)
		must(t, err)
		want(t, h.Switch(t.Context(), func(context.Context) error { return objects.ErrChanged }), objects.ErrChanged)
		must(t, write(t.Context(), g, "x", "2"))
	})
}

type journal struct {
	mu    sync.Mutex
	open  map[string]int
	lines []string
	dirty map[string]bool
}

func (j *journal) Begin(key string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.lines = append(j.lines, "begin "+key)
	j.open[key]++
	j.dirty[key] = true
}

func (j *journal) End(key string, clear bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.lines = append(j.lines, fmt.Sprintf("end %s %t", key, clear))
	j.open[key]--
	j.dirty[key] = true
}

func newJournal() *journal { return &journal{open: map[string]int{}, dirty: map[string]bool{}} }

func TestWatchHearsEveryChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, w, a, _ := faked(t)
		b, _ := w.Bucket("files")
		b.Moving = true
		w.Set(b)
		want(t, write(t.Context(), g, "x", "1"), objects.ErrClosed)
		b.Moving = false
		w.Set(b)
		until := make(chan struct{})
		go func() {
			_, _ = g.Inside().Put(t.Context(), "files", "runs", slowly{strings.NewReader("1"), until}, 1, objects.Object{}, objects.Condition{})
		}()
		synctest.Wait()
		j := newJournal()
		stop := g.Watch("files", j)
		b.Moving = true
		w.Set(b)
		must(t, write(t.Context(), g, "x", "1"))
		close(until)
		synctest.Wait()
		_, err := g.Inside().Delete(t.Context(), "files", []string{"x", "never"})
		must(t, err)
		a.Fault(func(f *objectstest.Faults) { f.Late = true })
		want(t, write(t.Context(), g, "late", "1"), objects.ErrUnclear)
		a.Fault(func(f *objectstest.Faults) { f.Late = false })
		u, err := g.Inside().Upload(t.Context(), "files", "big", objects.Object{})
		must(t, err)
		p, err := g.Inside().PutPart(t.Context(), u, 1, strings.NewReader("p"), 1)
		must(t, err)
		_, err = g.Inside().Complete(t.Context(), u, []objects.Part{p}, objects.Condition{})
		must(t, err)
		stop()
		want(t, write(t.Context(), g, "x", "1"), objects.ErrClosed)
		is := []string{
			"begin runs", "begin x", "end x true", "end runs true", "begin x", "begin never", "end x true", "end never true",
			"begin late", "end late false", "begin big", "end big true",
		}
		if !slices.Equal(j.lines, is) {
			t.Fatal(strings.Join(j.lines, "\n"))
		}
	})
}

func TestRoomLimits(t *testing.T) {
	g, w, a, _ := faked(t)
	must(t, write(t.Context(), g, "x", "1"))
	b, _ := w.Bucket("files")
	b.Full = true
	w.Set(b)
	want(t, write(t.Context(), g, "y", "1"), objects.ErrFull)
	_, err := g.Inside().Delete(t.Context(), "files", []string{"x"})
	must(t, err)
	b.Full, b.Closed = false, objects.ClosedGone
	w.Set(b)
	want(t, write(t.Context(), g, "y", "1"), objects.ErrClosed)
	_, err = g.Inside().Head(t.Context(), "files", "x")
	want(t, err, objects.ErrClosed)
	want(t, write(t.Context(), g, "a/../b", "1"), objects.ErrInvalid)
	want(t, write(t.Context(), g, objects.Mark+"1", "1"), objects.ErrInvalid)
	if len(a.Files("files")) != 0 {
		t.Fatal(a.Files("files"))
	}
}

// piped is a storage behind a pipe, so that time can be made up.
type piped struct{ h http.Handler }

func (p piped) Dial(context.Context, string) (net.Conn, error) {
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		in := bufio.NewReader(b)
		r, err := http.ReadRequest(in)
		if err != nil {
			return
		}
		out := httptest.NewRecorder()
		p.h.ServeHTTP(out, r)
		res := out.Result()
		res.Close, res.ContentLength = true, int64(out.Body.Len())
		_ = res.Write(b)
	}()
	return a, nil
}

func TestALongCompleteKeepsTheAppWaiting(t *testing.T) {
	for _, good := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			w := objectstest.NewWorld()
			w.Add(objects.Storage{ID: "sto_a", AccessKey: "k", Can: allYes})
			w.Set(objects.Bucket{Name: "files", At: objects.Side{Storage: "sto_a", Bucket: "real", Gen: 1}})
			g := gate.New(gate.Options{Table: w, Storages: w, Clients: w, Dialer: piped{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("ETag", `"old"`)
				if r.Method == http.MethodHead {
					if good {
						w.Header().Set("ETag", `"new-1"`)
					}
					return
				}
				time.Sleep(95 * time.Second)
				_, _ = io.WriteString(w, "<CompleteMultipartUploadResult><ETag>new-1</ETag></CompleteMultipartUploadResult>")
			})}})
			k, err := w.Give(t.Context(), objects.Key{ID: "PCa", Secret: objects.NewSecret("s"), Kind: objects.KeyApp, App: "a", Rights: all("files")})
			must(t, err)
			c := call{method: "POST", path: "/files/big", query: "uploadId=1.7", body: []byte("<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>x</ETag></Part></CompleteMultipartUpload>")}
			r, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(c.bytes(k, host))))
			must(t, err)
			out := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { g.Serve(objects.From{App: "a", Hosts: []string{host}}, out, r); close(done) }()
			time.Sleep(50 * time.Second)
			if _, err := g.Hold(t.Context(), "files", 20*time.Second); !errors.Is(err, objects.ErrSlow) {
				t.Error("held while a complete runs:", err)
			}
			<-done
			body := out.Body.String()
			if out.Code != http.StatusOK || strings.Count(body, " ") < 9 || strings.Contains(body, "<ETag>&#34;new-1") != good || strings.Contains(body, "<Error>") == good {
				t.Error(out.Code, body)
			}
			if !strings.HasPrefix(body, "<?xml") {
				t.Error("it begins with", body[:20])
			}
		})
	}
}

// TestSwitchingUnderLoadLosesNothing moves a bucket to and fro as a move does, while many write to it.
func TestSwitchingUnderLoadLosesNothing(t *testing.T) {
	t.Parallel()
	long, workers := 3*time.Second, 16
	if x, err := time.ParseDuration(os.Getenv("OBJECTS_LOAD")); err == nil {
		long, workers = x, 48
	}
	addressA, _ := versity(t)
	addressB, _ := versity(t)
	l := newLand(t)
	l.add("sto_a", addressA, allYes)
	b := l.add("sto_b", addressB, allYes)
	l.bucket(t, "files", "sto_a")
	must(t, b.MakeBucket(t.Context(), "real-files"))
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: workers}}

	stop, slow, done := make(chan struct{}), atomic.Int64{}, atomic.Int64{}
	is := make([]map[string]string, workers)
	var wg sync.WaitGroup
	for n := range workers {
		is[n] = map[string]string{}
		wg.Go(func() {
			rng := rand.New(rand.NewPCG(1, uint64(n)))
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				key, body := fmt.Sprintf("w%d/%d", n, rng.IntN(12)), fmt.Sprintf("%d of %d %s", i, n, strings.Repeat("x", rng.IntN(9000)))
				var err error
				kind := rng.IntN(10)
				for {
					switch {
					case kind < 6:
						err = ask(client, at, k, call{method: "PUT", path: "/files/" + key, body: []byte(body)})
					case kind < 8:
						err, body = ask(client, at, k, call{method: "DELETE", path: "/files/" + key}), ""
					case kind < 9:
						_, err = l.gate.Inside().Put(t.Context(), "files", key, strings.NewReader(body), int64(len(body)), objects.Object{}, objects.Condition{})
					default:
						err = parts(t.Context(), l.gate.Inside(), key, body)
					}
					if err == nil {
						break
					}
					if !errors.Is(err, objects.ErrSlow) && !errors.Is(err, objects.ErrNotFound) {
						t.Errorf("kind %d: %v", kind, err)
						return
					}
					slow.Add(1)
				}
				done.Add(1)
				if is[n][key] = body; body == "" {
					delete(is[n], key)
				}
			}
		})
	}
	sides, switches, end := []string{"sto_b", "sto_a"}, 0, time.Now().Add(long)
	longest := time.Duration(0)
	for time.Now().Before(end) || switches < 2 && time.Now().Before(end.Add(time.Minute)) {
		from, _ := l.Bucket("files")
		held, ok := carry(t, l, l.calls[from.At.Storage], l.calls[sides[0]])
		if ok {
			must(t, l.switchTo(t.Context(), "files", sides[0], held.Held))
			longest = max(longest, time.Since(held.since))
			sides[0], sides[1] = sides[1], sides[0]
			switches++
		}
	}
	close(stop)
	wg.Wait()
	whole := map[string]string{}
	for _, m := range is {
		maps.Copy(whole, m)
	}
	next, seen := "", 0
	for {
		p, err := l.gate.Inside().List(t.Context(), "files", "", "", next, 0)
		must(t, err)
		for _, o := range p.Objects {
			seen++
			if got := text(t, l.gate.Inside(), "files", o.Key); got != whole[o.Key] {
				t.Errorf("%s is %.20q and has to be %.20q", o.Key, got, whole[o.Key])
			}
		}
		if next = p.Next; next == "" {
			break
		}
	}
	if seen != len(whole) || switches < 2 {
		t.Fatalf("%d files of %d, %d switches", seen, len(whole), switches)
	}
	t.Logf("%d writes, %d switches, %d tries again, writes held for %s at most", done.Load(), switches, slow.Load(), longest)
}

func parts(ctx context.Context, c objects.Client, key, body string) error {
	u, err := c.Upload(ctx, "files", key, objects.Object{})
	if err != nil {
		return err
	}
	p, err := c.PutPart(ctx, u, 1, strings.NewReader(body), int64(len(body)))
	if err != nil {
		return err
	}
	_, err = c.Complete(ctx, u, []objects.Part{p}, objects.Condition{})
	return err
}

func ask(client *http.Client, at string, k objects.Key, c call) error {
	raw, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(c.bytes(k, at))))
	if err != nil {
		return err
	}
	body, err := io.ReadAll(raw.Body)
	if err != nil {
		return err
	}
	r, err := http.NewRequest(raw.Method, "http://"+at+raw.RequestURI, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header = raw.Header
	r.Header.Del("Connection")
	res, err := client.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	said, _ := io.ReadAll(res.Body)
	switch {
	case res.StatusCode == http.StatusServiceUnavailable:
		return objects.ErrSlow
	case res.StatusCode/100 != 2:
		return fmt.Errorf("%d %s", res.StatusCode, said)
	}
	return nil
}

type holding struct {
	objects.Held
	since time.Time
}

// carry makes the other side equal and gives the hold it is equal under. The other side begins empty.
func carry(t *testing.T, l *land, from, to objects.Client) (holding, bool) {
	t.Helper()
	ctx := t.Context()
	for {
		p, err := to.List(ctx, "real-files", "", "", "", 0)
		must(t, err)
		if len(p.Objects) == 0 {
			break
		}
		keys := []string{}
		for _, o := range p.Objects {
			keys = append(keys, o.Key)
		}
		_, err = to.Delete(ctx, "real-files", keys)
		must(t, err)
	}
	j := newJournal()
	defer l.gate.Watch("files", j)()
	next := ""
	for {
		p, err := from.List(ctx, "real-files", "", "", next, 0)
		must(t, err)
		for _, o := range p.Objects {
			one(t, from, to, o.Key)
		}
		if next = p.Next; next == "" {
			break
		}
	}
	rest := func() {
		var wg sync.WaitGroup
		few := make(chan struct{}, 16)
		j.mu.Lock()
		keys := []string{}
		for k := range j.dirty {
			if j.open[k] == 0 {
				keys = append(keys, k)
				delete(j.dirty, k)
			}
		}
		j.mu.Unlock()
		for _, k := range keys {
			few <- struct{}{}
			wg.Go(func() { defer func() { <-few }(); one(t, from, to, k) })
		}
		wg.Wait()
	}
	rest()
	rest()
	began := time.Now()
	h, err := l.gate.Hold(ctx, "files", 10*time.Second)
	if errors.Is(err, objects.ErrSlow) {
		return holding{}, false
	}
	must(t, err)
	rest()
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.dirty) != 0 {
		t.Error("a write runs under a hold")
	}
	return holding{h, began}, true
}

func one(t *testing.T, from, to objects.Client, key string) {
	t.Helper()
	f, o, err := from.Get(t.Context(), "real-files", key, objects.Range{})
	if errors.Is(err, objects.ErrNotFound) {
		_, err = to.Delete(t.Context(), "real-files", []string{key})
		must(t, err)
		return
	}
	must(t, err)
	defer f.Close()
	_, err = to.Put(t.Context(), "real-files", key, f, o.Size, o, objects.Condition{})
	must(t, err)
}
