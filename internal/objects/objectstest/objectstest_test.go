package objectstest_test

import (
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func put(t *testing.T, c objects.Client, bucket, key, text string, cond objects.Condition) (string, error) {
	t.Helper()
	return c.Put(t.Context(), bucket, key, strings.NewReader(text), int64(len(text)), objects.Object{}, cond)
}

func want(t *testing.T, err, is error) {
	t.Helper()
	if !errors.Is(err, is) {
		t.Fatalf("got %v, want %v", err, is)
	}
}

func TestAStoreKeepsConditionsPartsAndPages(t *testing.T) {
	ctx, s := t.Context(), objectstest.NewStore("b")
	tag, err := put(t, s, "b", "a/1", "one", objects.Condition{IfNone: true})
	want(t, err, nil)
	_, err = put(t, s, "b", "a/1", "two", objects.Condition{IfNone: true})
	want(t, err, objects.ErrCondition)
	_, err = put(t, s, "b", "a/1", "two", objects.Condition{IfMatch: tag})
	want(t, err, nil)
	_, err = s.Put(ctx, "b", "a/1", strings.NewReader("sh"), 5, objects.Object{}, objects.Condition{})
	want(t, err, objects.ErrInvalid)
	for _, k := range []string{"a/2", "b", "c/1"} {
		_, err = put(t, s, "b", k, k, objects.Condition{})
		want(t, err, nil)
	}
	seen, next := []string{}, ""
	for {
		p, err := s.List(ctx, "b", "", "/", next, 1)
		want(t, err, nil)
		seen = append(seen, p.Folders...)
		for _, o := range p.Objects {
			seen = append(seen, o.Key)
		}
		if next = p.Next; next == "" {
			break
		}
	}
	if !slices.Equal(seen, []string{"a/", "b", "c/"}) {
		t.Fatalf("seen %v", seen)
	}

	u, err := s.Upload(ctx, "b", "big", objects.Object{Type: "text/plain"})
	want(t, err, nil)
	one, err := s.PutPart(ctx, u, 1, strings.NewReader("abc"), 3)
	want(t, err, nil)
	two, err := s.CopyPart(ctx, u, 2, "b", "a/1", objects.Range{From: 1, Length: 2})
	want(t, err, nil)
	_, err = s.Complete(ctx, u, []objects.Part{two, one}, objects.Condition{})
	want(t, err, objects.ErrInvalid)
	_, err = s.Complete(ctx, u, []objects.Part{one, two}, objects.Condition{})
	want(t, err, nil)
	f, o, err := s.Get(ctx, "b", "big", objects.Range{})
	want(t, err, nil)
	if data, _ := io.ReadAll(f); string(data) != "abcwo" || o.Type != "text/plain" || !strings.HasSuffix(o.ETag, "-2") {
		t.Fatalf("got %q %+v", data, o)
	}
}

func TestFaults(t *testing.T) {
	ctx, s := t.Context(), objectstest.NewStore("b")
	s.Fault(func(f *objectstest.Faults) { f.Late = true })
	_, err := put(t, s, "b", "x", "late", objects.Condition{})
	want(t, err, objects.ErrUnclear)
	if len(s.Files("b")) != 0 {
		t.Fatal("it was not late")
	}
	s.Fault(func(f *objectstest.Faults) { f.Late, f.OldList = false, true })
	s.Settle()
	if s.Files("b")["x"] != "late" {
		t.Fatal("it never came")
	}
	if p, err := s.List(ctx, "b", "", "", "", 0); err != nil || len(p.Objects) != 0 {
		t.Fatalf("the list is not old: %v %v", p, err)
	}
	s.Fault(func(f *objectstest.Faults) { *f = objectstest.Faults{Silent: true} })
	_, err = s.Head(ctx, "b", "x")
	want(t, err, objects.ErrAway)
	_, err = put(t, s, "b", "x", "no", objects.Condition{})
	want(t, err, objects.ErrUnclear)
	s.Fault(func(f *objectstest.Faults) { *f = objectstest.Faults{Slow: make(chan struct{})} })
	u, err := s.Upload(ctx, "b", "slow", objects.Object{})
	want(t, err, nil)
	p, err := s.PutPart(ctx, u, 1, strings.NewReader("s"), 1)
	want(t, err, nil)
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	_, err = s.Complete(short, u, []objects.Part{p}, objects.Condition{})
	want(t, err, objects.ErrUnclear)
	if s.Files("b")["slow"] != "s" {
		t.Fatal("the slow one is not there")
	}
}

type journal struct {
	mu    sync.Mutex
	lines []string
}

func (j *journal) add(s string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.lines = append(j.lines, s)
}
func (j *journal) Begin(key string) { j.add("begin " + key) }
func (j *journal) End(key string, clear bool) {
	if clear {
		j.add("end " + key)
	} else {
		j.add("unclear " + key)
	}
}

func world(t *testing.T) (*objectstest.World, *objectstest.Store, *objectstest.Store) {
	t.Helper()
	w := objectstest.NewWorld()
	a, b := w.Add(objects.Storage{ID: "sto_a", Kind: objects.Own}), w.Add(objects.Storage{ID: "sto_b", Kind: objects.Outside}, "new")
	_, err := w.Make(t.Context(), objects.Bucket{Name: "files", App: "app", At: objects.Side{Storage: "sto_a"}})
	want(t, err, nil)
	return w, a, b
}

func TestAHeldWriteGoesToTheNewSide(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, a, b := world(t)
		g, j := objectstest.NewGate(w), &journal{}
		defer g.Watch("files", j)()
		_, err := put(t, g.Inside(), "files", "x", "1", objects.Condition{})
		want(t, err, nil)
		h, err := g.Hold(t.Context(), "files", time.Second)
		want(t, err, nil)
		done := make(chan error)
		go func() {
			_, err := g.Inside().Put(t.Context(), "files", "y", strings.NewReader("2"), 1, objects.Object{}, objects.Condition{})
			done <- err
		}()
		synctest.Wait()
		at, _ := w.Bucket("files")
		want(t, h.Switch(t.Context(), func(ctx context.Context) error {
			return w.Switch(ctx, "files", at.At, objects.Side{Storage: "sto_b", Bucket: "new"}, nil)
		}), nil)
		want(t, <-done, nil)
		if a.Files("files")["y"] != "" || b.Files("new")["y"] != "2" {
			t.Fatalf("old %v new %v", a.Files("files"), b.Files("new"))
		}
		want(t, w.Switch(t.Context(), "files", at.At, at.At, nil), objects.ErrChanged)
		if !slices.Equal(j.lines, []string{"begin x", "end x", "begin y", "end y"}) {
			t.Fatalf("journal %v", j.lines)
		}
	})
}

func TestAHoldWaitsForAWriteAndLetsGoWhenItIsLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, _, _ := world(t)
		g, end, done := objectstest.NewGate(w), make(chan struct{}), make(chan error)
		go func() {
			done <- g.Write(t.Context(), "files", nil, func(objects.Client, string) error { <-end; return nil })
		}()
		synctest.Wait()
		_, err := g.Hold(t.Context(), "files", time.Second)
		want(t, err, objects.ErrSlow)
		close(end)
		want(t, <-done, nil)
		h, err := g.Hold(t.Context(), "files", time.Second)
		want(t, err, nil)
		h.Release()
		_, err = put(t, g.Inside(), "files", "x", "1", objects.Condition{})
		want(t, err, nil)
	})
}

func TestAMovingBucketTakesNoWriteBeforeAWatch(t *testing.T) {
	w, _, _ := world(t)
	g := objectstest.NewGate(w)
	b, _ := w.Bucket("files")
	b.Moving = true
	w.Set(b)
	_, err := put(t, g.Inside(), "files", "x", "1", objects.Condition{})
	want(t, err, objects.ErrClosed)
	defer g.Watch("files", &journal{})()
	_, err = put(t, g.Inside(), "files", "x", "1", objects.Condition{})
	want(t, err, nil)
	want(t, w.Remove(t.Context(), "files", true), nil)
}

func TestAppsGetTheSameValuesAgain(t *testing.T) {
	f := &objectstest.ForApps{}
	slots := []spec.Storage{{Name: "files"}}
	one, err := f.Give(t.Context(), "app", slots, "sto_a")
	want(t, err, nil)
	two, err := f.Give(t.Context(), "app", nil, "sto_b")
	want(t, err, nil)
	if one.Given()["PopcanBucket_files"] != "app-files" || two.Given()["PopcanS3Secret"] != one.Secret.Open() {
		t.Fatalf("%+v %+v", one, two)
	}
	want(t, f.End(t.Context(), "app", true), nil)
	if !f.Ended["app"] {
		t.Fatal("not ended")
	}
}

func TestAnUnknownServiceIsClosed(t *testing.T) {
	in := make(objectstest.Inward, 1)
	all := objects.Inwards{spec.WayStorage: in}
	a, b := net.Pipe()
	all.Take(t.Context(), "app", "nothing", b)
	if _, err := a.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("still open: %v", err)
	}
	_, c := net.Pipe()
	all.Take(t.Context(), "app", spec.WayStorage, c)
	if got := <-in; got.App != "app" || got.Service != spec.WayStorage {
		t.Fatalf("got %+v", got)
	}
}
