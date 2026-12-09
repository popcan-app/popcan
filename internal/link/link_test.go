package link

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/relay"
	"github.com/popcan-app/contracts/sign"

	"github.com/popcan-app/popcan/internal/store"
)

const hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type fakeFetch struct {
	ticketCalls   int
	bundle, state []byte
	err           error
	stateCalls    int
	assets        map[string][]byte
	assetCalls    int
	assetErr      error
	assetGate     chan struct{}
	since         int64
	onState       func()
}

func (f *fakeFetch) Bundle(_ context.Context, _ string, since int64) ([]byte, error) {
	f.since = since
	return f.bundle, f.err
}

func (f *fakeFetch) State(_ context.Context, _ string, _ sign.Signer) ([]byte, error) {
	f.stateCalls++
	if f.onState != nil {
		f.onState()
	}
	return f.state, f.err
}

func (f *fakeFetch) Asset(ctx context.Context, a bundle.Asset, _ int64) ([]byte, error) {
	f.assetCalls++
	if f.assetGate != nil {
		select {
		case <-f.assetGate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	if f.assetErr != nil {
		return nil, f.assetErr
	}
	raw, ok := f.assets[a.SHA256]
	if !ok {
		return nil, ErrFetch
	}
	return raw, nil
}

func (f *fakeFetch) Delete(context.Context, string, sign.Signer) error { return f.err }
func (f *fakeFetch) Export(context.Context, string, sign.Signer, []byte) error {
	return f.err
}

func (f *fakeFetch) ExportRead(context.Context, string, sign.Signer) ([]byte, error) {
	return nil, f.err
}

func (f *fakeFetch) Merge(context.Context, string, sign.Signer, sign.Signer, []byte) error {
	return f.err
}

func (f *fakeFetch) RelayTicket(_ context.Context, _ string, key ed25519.PrivateKey) (relay.TicketResponse, error) {
	f.ticketCalls++
	return relay.TicketResponse{Ticket: hex.EncodeToString(key.Public().(ed25519.PublicKey))}, f.err
}

type fakeIdentity struct{ id *id.Identity }

func (f fakeIdentity) Signer(context.Context) (sign.Signer, error) {
	if f.id == nil {
		return nil, ErrNoIdentity
	}
	return f.id, nil
}

func asset(name string) bundle.Asset {
	return bundle.Asset{SHA256: hashA, Size: 100, URL: "https://assets.example.test/" + name}
}

func catalog() []bundle.Achievement {
	mk := func(slug, cat string, tier int, hidden, retired bool) bundle.Achievement {
		return bundle.Achievement{
			Slug: slug, Version: 1, Category: cat, Tier: tier, Hidden: hidden, Retired: retired,
			Texts:      map[string]bundle.Text{"en": {Title: "T " + slug, Description: "D " + slug}, "de": {Title: "DE " + slug, Description: "DE"}},
			Rule:       bundle.Rule{Kind: bundle.RuleSum, Metric: "devices.count", Target: 10},
			Colors:     bundle.Colors{Base: "#ffffff", Ink: "#000000", Tab: bundle.TabMetal, Accent: "#06d6a0"},
			CanTexture: asset(slug + ".webp"),
			TabIcon:    "M4 4h16v16H4z",
		}
	}
	return []bundle.Achievement{
		mk("devices.first", "devices", 1, false, false),
		mk("devices.fleet", "devices", 3, false, false),
		mk("agents.secret", "agents", 4, true, false),
		mk("agents.old", "agents", 2, false, true),
		mk("agents.oldwon", "agents", 2, false, true),
	}
}

func sampleBundle(version int64) bundle.Bundle {
	b := contractstest.Bundle(version)
	now := contractstest.Epoch()
	b.Catalog = catalog()
	b.News = []bundle.News{
		{ID: "old", Severity: bundle.SeverityInfo, PublishAt: now.Add(-48 * time.Hour), Texts: map[string]bundle.NewsText{"en": {Title: "Old", Body: "b"}}},
		{ID: "new", Severity: bundle.SeverityWarning, PublishAt: now.Add(-time.Hour), Texts: map[string]bundle.NewsText{"en": {Title: "New", Body: "b"}}},
		{ID: "pin", Severity: bundle.SeverityInfo, PublishAt: now.Add(-72 * time.Hour), Pinned: true, Texts: map[string]bundle.NewsText{"en": {Title: "Pinned", Body: "b"}}},
		{ID: "future", Severity: bundle.SeverityInfo, PublishAt: now.Add(time.Hour), Texts: map[string]bundle.NewsText{"en": {Title: "Future", Body: "b"}}},
		{ID: "expired", Severity: bundle.SeverityInfo, PublishAt: now.Add(-72 * time.Hour), ExpiresAt: now.Add(-time.Minute), Texts: map[string]bundle.NewsText{"en": {Title: "Gone", Body: "b"}}},
		{ID: "beta", Severity: bundle.SeverityInfo, PublishAt: now.Add(-time.Hour), Audience: bundle.Audience{Channels: []string{"beta"}}, Texts: map[string]bundle.NewsText{"en": {Title: "Beta", Body: "b"}}},
	}
	b.Support.Regions = []bundle.SupportRegion{
		{Region: "eu", Currency: "EUR", OneTime: []int64{500, 1500}, Monthly: []int64{300}},
		{Region: bundle.AnyRegion, Currency: "USD", OneTime: []int64{500}, Monthly: []int64{300, 500}},
	}
	return b
}

func seal(t *testing.T, doc bundle.Document) []byte {
	t.Helper()
	raw, err := contractstest.Seal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type rig struct {
	svc   *Service
	fetch *fakeFetch
	sw    *Switches
	me    *id.Identity
	st    *store.Store
}

func setup(t *testing.T, withRoot bool) rig {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "popcan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	me, err := contractstest.Identity(1)
	if err != nil {
		t.Fatal(err)
	}
	sw := &Switches{Enabled: true, News: true, Achievements: true, Hosting: true, Portal: "https://portal.example.test"}
	f := &fakeFetch{}
	opt := Options{Q: st.Q, Fetch: f, Identity: fakeIdentity{me}, Switches: func(context.Context) Switches { return *sw }, Now: contractstest.Epoch}
	if withRoot {
		opt.Root = contractstest.Public(contractstest.RootKey())
	}
	return rig{svc: New(opt), fetch: f, sw: sw, me: me, st: st}
}

func (r rig) state(t *testing.T, revision int64) []byte {
	s := contractstest.State(r.me.ID(), revision)
	s.Unlocks = []bundle.Unlock{{Slug: "agents.oldwon", At: "2026-11-01", Source: bundle.SourceStats}, {Slug: "agents.secret", At: "2026-12-01", Source: bundle.SourceRetro}, {Slug: "devices.first", At: "2026-11-30", Source: bundle.SourceStats}}
	s.Progress = []bundle.Progress{{Slug: "devices.fleet", Current: 4, Target: 10}}
	s.Rarity = []bundle.Rarity{{Slug: "devices.first", BasisPoints: 4200}, {Slug: "devices.fleet", BasisPoints: 0, New: true}}
	s.Instances = 2
	s.Support = bundle.SupportStatus{OneTimeAt: "2026-11-30", Subscription: bundle.SubscriptionActive, Months: 3}
	return seal(t, s)
}

func TestRefreshAndViews(t *testing.T) {
	r := setup(t, true)
	ctx := t.Context()
	r.fetch.bundle = seal(t, sampleBundle(3))
	r.fetch.state = r.state(t, 5)
	if err := r.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}

	news := r.svc.News(ctx, "en", FilterAll)
	var got []string
	for _, n := range news.Items {
		got = append(got, n.ID)
	}
	if want := []string{"pin", "new", "old"}; !equal(got, want) {
		t.Fatalf("news order %v, want %v", got, want)
	}
	if news.Unread != 3 {
		t.Fatalf("unread %d", news.Unread)
	}
	if err := r.svc.MarkRead(ctx, "new"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.MarkRead(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mark unknown: %v", err)
	}
	if n := r.svc.News(ctx, "en", FilterAll); n.Unread != 2 || !n.Items[1].Read {
		t.Fatalf("after read: %+v", n)
	}

	a := r.svc.Achievements(ctx, "de")
	got = got[:0]
	for _, it := range a.Items {
		got = append(got, it.Slug)
	}
	if want := []string{"agents.oldwon", "agents.secret", "devices.first", "devices.fleet"}; !equal(got, want) {
		t.Fatalf("achievements %v, want %v", got, want)
	}
	if !a.Identity || a.Unlocked != 3 || a.Points != 10+25+100 || a.MaxPoints != 10+25+50+100 || a.Instances != 2 {
		t.Fatalf("summary %+v", a)
	}
	first := a.Items[2]
	if first.Title != "DE devices.first" || first.Tier != "bronze" || first.RarityBP != 4200 || first.Current != 10 {
		t.Fatalf("first %+v", first)
	}
	if fleet := a.Items[3]; fleet.Current != 4 || fleet.Unlocked || !fleet.RarityNew || fleet.Tier != "gold" {
		t.Fatalf("fleet %+v", fleet)
	}
	if secret := a.Items[1]; secret.Hidden || secret.Title == "" {
		t.Fatalf("unlocked hidden achievement should show: %+v", secret)
	}

	sup := r.svc.Support(ctx)
	if sup.SiteURL == "" || len(sup.Regions) != 2 || sup.Regions[0].Region != bundle.AnyRegion || sup.Months != 3 || sup.Subscription != "active" {
		t.Fatalf("support %+v", sup)
	}

	fresh := New(r.svc.opt)
	if fresh.Status(ctx).BundleVersion != 3 || len(fresh.Achievements(ctx, "en").Items) != 4 {
		t.Fatal("stored documents not reloaded")
	}
}

func TestHiddenStaysHiddenWithoutUnlock(t *testing.T) {
	r := setup(t, true)
	r.svc.opt.Identity = nil
	r.fetch.bundle = seal(t, sampleBundle(1))
	if err := r.svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	a := r.svc.Achievements(t.Context(), "en")
	if a.Identity || a.Points != 0 || r.fetch.stateCalls != 0 {
		t.Fatalf("no identity: %+v calls %d", a, r.fetch.stateCalls)
	}
	for _, it := range a.Items {
		if it.Slug == "agents.secret" && (!it.Hidden || it.Title != "" || it.Description != "") {
			t.Fatalf("hidden leaked: %+v", it)
		}
		if it.Slug == "agents.old" || it.Slug == "agents.oldwon" {
			t.Fatalf("retired shown: %s", it.Slug)
		}
	}
}

func TestSwitchesOff(t *testing.T) {
	r := setup(t, true)
	r.fetch.bundle = seal(t, sampleBundle(1))
	if err := r.svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name                   string
		sw                     Switches
		news, achieve, support bool
	}{
		{"all off", Switches{}, true, true, true},
		{"master off keeps nothing", Switches{News: true, Achievements: true}, true, true, true},
		{"news off", Switches{Enabled: true, Achievements: true, Hosting: true}, true, false, false},
		{"achievements off", Switches{Enabled: true, News: true, Hosting: true}, false, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			*r.sw = tc.sw
			if n := r.svc.News(t.Context(), "en", FilterAll); n.Off != tc.news || (n.Off && len(n.Items) != 0) {
				t.Fatalf("news %+v", n)
			}
			if a := r.svc.Achievements(t.Context(), "en"); a.Off != tc.achieve || (a.Off && len(a.Items) != 0) {
				t.Fatalf("achievements %+v", a)
			}
			if s := r.svc.Support(t.Context()); s.Off != tc.support {
				t.Fatalf("support %+v", s)
			}
		})
	}
	*r.sw = Switches{}
	r.fetch.err = errors.New("must not be called")
	if err := r.svc.Refresh(t.Context()); !errors.Is(err, ErrOff) {
		t.Fatalf("refresh while off: %v", err)
	}
}

func TestRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("unpinned", func(t *testing.T) {
		r := setup(t, false)
		r.fetch.bundle = seal(t, sampleBundle(1))
		if err := r.svc.Refresh(ctx); !errors.Is(err, ErrUnpinned) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("rollback", func(t *testing.T) {
		r := setup(t, true)
		r.fetch.bundle = seal(t, sampleBundle(5))
		if err := r.svc.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		r.fetch.bundle = seal(t, sampleBundle(4))
		if err := r.svc.Refresh(ctx); !errors.Is(err, ErrRollback) {
			t.Fatalf("got %v", err)
		}
		if s := r.svc.Status(ctx); s.BundleVersion != 5 || s.LastError != "rollback" {
			t.Fatalf("status %+v", s)
		}
	})
	t.Run("state rollback", func(t *testing.T) {
		r := setup(t, true)
		r.fetch.bundle = seal(t, sampleBundle(1))
		r.fetch.state = r.state(t, 9)
		if err := r.svc.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		r.fetch.state = r.state(t, 8)
		if err := r.svc.Refresh(ctx); !errors.Is(err, ErrRollback) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("state for another id", func(t *testing.T) {
		r := setup(t, true)
		other, _ := contractstest.Identity(2)
		r.fetch.bundle = seal(t, sampleBundle(1))
		r.fetch.state = seal(t, contractstest.State(other.ID(), 1))
		if err := r.svc.Refresh(ctx); !errors.Is(err, ErrDocument) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("forged signature", func(t *testing.T) {
		r := setup(t, true)
		env, err := bundle.DecodeEnvelope(seal(t, sampleBundle(1)))
		if err != nil {
			t.Fatal(err)
		}
		env.Signature[0] ^= 1
		forged, err := env.Encode()
		if err != nil {
			t.Fatal(err)
		}
		r.fetch.bundle = forged
		if err := r.svc.Refresh(ctx); !errors.Is(err, ErrDocument) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("state served as bundle", func(t *testing.T) {
		r := setup(t, true)
		r.fetch.bundle = r.state(t, 1)
		if err := r.svc.Refresh(ctx); !errors.Is(err, ErrDocument) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("garbage", func(t *testing.T) {
		r := setup(t, true)
		r.fetch.bundle = []byte("{not json")
		if err := r.svc.Refresh(ctx); !errors.Is(err, ErrDocument) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		r := setup(t, true)
		r.fetch.err = errors.New("dial")
		if err := r.svc.Refresh(ctx); !errors.Is(err, ErrFetch) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestForget(t *testing.T) {
	r := setup(t, true)
	r.fetch.bundle = seal(t, sampleBundle(2))
	if err := r.svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := r.svc.Status(t.Context()); s.BundleVersion != 0 {
		t.Fatalf("status %+v", s)
	}
}

func FuzzOpenBundle(f *testing.F) {
	raw, err := contractstest.Seal(sampleBundle(1))
	if err != nil {
		f.Fatal(err)
	}
	f.Add(raw)
	f.Add([]byte("{}"))
	f.Add([]byte(`{"kind":"bundle","payload":"e30=","signature":"","cert":{}}`))
	svc := New(Options{Root: contractstest.Public(contractstest.RootKey()), Now: contractstest.Epoch})
	f.Fuzz(func(t *testing.T, in []byte) {
		b, err := svc.openBundle(in)
		if err == nil && b.Validate() != nil {
			t.Fatal("opened an invalid bundle")
		}
	})
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
