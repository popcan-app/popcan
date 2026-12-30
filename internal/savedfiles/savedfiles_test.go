package savedfiles

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store"
)

type phone struct {
	t     *testing.T
	s     *Store
	now   time.Time
	files []deviceapi.SavedFile
	// step is how many files one answer holds.
	step int
	news []string
}

func newPhone(t *testing.T) *phone {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	p := &phone{t: t, now: time.UnixMilli(1_000_000), step: 2}
	p.s = New(st, func() time.Time { return p.now })
	return p
}

func (p *phone) save(f deviceapi.SavedFile) deviceapi.SavedFile {
	f.ID = int64(len(p.files) + 1)
	if f.Kind == "" {
		f.Kind = Download
	}
	f.Time = f.ID
	p.files = append(p.files, f)
	return f
}

func (p *phone) more(_ context.Context, after int64) (deviceapi.SavedFiles, error) {
	out := deviceapi.SavedFiles{Last: int64(len(p.files))}
	for _, f := range p.files {
		if f.ID > after && len(out.Files) < p.step {
			out.Files = append(out.Files, f)
		}
	}
	if n := len(out.Files); n > 0 {
		out.More = out.Files[n-1].ID < out.Last
	}
	return out, nil
}

func (p *phone) hear(want ...string) {
	p.t.Helper()
	p.news = nil
	if err := p.s.Hear(p.t.Context(), nil, p.more, func(f File) { p.news = append(p.news, f.Path) }); err != nil {
		p.t.Fatal(err)
	}
	if !slices.Equal(p.news, want) {
		p.t.Fatalf("news %v, want %v", p.news, want)
	}
}

func TestEachNewFileIsToldOnce(t *testing.T) {
	t.Parallel()
	p := newPhone(t)
	for _, n := range []string{"a", "b", "c"} {
		p.save(deviceapi.SavedFile{Path: "/Download/" + n, Package: "com.example.shop"})
	}
	p.hear()
	if l, err := p.s.List(t.Context(), Query{App: "com.example.shop"}); err != nil || len(l) != 3 || l[0].Name != "c" {
		t.Fatal(l, err)
	}
	for _, n := range []string{"d", "e", "f", "g", "h"} {
		p.save(deviceapi.SavedFile{Path: "/Download/" + n})
	}
	p.hear("/Download/d", "/Download/e", "/Download/f", "/Download/g", "/Download/h")
	p.hear()

	p.files = p.files[:0]
	p.save(deviceapi.SavedFile{Path: "/Download/after"})
	p.hear()
	p.save(deviceapi.SavedFile{Path: "/Download/reset"})
	p.hear("/Download/reset")
	if _, ok := p.s.Get(t.Context(), 0, "/Download/d"); ok {
		t.Error("a file of the phone before the reset stays")
	}
}

func TestWhatPopcanWritesIsNoNews(t *testing.T) {
	t.Parallel()
	p := newPhone(t)
	p.hear()
	p.save(deviceapi.SavedFile{Path: "/Download/up", Own: true})
	p.s.Ours(0, "/Download/mine", 3)
	p.save(deviceapi.SavedFile{Path: "/Download/mine", Size: 3})
	p.save(deviceapi.SavedFile{Path: "/Download/mine", User: 10, Size: 3})
	p.s.Ours(0, "/Pictures/moved", -1)
	p.save(deviceapi.SavedFile{Path: "/Pictures/moved/one"})
	p.hear("/Download/mine")
	p.now = p.now.Add(time.Hour)
	p.save(deviceapi.SavedFile{Path: "/Download/mine", Size: 3})
	p.hear("/Download/mine")
}

func TestAnAppThatWritesOnInItsFileIsNoNews(t *testing.T) {
	t.Parallel()
	p := newPhone(t)
	p.hear()
	note := deviceapi.SavedFile{Path: "/Documents/note", Package: "com.example.notes", Kind: Saved}
	p.save(note)
	p.hear("/Documents/note")
	p.save(note)
	p.hear()
	note.Kind = Print
	p.save(note)
	p.hear("/Documents/note")
	note.Kind = Saved
	p.save(note)
	p.hear()
	if f, ok := p.s.Get(t.Context(), 0, "/Documents/note"); !ok || f.Kind != Print {
		t.Errorf("%+v", f)
	}
}

func TestAFileKeepsItsAppWhereverItGoes(t *testing.T) {
	t.Parallel()
	p := newPhone(t)
	ctx := t.Context()
	for _, n := range []string{"/Download/in/a", "/Download/in/deep/b", "/Download/inner", "/Download/c"} {
		p.save(deviceapi.SavedFile{Path: n, Package: "com.example.shop"})
	}
	p.save(deviceapi.SavedFile{Path: "/Download/c", Package: "com.example.shop", User: 10})
	p.hear()
	if err := p.s.Moved(ctx, 0, "/Download/in", "/Documents/out"); err != nil {
		t.Fatal(err)
	}
	if err := p.s.Moved(ctx, 0, "/Download/c", "/Download/d.pdf"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"/Documents/out/a", "/Documents/out/deep/b", "/Download/inner", "/Download/d.pdf"} {
		if f, ok := p.s.Get(ctx, 0, n); !ok || f.App != "com.example.shop" {
			t.Errorf("%s: %+v", n, f)
		}
	}
	if f, _ := p.s.Get(ctx, 0, "/Download/d.pdf"); f.Name != "d.pdf" {
		t.Errorf("%+v", f)
	}
	if _, ok := p.s.Get(ctx, 10, "/Download/c"); !ok {
		t.Error("the file of another profile went along")
	}
	if in, err := p.s.In(ctx, 0, "/Documents/out"); err != nil || len(in) != 1 || in["a"].App == "" {
		t.Error(in, err)
	}
	if err := p.s.Forget(ctx, 0, "/Documents/out"); err != nil {
		t.Fatal(err)
	}
	apps, err := p.s.Apps(ctx)
	if err != nil || len(apps) != 2 || apps[0] != (App{App: "com.example.shop", Files: 2}) || apps[1].Profile != 10 {
		t.Errorf("%+v %v", apps, err)
	}
	if l, err := p.s.List(ctx, Query{App: "com.example.shop@10"}); err != nil || len(l) != 1 {
		t.Error(l, err)
	}
}

func TestWhatNoAppCanBeIsRefused(t *testing.T) {
	t.Parallel()
	for _, q := range [][2]string{{"no app", ""}, {"", "fax"}} {
		if _, err := NewQuery(q[0], q[1]); !errors.Is(err, ErrInvalid) {
			t.Error(q, err)
		}
	}
	for in, want := range map[string]string{"text/html; charset=utf-8": "text/html", "IMAGE/PNG": "image/png", "pdf": "", "<b>": "", "": ""} {
		if got := CleanType(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestAResetBeginsWithAFirstLookAgain(t *testing.T) {
	t.Parallel()
	p := newPhone(t)
	p.hear()
	p.save(deviceapi.SavedFile{Path: "/Download/a"})
	p.hear("/Download/a")
	p.s.Ours(0, "/Download/c", -1)
	for _, n := range []string{"b", "b2", "b3"} {
		p.save(deviceapi.SavedFile{Path: "/Download/" + n})
	}
	cut := false
	err := p.s.Hear(t.Context(), nil, func(ctx context.Context, after int64) (deviceapi.SavedFiles, error) {
		if after == 3 {
			cut = true
			if err := p.s.Anew(ctx); err != nil {
				t.Error(err)
			}
		}
		return p.more(ctx, after)
	}, func(File) {})
	if _, heard := p.s.st.Q.SavedFilesHeard(t.Context()); err != nil || !cut || !errors.Is(heard, sql.ErrNoRows) {
		t.Fatal(err, cut, heard)
	}
	if l, err := p.s.List(t.Context(), Query{}); err != nil || len(l) != 0 {
		t.Fatal("a look from before the reset wrote after it", l, err)
	}
	p.hear()
	if l, err := p.s.List(t.Context(), Query{}); err != nil || len(l) != 4 {
		t.Fatal(l, err)
	}
	p.save(deviceapi.SavedFile{Path: "/Download/c"})
	p.hear("/Download/c")
}
