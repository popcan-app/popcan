package wallet

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeLooker struct {
	mu    sync.Mutex
	looks map[string]WalletLook
	calls []string
}

func (f *fakeLooker) Look(_ context.Context, pkg string, user int) (WalletLook, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("%s@%d", pkg, user))
	l, ok := f.looks[pkg]
	if !ok {
		return WalletLook{}, errors.New("no such app")
	}
	return l, nil
}

func (f *fakeLooker) set(pkg string, l WalletLook) {
	f.mu.Lock()
	f.looks[pkg] = l
	f.mu.Unlock()
}

func (f *fakeLooker) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

const (
	ikiIcon  = "asset:1111111111111111111111111111111111111111111111111111111111111111"
	shopIcon = "asset:2222222222222222222222222222222222222222222222222222222222222222"
)

func lookSvc(t *testing.T) (*Service, *fakeLooker, *time.Time) {
	s, now := newSvc(t)
	f := &fakeLooker{looks: map[string]WalletLook{
		"lt.iki.app":       {Icon: ikiIcon, Color: "#0b6e4f", From: "theme"},
		"com.example.shop": {Icon: shopIcon, Color: "#e30613", From: "icon"},
	}}
	s.SetLooker(f)
	return s, f, now
}

func withPackage(k Keyed, pkg string) Keyed {
	k.Package = &pkg
	k.Profile = 10
	return k
}

func TestCardTakesItsAppLookAndOffersInheritIt(t *testing.T) {
	ctx := context.Background()
	s, f, _ := lookSvc(t)
	c, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "lt.iki.app"), agent)
	if err != nil {
		t.Fatal(err)
	}
	if c.Item.Look == nil || *c.Item.Look != (WalletLook{Icon: ikiIcon, Color: "#0b6e4f", From: "theme"}) {
		t.Fatalf("look %+v", c.Item.Look)
	}
	if f.calls[0] != "lt.iki.app@10" {
		t.Fatalf("calls %v", f.calls)
	}
	o, err := s.SetOffers(ctx, agentOwner, "iki", []Keyed{offer("o1", "Coffee -50%")}, agent)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, o.IDs["o1"])
	if got.Look == nil || got.Look.Icon != ikiIcon || got.Look.Color != "#0b6e4f" {
		t.Fatalf("offer look %+v", got.Look)
	}
	if f.count() != 1 {
		t.Fatalf("offers asked the device: %v", f.calls)
	}
	in := withPackage(card("iki"), "lt.iki.app")
	in.Balance = "42"
	if _, err := s.Upsert(ctx, agentOwner, in, agent); err != nil || f.count() != 1 {
		t.Fatalf("a refresh with the same package looked again: %v %v", f.calls, err)
	}
}

func TestLookFollowsThePackageAndRefreshes(t *testing.T) {
	ctx := context.Background()
	s, f, now := lookSvc(t)
	c, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "lt.iki.app"), agent)
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.SetOffers(ctx, agentOwner, "iki", []Keyed{offer("o1", "Coffee")}, agent)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "com.example.shop"), agent)
	if err != nil || moved.Item.Look == nil || moved.Item.Look.Icon != shopIcon {
		t.Fatalf("%+v %v", moved.Item.Look, err)
	}
	if got, _ := s.Get(ctx, o.IDs["o1"]); got.Look == nil || got.Look.Icon != shopIcon {
		t.Fatalf("offer kept the old look %+v", got.Look)
	}
	gone, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "com.example.gone"), agent)
	if err != nil || gone.Item.Look != nil {
		t.Fatalf("a look of another app stayed: %+v %v", gone.Item.Look, err)
	}
	if got, _ := s.Get(ctx, o.IDs["o1"]); got.Look != nil {
		t.Fatalf("an offer kept the look of another app: %+v", got.Look)
	}
	if _, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "lt.iki.app"), agent); err != nil {
		t.Fatal(err)
	}
	if n, err := s.RefreshLooks(ctx, 10); err != nil || n != 0 {
		t.Fatalf("refreshed a fresh look: %d %v", n, err)
	}
	f.set("lt.iki.app", WalletLook{Icon: ikiIcon, Color: "#123456", From: "icon"})
	before := s.Changes()
	*now = now.Add(LookEvery + time.Minute)
	if n, err := s.RefreshLooks(ctx, 10); err != nil || n != 1 {
		t.Fatalf("refresh %d %v", n, err)
	}
	if got, _ := s.Get(ctx, c.Item.ID); got.Look == nil || got.Look.Color != "#123456" {
		t.Fatalf("not refreshed %+v", got.Look)
	}
	if s.Changes() == before {
		t.Fatal("a refreshed look did not change the stamp")
	}
}

func TestFailedLookIsRetriedByTheRefresh(t *testing.T) {
	ctx := context.Background()
	s, f, now := lookSvc(t)
	c, err := s.Upsert(ctx, agentOwner, withPackage(card("x"), "com.example.later"), agent)
	if err != nil || c.Item.Look != nil {
		t.Fatalf("%+v %v", c.Item.Look, err)
	}
	if _, err := s.Upsert(ctx, agentOwner, withPackage(card("x"), "com.example.later"), agent); err != nil || f.count() != 1 {
		t.Fatalf("a failed look was asked again on the next write: %v %v", f.calls, err)
	}
	f.set("com.example.later", WalletLook{Icon: shopIcon, Color: "#e30613", From: "icon"})
	if n, err := s.RefreshLooks(ctx, 10); err != nil || n != 0 {
		t.Fatalf("a failed look was retried at once: %d %v", n, err)
	}
	*now = now.Add(LookRetry + time.Minute)
	if n, err := s.RefreshLooks(ctx, 10); err != nil || n != 1 {
		t.Fatalf("a failed look waited for the refresh period: %d %v", n, err)
	}
	f.set("com.example.later", WalletLook{})
	*now = now.Add(LookEvery + time.Minute)
	if n, _ := s.RefreshLooks(ctx, 10); n != 0 {
		t.Fatal("an empty look counted")
	}
	if got, _ := s.Get(ctx, c.Item.ID); got.Look == nil || got.Look.Icon != shopIcon {
		t.Fatalf("a failed refresh dropped the look %+v", got.Look)
	}
	if n, _ := s.RefreshLooks(ctx, 10); n != 0 || f.count() != 3 {
		t.Fatalf("a failed refresh was retried at once: %v", f.calls)
	}
}

func TestLookIconsCountAsUsedAssets(t *testing.T) {
	ctx := context.Background()
	s, _, _ := lookSvc(t)
	if _, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "lt.iki.app"), agent); err != nil {
		t.Fatal(err)
	}
	data, err := s.st.Q.WalletAssetData(ctx)
	if err != nil || len(data) != 1 || !strings.Contains(data[0], ikiIcon) {
		t.Fatalf("%q %v", data, err)
	}
}

func TestNoLookerNoLook(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	c, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "lt.iki.app"), agent)
	if err != nil || c.Item.Look != nil {
		t.Fatalf("%+v %v", c.Item.Look, err)
	}
	if n, err := s.RefreshLooks(ctx, 10); n != 0 || err != nil {
		t.Fatal(n, err)
	}
}

func TestItemsFromBeforeLooksGetOneFromTheRefresh(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	c, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "lt.iki.app"), agent)
	if err != nil || c.Item.Look != nil {
		t.Fatalf("%+v %v", c.Item.Look, err)
	}
	s.SetLooker(&fakeLooker{looks: map[string]WalletLook{"lt.iki.app": {Icon: ikiIcon, Color: "#0b6e4f"}}})
	*now = now.Add(time.Minute)
	if n, err := s.RefreshLooks(ctx, 10); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if got, _ := s.Get(ctx, c.Item.ID); got.Look == nil || got.Look.Icon != ikiIcon {
		t.Fatalf("%+v", got.Look)
	}
}

func TestAStaleLookDoesNotOverwriteANewerPackage(t *testing.T) {
	ctx := context.Background()
	s, f, _ := lookSvc(t)
	c, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "lt.iki.app"), agent)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := s.st.Q.WalletGet(ctx, c.Item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(ctx, agentOwner, withPackage(card("iki"), "com.example.shop"), agent); err != nil {
		t.Fatal(err)
	}
	f.set("lt.iki.app", WalletLook{Icon: ikiIcon, Color: "#123456"})
	s.lookUp(ctx, f, stale)
	if got, _ := s.Get(ctx, c.Item.ID); got.Look == nil || got.Look.Icon != shopIcon {
		t.Fatalf("a slow look of the old app won: %+v", got.Look)
	}
}

func TestOffersOfTheCardsAppAreNotReadAgain(t *testing.T) {
	ctx := context.Background()
	s, f, now := lookSvc(t)
	f.set(greenleaf, WalletLook{Color: "#006633"})
	f.set("lt.other", WalletLook{Color: "#aa0000"})
	offers := weekly(3, "w1")
	for i := range offers {
		offers[i] = withPackage(offers[i], greenleaf)
	}
	offers = append(offers, withPackage(offer("x", "X"), "lt.other"), withPackage(offer("y", "Y"), "lt.other"))
	id := draw(t, s, drawn(shopCard("card", "1"), offers...))["card"]
	if n := f.count(); n != 2 {
		t.Fatal("two apps were read", n, "times")
	}
	l, err := s.List(ctx, KindOffer, id, "", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range l.Items {
		if want := map[string]string{greenleaf: "#006633", "lt.other": "#aa0000"}[it.Package]; it.Look == nil || it.Look.Color != want {
			t.Errorf("%s: %+v", it.Key, it.Look)
		}
	}
	*now = now.Add(LookEvery + time.Hour)
	if n, err := s.RefreshLooks(ctx, 50); err != nil || n != 3 {
		t.Fatal(n, err)
	}
}
