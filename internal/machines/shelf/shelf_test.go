package shelf

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

const thing = "popcan-aaaaaaaa/popcan"

type rig struct {
	*Server
	ways Shelves
	free int64
	at   time.Time
}

func rigged(t *testing.T) *rig {
	t.Helper()
	r := &rig{free: 1 << 40, at: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	r.Server = New(filepath.Join(t.TempDir(), "shelf"), func(string) (int64, int64, error) { return 1 << 40, r.free, nil }, func() time.Time { return r.at }, slog.New(slog.NewTextHandler(t.Output(), nil)))
	srv := httptest.NewServer(r.Server)
	t.Cleanup(srv.Close)
	r.ways = Through(func(ctx context.Context, machine string) (net.Conn, error) {
		if machine != "m_far" {
			return nil, errors.New("no such machine")
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	})
	return r
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func files(t *testing.T, r *rig) rest.Files {
	t.Helper()
	f, err := r.ways.Open("m_far").Area(t.Context(), thing)
	must(t, err)
	return f
}

func put(t *testing.T, f rest.Files, folder, words string) (string, error) {
	t.Helper()
	sum := sha256.Sum256([]byte(words))
	name := rest.Path(folder, hex.EncodeToString(sum[:]))
	return name, f.Put(t.Context(), name, int64(len(words)), strings.NewReader(words))
}

func TestTheProgramOnAShelf(t *testing.T) {
	program := enginetest.Program(t, restic.Version)
	enginetest.Run(t, func(t *testing.T) enginetest.Fixture {
		r := rigged(t)
		door := rest.New(time.Now)
		t.Cleanup(door.Close)
		way := cloudtest.Way(t, door)
		e := restic.New(enginetest.Local{Program: program, Cache: t.TempDir()})
		in := enginetest.Folders(t, e)
		there := func(a engine.Area) engine.Area {
			a.Reach = engine.Reach{Folder: r.Server.at(areas, "popcan-aaaaaaaa", a.Name)}
			return a
		}
		return enginetest.Fixture{
			Engine: e, Near: in.Area,
			Area: func(name string) engine.Area {
				f, err := r.ways.Open("m_far").Area(t.Context(), "popcan-aaaaaaaa/"+name)
				must(t, err)
				return engine.Area{Name: name, Key: engine.NewSecret("key of all"), Reach: cloudtest.Reach(door.Open(f), way)}
			},
			Damage: func(a engine.Area) { in.Damage(there(a)) }, Rot: func(a engine.Area) { in.Rot(there(a)) },
			Spoil:   func(a engine.Area, id string) { in.Spoil(there(a), id) },
			LoseKey: func(a engine.Area, id string) func() { return in.LoseKey(there(a), id) },
		}
	})
}

func TestWhatIsDeletedStaysForAMonth(t *testing.T) {
	r := rigged(t)
	f, ctx := files(t, r), t.Context()
	must(t, f.Put(ctx, "config", 4, strings.NewReader("true")))
	data, err := put(t, f, "data", "one")
	must(t, err)
	lock, err := put(t, f, "locks", "lock")
	must(t, err)
	if err := f.Put(ctx, "config", 5, strings.NewReader("false")); !errors.Is(err, engine.ErrRefused) {
		t.Errorf("another config: %v", err)
	}
	for _, name := range []string{data, lock, "config"} {
		must(t, f.Remove(ctx, name))
		must(t, f.Remove(ctx, name))
		if _, err := f.Stat(ctx, name); !errors.Is(err, engine.ErrNotFound) {
			t.Errorf("%s is there: %v", name, err)
		}
	}
	must(t, f.Put(ctx, "config", 5, strings.NewReader("false")))
	must(t, f.Remove(ctx, "config"))
	r.at = r.at.AddDate(0, 0, 1)
	must(t, f.Put(ctx, "config", 5, strings.NewReader("false")))
	facts, err := r.ways.Facts(ctx, "m_far")
	if err != nil || facts.Gone != 7 || facts.Bytes != 5 || facts.Free == 0 {
		t.Errorf("%+v %v", facts, err)
	}

	out := filepath.Join(t.TempDir(), "disk")
	n, err := r.Export(ctx, out, true)
	must(t, err)
	if b, err := os.ReadFile(filepath.Join(out, thing, "config")); string(b) != "true" || err != nil || n != 2 {
		t.Errorf("%d files, the config is %q %v", n, b, err)
	}
	if b, err := os.ReadFile(filepath.Join(out, thing, data)); string(b) != "one" {
		t.Errorf("%q %v", b, err)
	}
	if _, err := r.Export(ctx, out, true); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("into a full folder: %v", err)
	}
	plain := filepath.Join(t.TempDir(), "plain")
	if n, err := r.Export(ctx, plain, false); err != nil || n != 1 {
		t.Errorf("without the deleted: %d %v", n, err)
	}

	r.at = r.at.Add(Stays - 25*time.Hour)
	_, err = r.ways.Facts(ctx, "m_far")
	must(t, err)
	if _, err := os.Stat(r.Server.at(gone, "2026-12-30", thing, data)); err != nil {
		t.Errorf("it went before its time: %v", err)
	}
	r.at = r.at.Add(72 * time.Hour)
	if facts, err := r.ways.Facts(ctx, "m_far"); err != nil || facts.Gone != 0 {
		t.Errorf("it stays: %+v %v", facts, err)
	}
}

func TestAFifthOfTheDiskStaysFree(t *testing.T) {
	r := rigged(t)
	f := files(t, r)
	r.free = 1<<40/FreePart + 2
	if _, err := put(t, f, "data", "three"); !errors.Is(err, engine.ErrNoSpace) {
		t.Errorf("over it: %v", err)
	}
	if _, err := put(t, f, "data", "ab"); err != nil {
		t.Error(err)
	}
}

func TestWhatAShelfRefuses(t *testing.T) {
	r := rigged(t)
	f, ctx := files(t, r), t.Context()
	id := strings.Repeat("0a", 32)
	if err := f.Put(ctx, "keys/"+id, 3, strings.NewReader("abc")); err == nil {
		t.Error("a file with the name of another was kept")
	}
	must(t, os.MkdirAll(r.folder, 0o700))
	must(t, os.WriteFile(filepath.Join(filepath.Dir(r.folder), "secret"), []byte("x"), 0o600))
	for _, x := range []struct{ method, path string }{
		{"GET", "/areas/popcan-aaaaaaaa/popcan/../../../../secret"},
		{"GET", "/areas/../../secret/x/y"},
		{"GET", "/notes/../../secret"},
		{"GET", "/notes/.."},
		{"PUT", "/areas/popcan-aaaaaaaa/popcan/data/0b/" + id},
		{"PUT", "/areas/popcan-aaaaaaaa/popcan/other/" + id},
		{"DELETE", "/notes/a"},
		{"DELETE", "/areas/popcan-aaaaaaaa/popcan"},
		{"POST", "/areas/popcan-aaaaaaaa/popcan/config"},
		{"PUT", "/facts"},
		{"GET", "/gone/x"},
		{"GET", "/list/popcan-aaaaaaaa/popcan/.."},
		{"PUT", "/may-lead"},
		{"GET", "/folders/.."},
	} {
		w := httptest.NewRecorder()
		q := &http.Request{Method: x.method, URL: &url.URL{Path: x.path}, Body: io.NopCloser(strings.NewReader("a")), ContentLength: 1, Header: http.Header{}}
		r.ServeHTTP(w, q)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d", x.method, x.path, w.Code)
		}
	}
	d := r.ways.Open("m_far")
	for range 2 {
		must(t, d.PutNote(ctx, "popcan-main-0", []byte("one")))
	}
	if b, err := d.Note(ctx, "popcan-main-0"); string(b) != "one" || err != nil {
		t.Errorf("%q %v", b, err)
	}
	if b, err := d.Note(ctx, "popcan-main-1"); b != nil || err != nil {
		t.Errorf("%q %v", b, err)
	}
	if err := d.PutNote(ctx, "large", bytes.Repeat([]byte("a"), maxNote+1)); err == nil {
		t.Error("a large note was kept")
	}
	if _, err := r.ways.Open("m_gone").Knock(ctx); !errors.Is(err, engine.ErrPlaceGone) {
		t.Errorf("a machine that is not there: %v", err)
	}
}

func TestAMachineWithAShelfLeadsOnlyWithAYesThere(t *testing.T) {
	r := rigged(t)
	if !r.MayLead() || !r.Empty() {
		t.Fatal("an empty one keeps the machine from it")
	}
	name, err := put(t, files(t, r), "data", "one")
	must(t, err)
	if r.MayLead() {
		t.Fatal("nobody was asked")
	}
	must(t, files(t, r).Remove(t.Context(), name))
	if r.MayLead() {
		t.Fatal("deleting everything is no way around it")
	}
	must(t, r.Allow())
	if !r.MayLead() {
		t.Fatal("the yes does not count")
	}
	r.at = r.at.Add(25 * time.Hour)
	if r.MayLead() {
		t.Fatal("the yes counts for ever")
	}
	if got, err := r.ways.Open("m_far").Folders(t.Context(), ""); err != nil || !slices.Equal(got, []string{"popcan-aaaaaaaa"}) {
		t.Errorf("%v %v", got, err)
	}
}

func FuzzNames(f *testing.F) {
	f.Add("popcan-aaaaaaaa/popcan/config")
	f.Add("popcan-aaaaaaaa/popcan/data/0a/" + strings.Repeat("0a", 32))
	f.Add("popcan-a/../data/..")
	f.Fuzz(func(t *testing.T, in string) {
		area, name, ok := cut(in)
		if !ok || !object(name) {
			return
		}
		if at := filepath.Join(area, name); at != in || !filepath.IsLocal(at) {
			t.Errorf("%q leads to %q", in, at)
		}
	})
}
