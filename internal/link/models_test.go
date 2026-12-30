package link

import (
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/usage"
)

func TestModelsAndAdviceComeFromTheHeldBundle(t *testing.T) {
	r := setup(t, true)
	ctx := t.Context()
	if _, _, ok := r.svc.Models(ctx); ok || r.svc.Advice(ctx) != nil {
		t.Fatal("models without a bundle")
	}
	b := contractstest.Bundle(5)
	r.fetch.bundle = seal(t, b)
	if err := r.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := r.svc.Models(ctx); ok {
		t.Fatal("models from a bundle that has none")
	}
	b.Version = 6
	b.Models, b.Advice = contractstest.Models(1), contractstest.Advice()
	r.fetch.bundle = seal(t, b)
	if err := r.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	look := func(s *Service) {
		t.Helper()
		m, at, ok := s.Models(ctx)
		if !ok || at != contractstest.Epoch().Unix() || len(m.List) == 0 || len(m.Sources) == 0 {
			t.Fatalf("models %+v %d %v", m, at, ok)
		}
		if a := s.Advice(ctx); len(a) == 0 || a[0].Why["en"] == "" {
			t.Fatalf("advice %+v", a)
		}
	}
	look(r.svc)
	look(New(r.svc.opt))
	r.sw.Enabled = false
	if _, _, ok := r.svc.Models(ctx); ok || len(r.svc.Advice(ctx)) != 0 {
		t.Fatal("models while popcan.app is off")
	}
}

func TestLaterModelsAreRead(t *testing.T) {
	r := futureRig(t)
	m, _, ok := r.svc.Models(t.Context())
	if !ok || m.Version != 12 {
		t.Fatalf("models %+v %v", m, ok)
	}
	for _, x := range m.List {
		for _, can := range x.Can {
			if can == "video" {
				t.Fatal("an unknown word was kept")
			}
		}
	}
	for _, a := range r.svc.Advice(t.Context()) {
		if a.For != bundle.ForEveryday {
			t.Fatalf("advice %+v", a)
		}
	}
}

func TestPricesFromALaterPopcanAppCount(t *testing.T) {
	r := futureRig(t)
	ctx := t.Context()
	if err := r.svc.opt.Q.InsertAgentConnection(ctx, db.InsertAgentConnectionParams{ID: "c", Name: "c", Kind: "model", Provider: bundle.ConnectionAnthropic}); err != nil {
		t.Fatal(err)
	}
	u := usage.New(r.svc.opt.Q, r.svc.opt.Now, time.UTC).Configure(usage.Config{Models: r.svc.Models, Advice: r.svc.Advice})
	held, _, _ := r.svc.Models(ctx)
	origins := func() map[string]string {
		t.Helper()
		m, err := u.Models(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, x := range m.Items {
			out[x.Model] = x.Origin
		}
		return out
	}
	found := origins()
	for _, m := range held.List {
		if _, ok := m.PriceAt(r.svc.opt.Now()); ok && found[m.ID] != usage.OriginPublished {
			t.Errorf("%s: %q", m.ID, found[m.ID])
		}
	}
	if _, err := u.Advice(ctx, "en"); err != nil {
		t.Fatal(err)
	}
	r.sw.Enabled = false
	for m, o := range origins() {
		if o != usage.OriginBuiltin {
			t.Errorf("%s: %q while popcan.app is off", m, o)
		}
	}
	if a, err := u.Advice(ctx, "en"); err != nil || len(a.Items) != 0 {
		t.Fatalf("%+v %v", a, err)
	}
}
