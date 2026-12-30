package cloudtest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

// Start answers an account and a drive in it. Every call of drive is another server that signs in with the same grant.
type Start func(t *testing.T) (w *World, drive func() clouds.Drive)

const folder = "popcan-aaaaaaaa/popcan"

// Object is one of a size, by its name.
func Object(in string, size int) (name string, b []byte) {
	b = make([]byte, size)
	r := rand.NewChaCha8([32]byte{byte(size), byte(size >> 8), byte(size >> 16), in[0]})
	_, _ = r.Read(b)
	sum := sha256.Sum256(b)
	return rest.Path(in, hex.EncodeToString(sum[:])), b
}

func put(ctx context.Context, f rest.Files, name string, b []byte) error {
	return f.Put(ctx, name, int64(len(b)), bytes.NewReader(b))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func want(t *testing.T, err, is error) {
	t.Helper()
	if !errors.Is(err, is) {
		t.Fatalf("got %v, want %v", err, is)
	}
}

func area(t *testing.T, d clouds.Drive) rest.Files {
	t.Helper()
	f, err := d.Area(t.Context(), folder)
	must(t, err)
	return f
}

func same(t *testing.T, f rest.Files, name string, b []byte) {
	t.Helper()
	r, err := f.Open(t.Context(), name, 0, 0)
	must(t, err)
	got, err := io.ReadAll(r)
	if err = errors.Join(err, r.Close()); err != nil || !bytes.Equal(got, b) {
		t.Fatalf("%s came back with %d bytes of %d: %v", name, len(got), len(b), err)
	}
}

func listed(t *testing.T, f rest.Files, in string) map[string]int64 {
	t.Helper()
	all, err := f.List(t.Context(), in)
	must(t, err)
	out := map[string]int64{}
	for _, x := range all {
		if _, twice := out[x.Name]; twice {
			t.Errorf("%s is listed twice", x.Name)
		}
		out[x.Name] = x.Size
	}
	return out
}

const large = 23 << 20

// Files checks what every drive has to do.
func Files(t *testing.T, start Start) {
	t.Helper()
	for name, f := range map[string]func(*testing.T, *World, func() clouds.Drive){
		"objects": objects, "notes": notes, "lost answers": lost, "limits": limits, "full": full, "cut by the program": changed,
		"a list with many folders": many, "ends with its caller": ended,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, d := start(t)
			f(t, w, d)
		})
	}
}

func objects(t *testing.T, w *World, drive func() clouds.Drive) {
	ctx, f := t.Context(), area(t, drive())
	_, err := f.Stat(ctx, "config")
	want(t, err, engine.ErrNotFound)
	if got := listed(t, f, "data"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	if got, err := drive().Folders(ctx, ""); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	all := map[string]int64{}
	for _, size := range []int{1, 300, 5 << 20, large} {
		name, b := Object("data", size)
		must(t, put(ctx, f, name, b))
		must(t, put(ctx, f, name, b))
		all[name] = int64(size)
		same(t, f, name, b)
		same(t, area(t, drive()), name, b)
	}
	must(t, put(ctx, f, "config", []byte("words")))
	if got := listed(t, f, "data"); !maps.Equal(got, all) {
		t.Fatalf("%v, want %v", got, all)
	}
	fresh := area(t, drive())
	if got := listed(t, fresh, "data"); !maps.Equal(got, all) {
		t.Fatalf("%v, want %v", got, all)
	}
	name, b := Object("data", large)
	for _, x := range [][2]int64{{0, 10}, {5, 0}, {large - 3, 3}, {11 << 20, 1 << 20}} {
		r, err := fresh.Open(ctx, name, x[0], x[1])
		must(t, err)
		got, err := io.ReadAll(r)
		must(t, errors.Join(err, r.Close()))
		end := x[0] + x[1]
		if x[1] == 0 {
			end = large
		}
		if !bytes.Equal(got, b[x[0]:end]) {
			t.Fatalf("%v answered %d bytes", x, len(got))
		}
	}
	if in, err := fresh.Stat(ctx, name); err != nil || in.Size != large || in.Name != name {
		t.Fatal(in, err)
	}
	must(t, fresh.Remove(ctx, name))
	must(t, fresh.Remove(ctx, name))
	_, err = fresh.Stat(ctx, name)
	want(t, err, engine.ErrNotFound)
	_, err = area(t, drive()).Open(ctx, name, 0, 0)
	want(t, err, engine.ErrNotFound)
	if got, err := drive().Folders(ctx, "popcan-aaaaaaaa"); err != nil || !slices.Equal(got, []string{"popcan"}) {
		t.Fatal(got, err)
	}
	for _, at := range w.Paths() {
		if strings.HasSuffix(at, ".part") {
			t.Errorf("half of an upload stays: %s", at)
		}
	}
}

func notes(t *testing.T, _ *World, drive func() clouds.Drive) {
	ctx, d := t.Context(), drive()
	if b, err := d.Note(ctx, "popcan-main-0"); b != nil || err != nil {
		t.Fatal(b, err)
	}
	for _, say := range []string{"one", "another"} {
		must(t, d.PutNote(ctx, "popcan-main-0", []byte(say)))
		if b, err := drive().Note(ctx, "popcan-main-0"); string(b) != say || err != nil {
			t.Fatal(string(b), err)
		}
	}
	if room, err := d.Knock(ctx); err != nil || room.Used == 0 || room.Total < room.Used {
		t.Fatalf("%+v %v", room, err)
	}
}

// lost cuts each answer once: what was done must neither fail nor be there twice.
func lost(t *testing.T, w *World, drive func() clouds.Drive) {
	var mu sync.Mutex
	seen := map[string]bool{}
	w.Lose(func(r *http.Request) bool {
		if r.Method == http.MethodGet || r.Method == "PROPFIND" {
			return false
		}
		k := r.Method + r.Host + r.URL.Path + r.Header.Get("Content-Range")
		mu.Lock()
		defer mu.Unlock()
		again := seen[k]
		seen[k] = true
		return !again
	})
	f, ctx := area(t, drive()), t.Context()
	all := map[string]int64{}
	for _, size := range []int{300, large} {
		name, b := Object("data", size)
		var err error
		for range 6 {
			// The program tries again too.
			if err = put(ctx, f, name, b); err == nil {
				break
			}
		}
		must(t, err)
		all[name] = int64(size)
	}
	w.Lose(nil)
	fresh := area(t, drive())
	if got := listed(t, fresh, "data"); !maps.Equal(got, all) {
		t.Fatalf("%v, want %v", got, all)
	}
	if n := len(slices.DeleteFunc(w.Paths(), func(at string) bool { return strings.HasSuffix(at, ".part") })); n != len(all) {
		t.Errorf("%d files for %d objects: %v", n, len(all), w.Paths())
	}
	for name := range all {
		must(t, fresh.Remove(ctx, name))
	}
	if got := listed(t, area(t, drive()), "data"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func limits(t *testing.T, w *World, drive func() clouds.Drive) {
	ctx, d := t.Context(), drive()
	_, err := d.Knock(ctx)
	must(t, err)
	busy := 2
	w.Fault(func(rw http.ResponseWriter, _ *http.Request) bool {
		if busy == 0 {
			return false
		}
		busy--
		rw.Header().Set("Retry-After", "0")
		rw.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	name, b := Object("keys", 100)
	begun := time.Now()
	must(t, put(ctx, area(t, d), name, b))
	if time.Since(begun) < 2*time.Second {
		t.Error("a limit was not waited out")
	}
	w.Fault(func(rw http.ResponseWriter, _ *http.Request) bool {
		rw.Header().Set("Retry-After", "3600")
		rw.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	name, b = Object("keys", 101)
	want(t, put(ctx, area(t, d), name, b), engine.ErrLimited)
}

func full(t *testing.T, w *World, drive func() clouds.Drive) {
	ctx, f := t.Context(), area(t, drive())
	must(t, put(ctx, f, "config", []byte("words")))
	w.Fill()
	for _, size := range []int{300, large} {
		name, b := Object("data", size)
		want(t, put(ctx, f, name, b), engine.ErrNoSpace)
	}
	if got := listed(t, area(t, drive()), "data"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

type broken struct {
	r    io.Reader
	left int
}

var errBroken = errors.New("cloudtest: cut")

func (b *broken) Read(p []byte) (int, error) {
	if b.left == 0 {
		return 0, errBroken
	}
	n, err := b.r.Read(p[:min(len(p), b.left)])
	b.left -= n
	return n, err
}

// changed is an upload whose last byte never comes, as the door answers for one that is not what its name says.
func changed(t *testing.T, w *World, drive func() clouds.Drive) {
	ctx, f := t.Context(), area(t, drive())
	for _, size := range []int{300, 5 << 20, large} {
		name, b := Object("data", size)
		if err := f.Put(ctx, name, int64(size), &broken{bytes.NewReader(b), size - 1}); err == nil {
			t.Errorf("%d bytes were kept without the last one", size)
		}
		_, err := area(t, drive()).Stat(ctx, name)
		want(t, err, engine.ErrNotFound)
		must(t, put(ctx, f, name, b))
		same(t, area(t, drive()), name, b)
	}
	if n := len(w.Paths()); n != 3 {
		t.Errorf("%v", w.Paths())
	}
}

func many(t *testing.T, w *World, drive func() clouds.Drive) {
	ctx, f := t.Context(), area(t, drive())
	all := map[string]int64{}
	for size := 1; size <= 60; size++ {
		name, b := Object("data", size)
		must(t, put(ctx, f, name, b))
		all[name] = int64(size)
	}
	w.Asked()
	if got := listed(t, area(t, drive()), "data"); !maps.Equal(got, all) {
		t.Fatalf("%d of %d", len(got), len(all))
	}
	t.Logf("%d requests to list 60 objects", len(w.Asked()))
}

func ended(t *testing.T, w *World, drive func() clouds.Drive) {
	d := drive()
	_, err := d.Knock(t.Context())
	must(t, err)
	w.Fault(func(rw http.ResponseWriter, _ *http.Request) bool {
		rw.Header().Set("Retry-After", "60")
		rw.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	begun := time.Now()
	name, b := Object("keys", 100)
	if err := put(ctx, area(t, d), name, b); err == nil || time.Since(begun) > 5*time.Second {
		t.Fatal("it did not end with its caller", err)
	}
}

// Signed checks the sign-in of a cloud in use: an access token that ended, one renewal for many calls, a grant taken back.
func Signed(t *testing.T, p clouds.Provider, w *World, account string) {
	t.Helper()
	ctx := t.Context()
	var kept []string
	open := func(refresh string) clouds.Drive {
		return p.Open(clouds.Client{ID: "client"}, clouds.Grant{Refresh: engine.NewSecret(refresh), Account: account}, clouds.Options{
			HTTP: w.Client(), Now: time.Now, Renewed: func(_ context.Context, s engine.Secret) error { kept = append(kept, s.Open()); return nil },
		})
	}
	first := w.Auth.Grant()
	d := open(first)
	f := area(t, d)
	done := make(chan error)
	for range 8 {
		go func() { _, err := d.Knock(ctx); done <- err }()
	}
	for range 8 {
		must(t, <-done)
	}
	if n := w.Auth.Asked(); n != 1 {
		t.Errorf("%d renewals for one start", n)
	}
	w.Auth.Expire()
	for range 8 {
		go func() { _, err := d.Knock(ctx); done <- err }()
	}
	for range 8 {
		must(t, <-done)
	}
	if n := w.Auth.Asked(); n != 2 {
		t.Errorf("%d renewals after one end", n)
	}
	if rotates := len(kept) == 2; rotates != w.Auth.Rotates {
		t.Errorf("kept %v", kept)
	}
	_, err := p.Open(clouds.Client{ID: "client"}, clouds.Grant{Refresh: engine.NewSecret(w.Auth.Grant()), Account: "other"}, clouds.Options{HTTP: w.Client(), Now: time.Now}).Knock(ctx)
	want(t, err, engine.ErrRefused)

	fails := errors.New("no room for the list")
	if w.Auth.Rotates {
		calls := 0
		d := p.Open(clouds.Client{ID: "client"}, clouds.Grant{Refresh: engine.NewSecret(w.Auth.Grant()), Account: account}, clouds.Options{
			HTTP: w.Client(), Now: time.Now, Renewed: func(context.Context, engine.Secret) error {
				if calls++; calls == 1 {
					return fails
				}
				return nil
			},
		})
		_, err := d.Knock(ctx)
		want(t, err, fails)
		_, err = d.Knock(ctx)
		must(t, err)
	}

	w.Auth.TakeBack()
	_, err = d.Knock(ctx)
	want(t, err, engine.ErrSignedOut)
	before := w.Auth.Asked()
	name, b := Object("keys", 9)
	want(t, put(ctx, f, name, b), engine.ErrSignedOut)
	if w.Auth.Asked() != before {
		t.Error("the cloud was asked again with a grant it does not take")
	}
	w.Fault(func(rw http.ResponseWriter, _ *http.Request) bool { panic(http.ErrAbortHandler) }) //nolint:forbidigo // so net/http cuts an answer
	quick, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if _, err := open(first).Knock(quick); errors.Is(err, engine.ErrSignedOut) || err == nil {
		t.Errorf("a cloud that is away: %v", err)
	}
}
