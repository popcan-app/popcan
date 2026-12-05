package link

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"
)

func TestAssetsHonourBusy(t *testing.T) {
	t.Run("refresh window blocks image downloads", func(t *testing.T) {
		r := setupRich(t)
		ctx := t.Context()
		r.fetch.err = &Busy{After: 2 * time.Hour}
		if err := r.svc.Refresh(ctx); err == nil {
			t.Fatal("refresh passed")
		}
		r.fetch.err = nil
		before := r.fetch.assetCalls
		var busy *Busy
		if _, _, err := r.svc.Asset(ctx, r.news.SHA256); !errors.As(err, &busy) || r.fetch.assetCalls != before {
			t.Fatalf("asset inside the window: %v, %d fetches", err, r.fetch.assetCalls-before)
		}
	})
	t.Run("asset host 429 blocks every call", func(t *testing.T) {
		r := setupRich(t)
		ctx := t.Context()
		r.fetch.assetErr = &Busy{After: time.Hour}
		var busy *Busy
		if _, _, err := r.svc.Asset(ctx, r.news.SHA256); !errors.As(err, &busy) || busy.After != time.Hour {
			t.Fatalf("asset: %v", err)
		}
		r.fetch.assetErr = nil
		before, states := r.fetch.assetCalls, r.fetch.stateCalls
		if _, _, err := r.svc.Asset(ctx, r.logo.SHA256); !errors.As(err, &busy) || r.fetch.assetCalls != before {
			t.Fatalf("other asset inside the window: %v", err)
		}
		if err := r.svc.Refresh(ctx); !errors.As(err, &busy) || r.fetch.stateCalls != states {
			t.Fatalf("refresh inside the window: %v", err)
		}
		if s := r.svc.Status(ctx); s.RetryAt != contractstest.Epoch().Add(time.Hour).Unix() {
			t.Fatalf("status %+v", s)
		}
	})
}

func TestAssetCancelledCallerDoesNotPoison(t *testing.T) {
	r := setupRich(t)
	gate := make(chan struct{})
	r.fetch.assetGate = gate
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, _, err := r.svc.Asset(ctx, r.news.SHA256)
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, ErrFetch) {
		t.Fatalf("cancelled caller: %v", err)
	}
	close(gate)
	raw, ct, err := r.svc.Asset(t.Context(), r.news.SHA256)
	if err != nil || ct != "image/png" || len(raw) == 0 {
		t.Fatalf("after a cancelled caller: %v", err)
	}
	if r.fetch.assetCalls != 1 {
		t.Fatalf("downloaded %d times", r.fetch.assetCalls)
	}
}

func TestExportSeedsPruned(t *testing.T) {
	t.Run("schedule prunes expired seeds", func(t *testing.T) {
		r := setup(t, true)
		ctx := t.Context()
		if _, err := r.svc.RequestExport(ctx); err != nil {
			t.Fatal(err)
		}
		if d := r.svc.wake(ctx, 6*time.Hour); d != 6*time.Hour {
			t.Fatalf("wake %v", d)
		}
		r.svc.opt.Now = func() time.Time { return contractstest.Epoch().Add(20 * time.Hour) }
		if d := r.svc.wake(ctx, 6*time.Hour); d != exportLifetime-20*time.Hour {
			t.Fatalf("wake before expiry %v", d)
		}
		r.svc.opt.Now = func() time.Time { return contractstest.Epoch().Add(exportLifetime) }
		r.sw.Enabled = false
		run, stop := context.WithTimeout(ctx, 50*time.Millisecond)
		defer stop()
		r.svc.Run(run, time.Hour)
		if _, err := r.st.Q.LinkExportLatest(ctx); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("expired seed kept: %v", err)
		}
	})
	t.Run("deleting the ID drops seeds", func(t *testing.T) {
		r := setup(t, true)
		ctx := t.Context()
		if _, err := r.svc.RequestExport(ctx); err != nil {
			t.Fatal(err)
		}
		if err := r.svc.DeleteID(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := r.st.Q.LinkExportLatest(ctx); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("seed kept after delete: %v", err)
		}
	})
}

func TestPriceSortComparesLikeWithLike(t *testing.T) {
	plan := func(id string, minor int64, cur, period string) bundle.Plan {
		return bundle.Plan{ID: id, CPU: 2, RAMMB: 4096, DiskGB: 40, Location: "Example City", PriceMinor: minor, Currency: cur, Period: period}
	}
	providers := []bundle.Provider{
		{Slug: "yen-host", Sort: 1, Plans: []bundle.Plan{plan("y1", 4900, "JPY", "month")}},
		{Slug: "monthly", Sort: 2, Plans: []bundle.Plan{plan("m1", 499, "EUR", "month")}},
		{Slug: "yearly", Sort: 3, Plans: []bundle.Plan{plan("a1", 3000, "EUR", "year")}},
		{Slug: "hourly", Sort: 4, Plans: []bundle.Plan{plan("h1", 10, "EUR", "hour")}},
		{Slug: "mixed", Sort: 5, Plans: []bundle.Plan{plan("x1", 100, "JPY", "month"), plan("x2", 900, "EUR", "month")}},
		{Slug: "empty", Sort: 0},
	}
	var got []string
	for _, p := range rank(providers, "en", "", SortPrice) {
		got = append(got, p.Slug)
	}
	want := []string{"yearly", "monthly", "mixed", "hourly", "yen-host", "empty"}
	if !equal(got, want) {
		t.Fatalf("price order %v, want %v", got, want)
	}
}
