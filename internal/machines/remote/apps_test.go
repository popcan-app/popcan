package remote

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestWhatAHelperSaysOfItsAppsIsChecked(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	hash := strings.Repeat("0a", 32)
	good := `{"app":"demo","placement":1,"plan":"` + hash + `","state":"healthy","services":[{"service":"web","state":"healthy","since":"2026-01-01T00:00:00Z"}]}`
	h.answers(wire.AskApps, "["+good+"]")
	if list, err := p.Apps().State(t.Context()); err != nil || len(list) != 1 || list[0].Services[0].Service != "web" {
		t.Fatalf("%+v %v", list, err)
	}
	for name, said := range map[string]string{
		"twice":            "[" + good + "," + good + "]",
		"a path as a name": "[" + strings.Replace(good, `"demo"`, `"../demo"`, 1) + "]",
		"another state":    "[" + strings.Replace(good, `"healthy"`, `"hacked"`, 1) + "]",
		"another hash":     "[" + strings.Replace(good, hash, "<b>", 1) + "]",
		"another field":    "[" + strings.Replace(good, `"app"`, `"more":1,"app"`, 1) + "]",
		"a service twice":  "[" + strings.Replace(good, `[{`, `[{"service":"web","state":"healthy"},{`, 1) + "]",
		"no list":          `"demo"`,
	} {
		h.answers(wire.AskApps, said)
		if list, err := p.Apps().State(t.Context()); !errors.Is(err, run.ErrUnavailable) || list != nil {
			t.Errorf("%s: %+v %v", name, list, err)
		}
	}
	h.answers(wire.AskAppLogs, `[{"service":"web","text":"one\u001b[31m two"}]`)
	if l, err := p.Apps().Logs(t.Context(), "demo", "web", time.Time{}, 10); err != nil || len(l) != 1 || strings.Contains(l[0].Text, "\x1b") {
		t.Errorf("%+v %v", l, err)
	}
	if _, err := p.Apps().Logs(t.Context(), "demo", "db", time.Time{}, 10); !errors.Is(err, run.ErrUnavailable) {
		t.Errorf("the lines of another service: %v", err)
	}
	if _, err := p.Apps().Logs(t.Context(), "demo", "web", time.Time{}, 0); !errors.Is(err, run.ErrUnavailable) {
		t.Errorf("more lines than asked for: %v", err)
	}
}

func TestAnOrderAboutAnAppNamesOnlyThatApp(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	h.set(func() { h.place = 0 })
	h.refuses(run.ErrState)
	image := spec.Image{Source: "docker.io/example/web", Digest: "sha256:" + strings.Repeat("0a", 32)}
	if err := p.Apps().Sweep(t.Context(), []spec.Image{image, {Source: "docker.io/example/other", Tag: "1"}}); !errors.Is(err, run.ErrState) {
		t.Fatal(err)
	}
	if err := p.Apps().Stop(t.Context(), "demo", 7); !errors.Is(err, run.ErrState) {
		t.Fatal(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.given) != 2 || strings.Contains(string(h.given[0].Args), "other") || h.given[1].Placement != 7 {
		t.Fatalf("%+v", h.given)
	}
}

func TestWhatKeepsAnAppFromItsImagesIsSaid(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	h.set(func() { h.place = 0 })
	for _, why := range []error{run.ErrEngine, run.ErrHost, run.ErrRefused, run.ErrRegistry, run.ErrRegistryLimit} {
		h.refuses(why)
		if err := p.Apps().Stop(t.Context(), "demo", 7); !errors.Is(err, why) {
			t.Errorf("%v became %v", why, err)
		}
	}
}

func TestAStartThatWasEndedDoesNotArriveBehindTheStop(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	late, sent := sending(ctx, wire.AppStart)
	defer sent()
	stop()
	if late.Err() != nil {
		t.Fatal("the order is dropped on its way")
	}
	if phone, _ := sending(ctx, wire.PhoneStart); phone.Err() == nil {
		t.Fatal("an order about the phone is held as well")
	}
	select {
	case <-late.Done():
	case <-time.After(2 * settles):
		t.Fatal("the order is sent for ever")
	}
}

func TestConnectionsToAppsEndWithTheirMachine(t *testing.T) {
	t.Parallel()
	_, p := newHelper(t)
	near, far := net.Pipe()
	defer func() { _ = far.Close() }()
	p.doors[&doorConn{Conn: near, p: p}] = struct{}{}
	p.unheard(time.Now())
	if len(p.doors) != 1 {
		t.Fatal("a short cut ended it")
	}
	p.HangUp()
	if _, err := near.Write([]byte("x")); err == nil || len(p.doors) != 0 {
		t.Fatal("it waits for a machine that is away:", err)
	}
}
