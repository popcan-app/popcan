package portal_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/export"
	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/ingest"
	"github.com/popcan-app/contracts/sign"

	"github.com/popcan-app/popcan/internal/link"
	"github.com/popcan-app/popcan/internal/link/assets"
	"github.com/popcan-app/popcan/internal/link/portal"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

type recorder struct {
	next http.RoundTripper
	n    atomic.Int64
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.n.Add(1)
	return r.next.RoundTrip(req)
}

type ident struct{ id *id.Identity }

func (i ident) Signer(context.Context) (sign.Signer, error) { return i.id, nil }

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type world struct {
	edge   *contractstest.Edge
	svc    *link.Service
	rec    *recorder
	sw     *link.Switches
	me     *id.Identity
	clock  *clock
	shas   []string
	assets map[string][]byte
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{clock: &clock{t: contractstest.Epoch()}, assets: map[string][]byte{}}
	w.edge = contractstest.NewEdge(contractstest.Config{Now: w.clock.now})
	mux := http.NewServeMux()
	mux.Handle("/", w.edge)
	mux.HandleFunc("GET /assets/{name}", func(rw http.ResponseWriter, r *http.Request) {
		raw, ok := w.assets[r.PathValue("name")]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write(raw)
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)

	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cache, err := assets.Open(assets.Options{Dir: t.TempDir(), Now: w.clock.now})
	if err != nil {
		t.Fatal(err)
	}
	w.me, err = contractstest.Identity(1)
	if err != nil {
		t.Fatal(err)
	}
	client := portal.New(w.clock.now)
	w.rec = &recorder{next: srv.Client().Transport}
	client.HTTP.Transport = w.rec
	w.sw = &link.Switches{Enabled: true, News: true, Achievements: true, Hosting: true, Portal: srv.URL}
	w.svc = link.New(link.Options{
		Q: st.Q, Root: contractstest.Public(contractstest.RootKey()), Fetch: client, Identity: ident{w.me}, Assets: cache,
		Switches: func(context.Context) link.Switches { return *w.sw }, Now: w.clock.now,
	})

	b := contractstest.Bundle(2)
	for i, name := range []string{"news", "preview", "logo"} {
		raw := append([]byte("\x89PNG\r\n\x1a\n"), name...)
		sum := sha256.Sum256(raw)
		sha := hex.EncodeToString(sum[:])
		w.assets[sha] = raw
		w.shas = append(w.shas, sha)
		a := &bundle.Asset{SHA256: sha, Size: int64(len(raw)), URL: srv.URL + "/assets/" + sha}
		switch i {
		case 0:
			b.News = []bundle.News{{ID: "n1", Severity: bundle.SeverityInfo, PublishAt: contractstest.Epoch().Add(-time.Hour), Texts: map[string]bundle.NewsText{"en": {Title: "T", Body: "B"}}, Image: a}}
		case 1:
			b.Catalog = []bundle.Achievement{{
				Slug: "devices.first", Version: 1, Category: "devices", Tier: 1,
				Texts:      map[string]bundle.Text{"en": {Title: "T", Description: "D"}},
				Rule:       bundle.Rule{Kind: bundle.RuleSum, Metric: "devices.count", Target: 1},
				Colors:     bundle.Colors{Base: "#ffffff", Ink: "#000000", Tab: bundle.TabMetal, Accent: "#06d6a0"},
				CanTexture: bundle.Asset{SHA256: strings.Repeat("cd", 32), Size: 10, URL: srv.URL + "/assets/texture"},
				Preview:    a, TabIcon: "M4 4h16v16H4z",
			}}
		case 2:
			b.Providers = []bundle.Provider{{
				Slug: "example-cloud", Region: "eu", Sort: 10, Logo: a,
				Texts: map[string]bundle.ProviderText{"en": {Description: "D"}},
				Plans: []bundle.Plan{{ID: "a2", CPU: 2, RAMMB: 4096, DiskGB: 40, DiskKind: "nvme", TrafficTB: 20, Location: "Example City", PriceMinor: 499, Currency: "EUR", Period: "month", Sort: 1}},
			}}
		}
	}
	raw, err := contractstest.Seal(b)
	if err != nil {
		t.Fatal(err)
	}
	w.edge.SetBundle(b.Version, raw)
	st1, err := contractstest.Seal(contractstest.State(w.me.ID(), 1))
	if err != nil {
		t.Fatal(err)
	}
	w.edge.SetState(w.me.ID(), st1)
	return w
}

func TestLinkAgainstFakeEdge(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	if err := w.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if a := w.svc.Achievements(ctx, "en"); !a.Identity || len(a.Items) != 1 {
		t.Fatalf("achievements %+v", a)
	}
	if err := w.svc.Refresh(ctx); err != nil {
		t.Fatalf("not modified: %v", err)
	}
	for _, sha := range w.shas {
		raw, ct, err := w.svc.Asset(ctx, sha)
		if err != nil || ct != "image/png" || !bytes.Equal(raw, w.assets[sha]) {
			t.Fatalf("asset %s: %v", sha[:8], err)
		}
	}
	h := w.svc.Hosting(ctx, "en", link.SortPopular)
	res, err := w.rec.next.RoundTrip(httptest.NewRequestWithContext(ctx, http.MethodGet, h.Providers[0].Plans[0].Href, nil))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("redirect without referral: %d", res.StatusCode)
	}
}

func TestAssetTampering(t *testing.T) {
	tests := []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"flipped byte", func(b []byte) []byte { c := bytes.Clone(b); c[len(c)-1] ^= 1; return c }},
		{"truncated", func(b []byte) []byte { return b[:len(b)-1] }},
		{"oversized", func(b []byte) []byte { return append(bytes.Clone(b), make([]byte, 1<<20)...) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			if err := w.svc.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			sha := w.shas[1]
			w.assets[sha] = tc.mutate(w.assets[sha])
			if _, _, err := w.svc.Asset(t.Context(), sha); !errors.Is(err, link.ErrDocument) {
				t.Fatalf("tampered asset: %v", err)
			}
		})
	}
}

func TestIdentityActions(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	if err := w.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := w.svc.ReadExport(ctx); !errors.Is(err, link.ErrNotFound) {
		t.Fatalf("read before request: %v", err)
	}
	if _, err := w.svc.RequestExport(ctx); err != nil {
		t.Fatal(err)
	}
	reqs := w.edge.Requests()
	if len(reqs) != 1 || reqs[0].Kind != "export" || reqs[0].ID != w.me.ID() {
		t.Fatalf("requests %+v", reqs)
	}
	recipient, err := export.DecodeRequest(reqs[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	w.clock.add(time.Second)
	if _, err := w.svc.ReadExport(ctx); !errors.Is(err, link.ErrNotFound) {
		t.Fatalf("pending export: %v", err)
	}
	if s := w.svc.Status(ctx); s.ExportRequestedAt != contractstest.Epoch().Unix() {
		t.Fatalf("status %+v", s)
	}

	other, _ := contractstest.Identity(2)
	foreign, err := contractstest.SealExport(other.ID(), recipient, []byte(`{"x":1}`), w.clock.now())
	if err != nil {
		t.Fatal(err)
	}
	w.edge.SetExport(w.me.ID(), foreign)
	w.clock.add(time.Second)
	if _, err := w.svc.ReadExport(ctx); err == nil {
		t.Fatal("export for another ID opened")
	}

	strangerKey, err := export.KEM().GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	wrongKey, err := contractstest.SealExport(w.me.ID(), strangerKey.PublicKey(), []byte(`{"x":1}`), w.clock.now())
	if err != nil {
		t.Fatal(err)
	}
	w.edge.SetExport(w.me.ID(), wrongKey)
	w.clock.add(time.Second)
	if _, err := w.svc.ReadExport(ctx); !errors.Is(err, link.ErrNotFound) {
		t.Fatalf("export sealed to an unknown key: %v", err)
	}

	good, err := contractstest.SealExport(w.me.ID(), recipient, []byte(`{"popcan":"export"}`), w.clock.now())
	if err != nil {
		t.Fatal(err)
	}
	w.edge.SetExport(w.me.ID(), good)
	w.clock.add(time.Second)
	plain, err := w.svc.ReadExport(ctx)
	if err != nil || string(plain) != `{"popcan":"export"}` {
		t.Fatalf("export: %q %v", plain, err)
	}

	w.clock.add(25 * time.Hour)
	w.edge.SetExport(w.me.ID(), nil)
	if _, err := w.svc.ReadExport(ctx); !errors.Is(err, link.ErrNotFound) {
		t.Fatalf("key kept past 24h: %v", err)
	}
	if s := w.svc.Status(ctx); s.ExportRequestedAt != 0 {
		t.Fatalf("expired export still shown: %+v", s)
	}

	if err := w.svc.MergeFrom(ctx, w.me.Mnemonic()); !errors.Is(err, link.ErrInput) {
		t.Fatalf("merge into itself: %v", err)
	}
	if err := w.svc.MergeFrom(ctx, "not a phrase"); !errors.Is(err, link.ErrInput) {
		t.Fatalf("bad phrase: %v", err)
	}
	if err := w.svc.MergeFrom(ctx, other.Mnemonic()); err != nil {
		t.Fatal(err)
	}
	if reqs := w.edge.Requests(); reqs[len(reqs)-1].Kind != "merge" || reqs[len(reqs)-1].ID != other.ID() || reqs[len(reqs)-1].Into != w.me.ID() {
		t.Fatalf("merge %+v", reqs[len(reqs)-1])
	}

	if err := w.svc.DeleteID(ctx); err != nil {
		t.Fatal(err)
	}
	w.edge.Delete(w.me.ID())
	if err := w.svc.Refresh(ctx); !errors.Is(err, link.ErrDeleted) {
		t.Fatalf("refresh after delete: %v", err)
	}
	if s := w.svc.Status(ctx); s.LastError != "deleted" {
		t.Fatalf("status %+v", s)
	}
}

func TestRetryAfterFromEdge(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	w.edge.FailNextRead(ingest.KindRateLimited, 2*time.Hour, 1)
	var busy *link.Busy
	if err := w.svc.Refresh(ctx); !errors.As(err, &busy) || busy.After != 2*time.Hour {
		t.Fatalf("rate limited: %v", err)
	}
	n := w.rec.n.Load()
	if err := w.svc.Refresh(ctx); !errors.As(err, &busy) || w.rec.n.Load() != n {
		t.Fatal("request sent inside the retry window")
	}
	w.clock.add(2 * time.Hour)
	if err := w.svc.Refresh(ctx); err != nil {
		t.Fatalf("after the window: %v", err)
	}
	w.edge.FailNext(ingest.KindUnavailable, 30*time.Minute, 1)
	if err := w.svc.DeleteID(ctx); !errors.As(err, &busy) || busy.After != 30*time.Minute {
		t.Fatalf("unavailable: %v", err)
	}
}

func TestSwitchedOffSendsNothing(t *testing.T) {
	cases := []struct {
		name string
		sw   link.Switches
	}{
		{"master off", link.Switches{News: true, Achievements: true, Hosting: true}},
		{"everything off", link.Switches{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			ctx := t.Context()
			if err := w.svc.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := w.svc.RequestExport(ctx); err != nil {
				t.Fatal(err)
			}
			tc.sw.Portal = w.sw.Portal
			*w.sw = tc.sw
			before := w.rec.n.Load()

			if n := w.svc.News(ctx, "en", link.FilterAll); !n.Off || len(n.Items) != 0 {
				t.Fatalf("news %+v", n)
			}
			if a := w.svc.Achievements(ctx, "en"); !a.Off || len(a.Items) != 0 {
				t.Fatalf("achievements %+v", a)
			}
			if h := w.svc.Hosting(ctx, "en", link.SortPrice); !h.Off || len(h.Providers) != 0 {
				t.Fatalf("hosting %+v", h)
			}
			if s := w.svc.Support(ctx); !s.Off {
				t.Fatalf("support %+v", s)
			}
			_ = w.svc.Status(ctx)
			errs := []error{w.svc.Refresh(ctx), w.svc.MarkRead(ctx, "n1"), w.svc.DeleteID(ctx), w.svc.MergeFrom(ctx, "x")}
			for _, sha := range w.shas {
				_, _, err := w.svc.Asset(ctx, sha)
				errs = append(errs, err)
			}
			_, err := w.svc.PayLink(ctx, nil)
			errs = append(errs, err)
			_, err = w.svc.RequestExport(ctx)
			errs = append(errs, err)
			_, err = w.svc.ReadExport(ctx)
			errs = append(errs, err)
			for i, err := range errs {
				if !errors.Is(err, link.ErrOff) {
					t.Errorf("call %d: %v", i, err)
				}
			}
			run, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
			defer cancel()
			w.svc.Run(run, time.Millisecond)
			if got := w.rec.n.Load() - before; got != 0 {
				t.Fatalf("%d requests left the server while switched off", got)
			}
		})
	}
}

func TestSubSwitchesOffSendNothing(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	if err := w.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	*w.sw = link.Switches{Enabled: true, Portal: w.sw.Portal}
	before := w.rec.n.Load()
	if err := w.svc.Refresh(ctx); !errors.Is(err, link.ErrOff) {
		t.Fatalf("refresh: %v", err)
	}
	for _, sha := range w.shas {
		if _, _, err := w.svc.Asset(ctx, sha); !errors.Is(err, link.ErrNotFound) {
			t.Fatalf("asset while its view is off: %v", err)
		}
	}
	if !w.svc.News(ctx, "en", "").Off || !w.svc.Achievements(ctx, "en").Off || !w.svc.Hosting(ctx, "en", "").Off {
		t.Fatal("a view stayed on")
	}
	run, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	w.svc.Run(run, time.Millisecond)
	if got := w.rec.n.Load() - before; got != 0 {
		t.Fatalf("%d requests with every sub-switch off", got)
	}
}

func TestIDActionsFollowTheMasterSwitchOnly(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	if err := w.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	*w.sw = link.Switches{Enabled: true, Portal: w.sw.Portal}
	before := w.rec.n.Load()
	if _, err := w.svc.RequestExport(ctx); err != nil {
		t.Fatalf("export with every view off: %v", err)
	}
	if w.rec.n.Load() == before {
		t.Fatal("owner-started export sent nothing")
	}
	if _, err := w.svc.PayLink(ctx, nil); err != nil {
		t.Fatalf("pay link with every view off: %v", err)
	}
}
