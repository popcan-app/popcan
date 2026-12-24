package netapply_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
)

func TestTheGateTakesADeclaredExit(t *testing.T) {
	const shop = "com.example.shop"
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{shop}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := t.Context()
	id := e.exit(t)
	if _, err := e.n.ChangeExit(ctx, id, network.ExitChange{Country: new("DE")}); err != nil {
		t.Fatal(err)
	}
	wishes := map[string]netapply.Wish{shop: {Wish: routing.Wish{Country: "DE"}}}
	e.o.Declared = func() map[string]netapply.Wish { return wishes }
	a := netapply.New(e.o)
	if e.n.Allowed(fleet.PhoneID, id) {
		t.Fatal("an exit nothing uses is open")
	}
	early := false
	e.sc.mu.Lock()
	e.sc.onPut = func() { early = e.n.Allowed(fleet.PhoneID, id) }
	e.sc.mu.Unlock()
	if err := a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.sc.last().Apps; len(got) != 1 || got[0].Exit != id {
		t.Fatalf("%+v", got)
	}
	if !early || !e.n.Allowed(fleet.PhoneID, id) {
		t.Fatal("the plan sends an app to an exit the gate refuses")
	}
	if e.n.Allowed(fleet.PhoneID, "wg-other") {
		t.Fatal("another exit is open")
	}
	if err := e.n.SetAppExit(ctx, shop, routing.ExitDirect); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if e.n.Allowed(fleet.PhoneID, id) {
		t.Fatal("the exit stays open after the owner chose another way")
	}
	if err := e.n.SetAppExit(ctx, shop, network.ExitDefault); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(ctx); err != nil || !e.n.Allowed(fleet.PhoneID, id) {
		t.Fatal("not open again", err)
	}
	wishes = nil
	if err := a.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if e.n.Allowed(fleet.PhoneID, id) {
		t.Fatal("the exit stays open after its declaration is gone")
	}
}

func TestTheGateFollowsDeclarationsWithoutAPhone(t *testing.T) {
	const shop = "com.example.shop"
	e := newEnv(t, allFeatures, nil, deviceapi.NetAvailable{Redirect: true, DNS: true})
	e.fleet.mu.Lock()
	e.fleet.dev = nil
	e.fleet.mu.Unlock()
	id := e.exit(t)
	if _, err := e.n.ChangeExit(t.Context(), id, network.ExitChange{Country: new("DE")}); err != nil {
		t.Fatal(err)
	}
	var wishes atomic.Pointer[map[string]netapply.Wish]
	wishes.Store(&map[string]netapply.Wish{shop: {Wish: routing.Wish{Country: "DE"}}})
	e.o.Declared = func() map[string]netapply.Wish { return *wishes.Load() }
	a := netapply.New(e.o)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); a.WatchChoices(ctx, 5*time.Millisecond) }()
	t.Cleanup(func() { stop(); <-done })
	wait := func(want bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); e.n.Allowed(fleet.PhoneID, id) != want; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("the gate did not become %v", want)
			}
		}
	}
	wait(true)
	wishes.Store(&map[string]netapply.Wish{})
	wait(false)
}

func TestTheGateKeepsTheNewestChoice(t *testing.T) {
	const shop = "com.example.shop"
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{shop}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	id := e.exit(t)
	if _, err := e.n.ChangeExit(t.Context(), id, network.ExitChange{Country: new("DE")}); err != nil {
		t.Fatal(err)
	}
	var a *netapply.Applier
	var first atomic.Bool
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	applied := make(chan error, 1)
	finished := make(chan struct{})
	e.o.Declared = func() map[string]netapply.Wish {
		if first.CompareAndSwap(false, true) {
			stop()
			if err := e.n.SetAppExit(t.Context(), shop, routing.ExitDirect); err != nil {
				t.Error(err)
			}
			go func() { applied <- a.Apply(t.Context()); close(finished) }()
			select {
			case <-finished:
			case <-time.After(200 * time.Millisecond):
			}
		}
		return map[string]netapply.Wish{shop: {Wish: routing.Wish{Country: "DE"}}}
	}
	a = netapply.New(e.o)
	a.WatchChoices(ctx, time.Hour)
	if err := <-applied; err != nil {
		t.Fatal(err)
	}
	if e.n.Allowed(fleet.PhoneID, id) {
		t.Fatal("an older choice opened the exit again")
	}
}
