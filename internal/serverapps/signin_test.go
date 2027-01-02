package serverapps_test

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
)

const demoAt = "http://192.0.2.1:8101"

// demo is a server with the checked app of shelftest, whose page is answered by h.
func demo(t *testing.T, h http.HandlerFunc) *rig {
	t.Helper()
	return demoOf(t, shelftest.Demo(t), h)
}

func demoOf(t *testing.T, packs []shelf.Packed, h http.HandlerFunc, also ...func(r *rig)) *rig {
	t.Helper()
	page := httptest.NewServer(h)
	t.Cleanup(page.Close)
	r := newRig(t)
	r.packs, r.address = packs, demoAt
	r.dial = func(ctx context.Context, app, service string, port int) (net.Conn, error) {
		if app != "demo" || service != "web" || port != 8080 {
			return nil, errors.New("another app")
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", page.Listener.Addr().String())
	}
	for _, f := range also {
		f(r)
	}
	r.server()
	r.serve()
	return r
}

func (r *rig) installDemo(again bool) serverapps.ServerJob {
	r.t.Helper()
	in := serverapps.ServerAppApply{Yes: true, Again: again}
	if again {
		in.Plan = did[serverapps.ServerAppDetail](r.t)(r.m.Get(r.t.Context(), "demo")).Draft.Hash
	} else {
		offer := did[serverapps.ServerAppOffered](r.t)(r.m.Offered(r.t.Context(), "demo"))
		in.Plan = did[serverapps.ServerAppCheck](r.t)(r.m.PutDraft(r.t.Context(), "demo", offer.Files, owner)).Plan.Hash
	}
	if len(r.seats) > 1 {
		in.Seat = r.seats[1].Disk
	}
	return r.good(did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), "demo", in, owner)).Job.ID)
}

func (r *rig) good(id string) serverapps.ServerJob {
	r.t.Helper()
	j := r.ended(id)
	if j.Status != serverapps.JobDone {
		r.t.Fatalf("%+v", j)
	}
	return j
}

func (r *rig) starts() int {
	r.box.mu.Lock()
	defer r.box.mu.Unlock()
	return len(slices.DeleteFunc(slices.Clone(r.box.calls), func(c string) bool { return c != "start" }))
}

func (r *rig) card() serverapps.ServerAppCard {
	r.t.Helper()
	d := did[serverapps.ServerAppDetail](r.t)(r.m.Get(r.t.Context(), "demo"))
	if d.Card == nil || d.State != serverapps.Running {
		r.t.Fatalf("%+v", d)
	}
	return *d.Card
}

// Nextcloud answers a sign-in without the origin as it answers a wrong password.
func TestTheTryOfASignInLooksLikeABrowserThroughTheDoor(t *testing.T) {
	t.Parallel()
	seen := make(chan http.Header, 1)
	r := demo(t, func(w http.ResponseWriter, q *http.Request) {
		select {
		case seen <- q.Header.Clone():
		default:
		}
		if q.Header.Get("Origin") != demoAt {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusSeeOther)
	})
	r.installDemo(false)
	if n := r.starts(); n != 1 || r.card().Refused {
		t.Errorf("%d starts, %+v", n, r.card())
	}
	h := <-seen
	for name, want := range map[string]string{"Referer": demoAt + "/", "X-Forwarded-Port": "8101", "X-Forwarded-Proto": "http", "Sec-Fetch-Site": ""} {
		if h.Get(name) != want {
			t.Errorf("%s: %q", name, h.Get(name))
		}
	}
	if !strings.HasPrefix(h.Get("User-Agent"), "Mozilla/") || h.Get("Accept-Language") == "" {
		t.Error(h)
	}
}

// TestALockedDatabaseDoesNotCostTheOwnerTheSignIn has an app that makes its account at its start and goes on without one when
// the database is locked, as Paperless does.
func TestALockedDatabaseDoesNotCostTheOwnerTheSignIn(t *testing.T) {
	t.Parallel()
	at := filepath.Join(t.TempDir(), "app.db")
	open := func() *sql.Conn {
		db := did[*sql.DB](t)(sql.Open("sqlite", at))
		t.Cleanup(func() { _ = db.Close() })
		return did[*sql.Conn](t)(db.Conn(t.Context()))
	}
	app, other := open(), open()
	if _, err := app.ExecContext(t.Context(), "CREATE TABLE people (name TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, err := other.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	var there atomic.Bool
	r := demo(t, func(w http.ResponseWriter, q *http.Request) {
		if q.Host != "192.0.2.1:8101" || q.Header.Get("X-Forwarded-Host") != q.Host || q.FormValue("user") != "owner" || q.FormValue("password") == "" || !there.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusSeeOther)
	})
	r.box.mu.Lock()
	r.box.during = func(name string) {
		if name != "start" {
			return
		}
		_, err := app.ExecContext(context.Background(), "INSERT INTO people VALUES ('owner')")
		there.Store(err == nil)
		if err != nil {
			_, _ = other.ExecContext(context.Background(), "ROLLBACK")
		}
	}
	r.box.mu.Unlock()
	r.installDemo(false)
	if n := r.starts(); n != 2 || r.card().Refused || len(r.refused) > 0 || !there.Load() {
		t.Errorf("%d starts, %+v", n, r.card())
	}
}

func TestASignInThatIsRefusedIsSaidAndTriedAtTheNextStart(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	var status atomic.Int32
	status.Store(http.StatusUnauthorized)
	r := demo(t, func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.WriteHeader(int(status.Load()))
	})
	r.installDemo(false)
	if n := r.starts(); n != 2 || asked.Load() != 2 || !r.card().Refused {
		t.Fatalf("%d starts, asked %d times, %+v", n, asked.Load(), r.card())
	}
	r.until("the word about the sign-in", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return slices.Equal(r.refused, []string{"demo"}) && slices.Equal(r.ready, r.refused)
	})
	restart := func() { r.good(did[serverapps.ServerJob](t)(r.m.Restart(t.Context(), "demo", owner)).ID) }
	restart()
	if n := r.starts(); n != 3 || asked.Load() != 3 || !r.card().Refused {
		t.Fatalf("%d starts, asked %d times", n, asked.Load())
	}
	status.Store(http.StatusSeeOther)
	restart()
	if asked.Load() != 4 || r.card().Refused {
		t.Fatalf("asked %d times, %+v", asked.Load(), r.card())
	}
	restart()
	r.good(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), "demo", false, owner)).ID)
	o := did[serverapps.ServerShelf](t)(r.m.Shelf(t.Context())).Apps[0]
	if !o.Kept || o.Installed {
		t.Errorf("a removed app with its data: %+v", o)
	}
	status.Store(http.StatusUnauthorized)
	r.installDemo(true)
	if asked.Load() != 4 || r.card().Refused {
		t.Error("the owner may have changed the password of an app that ran before")
	}
}

func TestAnAppThatIsSlowToAnswerIsNotRestarted(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	r := demo(t, func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) < 4 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusSeeOther)
	})
	r.installDemo(false)
	if n := r.starts(); n != 1 || r.card().Refused {
		t.Errorf("%d starts, %+v", n, r.card())
	}
}

func TestAPasswordThatIsGoneIsGivenAgain(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	ctx := t.Context()
	plan := r.row().Plan
	rows := did[[]string](t)(func() (out []string, err error) {
		all, err := r.st.Q.ServerAppSecrets(ctx, app)
		for _, x := range all {
			out = append(out, x.Secret)
		}
		return out, err
	}())
	give := func(in map[string]string, by serverapps.By) (serverapps.ServerAppApplied, error) {
		return r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: plan, Secrets: in}, by)
	}
	if _, err := give(map[string]string{"KEY": "other"}, owner); !errors.Is(err, serverapps.ErrState) {
		t.Fatal("a password that is there was replaced", err)
	}
	if err := r.stash.Delete(ctx, rows[0]); err != nil {
		t.Fatal(err)
	}
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Restart(ctx, app, owner)).ID); j.Code != serverapps.CodeValue {
		t.Fatalf("%+v", j)
	}
	if s := did[serverapps.ServerAppDetail](t)(r.m.Get(ctx, app)).Secrets; len(s) != 1 || !s[0].Gone || s[0].Given {
		t.Fatalf("%+v", s)
	}
	if _, err := give(map[string]string{"KEY": "mine"}, agent); !errors.Is(err, serverapps.ErrYes) {
		t.Fatal(err)
	}
	if _, err := give(nil, owner); !errors.Is(err, serverapps.ErrState) {
		t.Fatal(err)
	}
	if j := r.ended(did[serverapps.ServerAppApplied](t)(give(map[string]string{"KEY": "mine"}, owner)).Job.ID); j.Status != serverapps.JobDone || r.secret("KEY") != "mine" {
		t.Fatalf("%+v", j)
	}
	r.sound()
}

func TestAnEngineThatRefusesIsNoFaultOfACopy(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.box.fail("stop", errors.Join(serverapps.ErrCopy, run.ErrEngine))
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Stop(t.Context(), app, owner)).ID); j.Code != serverapps.CodeEngine {
		t.Errorf("%+v", j)
	}
}

func TestTheShelfSaysWhatFitsTheMemoryOfThisServer(t *testing.T) {
	t.Parallel()
	const gb = 1 << 30
	real := realPacks(t)
	for name, x := range map[string]struct {
		memory, room int64
		small        int
		all          bool
		big          []string
		enough       int64
	}{
		"4 GB":  {memory: 4 * gb * 95 / 100, room: gb + gb/4, small: 2, big: []string{"Films and series", "Immich", "Karakeep"}, enough: 8 * gb},
		"8 GB":  {memory: 8 * gb * 95 / 100, room: 4 * gb, small: 7},
		"64 GB": {memory: 64 * gb, room: 56 * gb, small: len(real) - 1, all: true},
		"3 GB":  {memory: 3 * gb, room: gb / 3, small: 0, enough: 8 * gb},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.packs, r.memory, r.room = real, x.memory, serverapps.ServerAppRoom{Memory: x.room, Disk: 90 * gb}
			r.server()
			f := did[serverapps.ServerShelf](t)(r.m.Shelf(t.Context())).Fits
			if f == nil || f.Memory != x.memory || f.Small != x.small || f.All != x.all || f.Enough != x.enough {
				t.Fatalf("%+v", f)
			}
			slices.Sort(f.TooBig)
			if x.small > 0 && !slices.Equal(f.TooBig, x.big) {
				t.Errorf("%v", f.TooBig)
			}
			r.room = serverapps.ServerAppRoom{}
			r.serve()
			r.installed(version("1"))
			r.room = serverapps.ServerAppRoom{Memory: x.room}
			if now := did[serverapps.ServerShelf](t)(r.m.Shelf(t.Context())).Fits; now == nil || now.Small != f.Small || len(now.TooBig) != len(f.TooBig) {
				t.Errorf("with an app it is %+v, before %+v", now, f)
			}
		})
	}
	r := newRig(t)
	r.packs, r.room = real, serverapps.ServerAppRoom{Memory: gb}
	r.server()
	if f := did[serverapps.ServerShelf](t)(r.m.Shelf(t.Context())).Fits; f != nil {
		t.Errorf("nobody knows the memory: %+v", f)
	}
}
