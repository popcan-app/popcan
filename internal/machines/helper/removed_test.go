package helper

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	apprun "github.com/popcan-app/popcan/internal/serverapps/run"
)

func TestNoAnswerButThatOfTheMainMachineTurnsAnythingOff(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	run(t, p)
	main, stranger := machinetest.NewKey(t), machinetest.NewKey(t)
	var answer func(wire.AskRemoved) (int, any)
	var old *wire.Removed
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var a wire.AskRemoved
		if r.URL.Path != wire.RemovedPath || wire.Decode(r.Body, wire.MaxMessage, &a) != nil || !main.Asks(a) {
			t.Errorf("%s %+v", r.URL.Path, a)
		}
		code, say := answer(a)
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(say)
	}))
	t.Cleanup(srv.Close)
	var b bond
	if err := files(p.o.Dir).read(bondFile, &b); err != nil {
		t.Fatal(err)
	}
	b.Joined.Main, b.Joined.Panel = main.Public(), srv.URL
	if err := files(p.o.Dir).write(bondFile, b); err != nil {
		t.Fatal(err)
	}
	p.o.HTTP = srv.Client()
	h := p.start(t)
	yes := func(a wire.AskRemoved) (int, any) {
		r := main.SayRemoved(a, 10)
		if old == nil {
			old = &r
		}
		return http.StatusOK, r
	}
	answer = yes
	if yes, _ := h.wasRemoved(t.Context()); !yes {
		t.Fatal("the main machine is not believed")
	}
	for what, say := range map[string]func(wire.AskRemoved) (int, any){
		"a word":                func(wire.AskRemoved) (int, any) { return http.StatusOK, "removed" },
		"nothing":               func(wire.AskRemoved) (int, any) { return http.StatusOK, struct{}{} },
		"without a proof":       func(wire.AskRemoved) (int, any) { return http.StatusOK, wire.Removed{Term: 10, Proof: "yes"} },
		"of a stranger":         func(a wire.AskRemoved) (int, any) { return http.StatusOK, stranger.SayRemoved(a, 10) },
		"an old one":            func(wire.AskRemoved) (int, any) { return http.StatusOK, *old },
		"of an older Popcan":    func(a wire.AskRemoved) (int, any) { return http.StatusOK, main.SayRemoved(a, 9) },
		"nobody was removed":    func(wire.AskRemoved) (int, any) { return http.StatusNotFound, "404" },
		"right, but as a fault": func(a wire.AskRemoved) (int, any) { return http.StatusBadGateway, main.SayRemoved(a, 10) },
	} {
		answer = say
		if yes, _ := h.wasRemoved(t.Context()); yes {
			t.Errorf("believed: %s", what)
		}
	}
	if state(p) != devices.Running {
		t.Fatal("the phone stopped")
	}

	answer = yes
	h.heard.Store(time.Now().Add(-21 * 24 * time.Hour).UnixNano())
	h.endRemoved(t.Context())
	if state(p) != devices.Stopped {
		t.Fatalf("the phone is %s", state(p))
	}
}

func TestARemovedMachineIsTurnedOffAfterARestartToo(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	run(t, p)
	var b bond
	if err := files(p.o.Dir).read(bondFile, &b); err != nil {
		t.Fatal(err)
	}
	if err := files(p.o.Dir).write(removedFile, removal{Machine: b.Joined.Machine}); err != nil {
		t.Fatal(err)
	}
	h := p.start(t)
	h.endRemoved(t.Context())
	if state(p) != devices.Stopped {
		t.Fatalf("the phone is %s", state(p))
	}
}

func TestTheEndOfAnEarlierBondTurnsNothingOff(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	run(t, p)
	if err := files(p.o.Dir).write(removedFile, removal{Machine: "m_before"}); err != nil {
		t.Fatal(err)
	}
	h := p.start(t)
	h.endRemoved(t.Context())
	if state(p) != devices.Running {
		t.Fatalf("the phone is %s", state(p))
	}
}

func TestAMachineItsPopcanHasAgainStaysOn(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	var b bond
	if err := files(p.o.Dir).read(bondFile, &b); err != nil {
		t.Fatal(err)
	}
	if err := files(p.o.Dir).write(removedFile, removal{Machine: b.Joined.Machine}); err != nil {
		t.Fatal(err)
	}
	h := p.start(t)
	h.endRemoved(t.Context())
	h.noted(http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	run(t, p)
	h.endRemoved(t.Context())
	h = p.start(t)
	h.endRemoved(t.Context())
	if state(p) != devices.Running {
		t.Fatalf("the phone is %s", state(p))
	}
}

// lateEngine is the engine of the apps after a restart of the machine: it comes later than this program.
type lateEngine struct {
	Apps
	here    atomic.Bool
	stopped atomic.Bool
	ran     chan struct{}
}

func (a *lateEngine) Known() bool         { return true }
func (a *lateEngine) Here() bool          { return a.here.Load() }
func (a *lateEngine) Belong(string) error { return nil }
func (a *lateEngine) Run(ctx context.Context) {
	close(a.ran)
	<-ctx.Done()
}

func (a *lateEngine) State(context.Context) ([]apprun.AppState, error) {
	return []apprun.AppState{{App: "notes", Placement: 1}}, nil
}

func (a *lateEngine) Stop(context.Context, string, int64) error {
	a.stopped.Store(true)
	return nil
}

func TestTheAppsOfARemovedMachineDoNotStartAgain(t *testing.T) {
	t.Parallel()
	main := machinetest.NewKey(t)
	for what, c := range map[string]struct {
		say           func(wire.AskRemoved) (int, any)
		known, starts bool
	}{
		"removed":                         {say: func(a wire.AskRemoved) (int, any) { return http.StatusOK, main.SayRemoved(a, 10) }},
		"the panel cannot be reached yet": {say: func(a wire.AskRemoved) (int, any) { return http.StatusOK, main.SayRemoved(a, 10) }, known: true},
		"not removed":                     {say: func(wire.AskRemoved) (int, any) { return http.StatusNotFound, "404" }, starts: true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := bonded(t)
			var asked atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := asked.Add(1)
				var a wire.AskRemoved
				if c.known && n < 3 {
					conn, _, err := http.NewResponseController(w).Hijack()
					if err == nil {
						_ = conn.Close()
					}
					return
				}
				if err := wire.Decode(r.Body, wire.MaxMessage, &a); err != nil {
					t.Error(err)
				}
				code, say := c.say(a)
				w.WriteHeader(code)
				_ = json.NewEncoder(w).Encode(say)
			}))
			t.Cleanup(srv.Close)
			var b bond
			if err := files(p.o.Dir).read(bondFile, &b); err != nil {
				t.Fatal(err)
			}
			b.Joined.Main, b.Joined.Panel = main.Public(), srv.URL
			if err := files(p.o.Dir).write(bondFile, b); err != nil {
				t.Fatal(err)
			}
			apps := &lateEngine{ran: make(chan struct{})}
			n, key := machinetest.NewNet(1), machinetest.NewKey(t)
			p.o.HTTP, p.o.Apps = srv.Client(), apps
			p.o.Open = func(_ context.Context, l Line) (Tunnel, error) {
				return side{n.Up(t, key, l.Address, netip.MustParseAddrPort("192.0.2.9:20001")), make(chan wire.Addresses, 1)}, nil
			}
			h := p.start(t)
			h.againGone = 5 * time.Millisecond
			ctx, stop := context.WithCancel(t.Context())
			ended := make(chan error, 1)
			go func() { ended <- h.serve(ctx) }()
			defer func() {
				stop()
				<-ended
			}()
			if c.starts {
				select {
				case <-apps.ran:
				case <-time.After(10 * time.Second):
					t.Fatal("the apps do not start")
				}
				return
			}
			tick := time.NewTicker(5 * time.Millisecond)
			defer tick.Stop()
			for end := time.After(10 * time.Second); !h.off.Load(); {
				select {
				case <-tick.C:
					if h.wasTold() {
						apps.here.Store(true)
					}
				case <-end:
					t.Fatal("the apps were not turned off")
				}
			}
			select {
			case <-apps.ran:
				t.Error("the apps were started")
			default:
			}
			if !apps.stopped.Load() {
				t.Error("the app is still to run")
			}
			h.back()
			select {
			case <-apps.ran:
			case <-time.After(10 * time.Second):
				t.Error("a machine that is asked for again runs no apps")
			}
		})
	}
}
