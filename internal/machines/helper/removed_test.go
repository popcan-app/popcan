package helper

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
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
	if !h.wasRemoved(t.Context()) {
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
		if h.wasRemoved(t.Context()) {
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
