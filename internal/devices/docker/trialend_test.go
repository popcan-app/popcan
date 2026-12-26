package docker

import (
	"encoding/json"
	"errors"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

// onSocket is a trialRig whose engine has a socket, as on a real machine.
func onSocket(t *testing.T) (r *trialRig, socket string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "trial")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	socket = filepath.Join(dir, "engine.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	r = newTrial(t)
	hs := httptest.NewUnstartedServer(r.f)
	_ = hs.Listener.Close()
	hs.Listener = l
	hs.Start()
	t.Cleanup(hs.Close)
	r.url = socket
	r.p = r.process()
	return r, socket
}

func (r *trialRig) guard() *fakeContainer {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	return r.f.containers["popcan-phone-trial"]
}

func TestATrialEndsWithoutTheProcessThatBeganIt(t *testing.T) {
	r, socket := onSocket(t)
	var order []string
	r.f.started = func(c *fakeContainer) { order = append(order, c.Name) }
	if err := r.p.StartOnTrial(t.Context(), "phone", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if len(order) != 3 || order[0] != "popcan-phone-trial" {
		t.Fatal("the phone ran before anything could end its trial:", order)
	}
	g := r.guard()
	if g == nil || len(g.Config.Cmd) != 3 || g.Config.Cmd[1] != "trial" || g.Config.HostConfig.NetworkMode != "none" || !slices.Equal(g.Config.HostConfig.CapDrop, []string{"ALL"}) || len(g.Config.HostConfig.CapAdd) != 0 {
		t.Fatalf("%+v", g)
	}
	if m := g.Config.HostConfig.Mounts; len(m) != 1 || m[0].Source != socket || m[0].Target != trialSocket {
		t.Fatalf("%+v", m)
	}
	job := g.Config.Cmd[2]
	p := r.process()
	over := make(chan error, 1)
	go func() { over <- p.awaitTrial(t.Context(), job, time.Millisecond) }()
	r.passes(10*time.Minute - time.Second)
	select {
	case err := <-over:
		t.Fatal("before its end:", err)
	case <-time.After(20 * time.Millisecond):
	}
	if !r.runs(t) {
		t.Fatal("stopped before its end")
	}
	r.passes(time.Second)
	if err := <-over; err != nil {
		t.Fatal(err)
	}
	if r.runs(t) || r.f.containers["popcan-phone-sidecar"].Status == "running" {
		t.Fatal("the phone runs on")
	}
	look(t, r.p)
	if r.guard() != nil || r.p.OnTrial("phone") {
		t.Fatal("something stays after the end")
	}
}

func TestWhatEndsATrialGoesWithTheTrial(t *testing.T) {
	for name, order := range map[string]func(p *Provider) error{
		"confirm": func(p *Provider) error { return p.ConfirmTrial(t.Context(), "phone") },
		"start":   func(p *Provider) error { return p.Start(t.Context(), "phone") },
		"stop":    func(p *Provider) error { return p.Stop(t.Context(), "phone") },
		"delete":  func(p *Provider) error { return p.Delete(t.Context(), "phone") },
	} {
		r, _ := onSocket(t)
		if err := r.p.StartOnTrial(t.Context(), "phone", time.Minute); err != nil || r.guard() == nil {
			t.Fatal(name, err)
		}
		if err := order(r.p); err != nil || r.guard() != nil || r.p.OnTrial("phone") {
			t.Fatal(name, "leaves what stops the phone later:", err)
		}
	}
}

func TestNoTrialWithoutWhatEndsIt(t *testing.T) {
	r, _ := onSocket(t)
	r.f.stopping = "popcan-phone-trial"
	if err := r.p.StartOnTrial(t.Context(), "phone", time.Minute); !errors.Is(err, devices.ErrUnavailable) || r.runs(t) || r.p.OnTrial("phone") {
		t.Fatal(err)
	}
}

func TestTheJobOfATrialIsReadStrictly(t *testing.T) {
	r := newTrial(t)
	for _, job := range []string{"", "{}", `{"id":"../x"}`} {
		if err := r.p.awaitTrial(t.Context(), job, time.Millisecond); !errors.Is(err, devices.ErrInvalid) {
			t.Error(job, err)
		}
	}
	b, err := json.Marshal(trialJob{"phone", trial{Boot: "before", Up: 1 << 60, Until: time.Now().Add(1 << 60)}})
	if err != nil || !strings.Contains(string(b), `"boot":"before"`) {
		t.Fatal(string(b), err)
	}
	if err := r.p.Start(t.Context(), "phone"); err != nil {
		t.Fatal(err)
	}
	if err := r.p.awaitTrial(t.Context(), string(b), time.Millisecond); err != nil || r.runs(t) {
		t.Fatal("a trial of before a restart:", err)
	}
}
