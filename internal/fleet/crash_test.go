package fleet

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
)

func TestAPhoneThatEndsByItselfHasFailed(t *testing.T) {
	m, p, _, _ := halfEnv(t)
	ctx := t.Context()
	want := func(what string, s devices.State, desired string) {
		t.Helper()
		if d, err := m.Get(ctx); err != nil || d.State != s || d.Desired != desired {
			t.Fatalf("%s: %s, desired %s (%v), want %s, desired %s", what, d.State, d.Desired, err, s, desired)
		}
	}
	end := func() {
		t.Helper()
		if err := p.Provider.Stop(ctx, PhoneID); err != nil {
			t.Fatal(err)
		}
	}
	end()
	want("before the server took the phone up again", devices.Stopped, desiredRunning)

	m.tick = 5 * time.Millisecond
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { m.Run(rctx); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(5 * time.Second); !m.resumed.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not resumed")
		}
	}
	want("resumed", devices.Running, desiredRunning)

	p.set(false, true)
	end()
	want("ended by itself", devices.Failed, desiredRunning)
	p.set(false, false)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	want("started by the owner", devices.Running, desiredRunning)
	p.onStop = func() {
		end()
		want("while it is being stopped", devices.Stopped, desiredStopped)
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	want("stopped by the owner", devices.Stopped, desiredStopped)
}

type stuckProvider struct{ *fake.Provider }

func (stuckProvider) Stop(context.Context, string) error { return devices.ErrUnavailable }

func TestAStopThatFailsLeavesThePhoneWanted(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	e.m.p = stuckProvider{e.p}
	if err := e.m.Stop(ctx); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(err)
	}
	if d, err := e.m.Get(ctx); err != nil || d.State != devices.Running || d.Desired != desiredRunning {
		t.Fatalf("%+v %v", d, err)
	}
}
