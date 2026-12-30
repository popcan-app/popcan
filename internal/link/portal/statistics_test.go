package portal_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/link"
	"github.com/popcan-app/popcan/internal/link/portal"
)

func batchOf(t *testing.T, seq int64) []byte {
	t.Helper()
	raw, err := json.Marshal(contractstest.Batch(seq, contractstest.Epoch().Format(time.DateOnly)))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestStatisticsReachTheEdgeAndComeBackWithEveryAnswer(t *testing.T) {
	w := newWorld(t)
	ctx, x := t.Context(), w.svc.Statistics()
	me, ok := x.PopID(ctx)
	if !ok || me != w.me.ID() {
		t.Fatal(me, ok)
	}
	now := w.clock.now()
	for range 2 {
		if a, err := x.SendBatch(ctx, me, batchOf(t, 1), now); err != nil || !a.Accepted {
			t.Fatalf("%+v %v", a, err)
		}
	}
	if got := w.edge.Batches(); len(got) == 0 || got[0].ID != me || string(got[0].Body) != string(batchOf(t, 1)) {
		t.Fatalf("%+v", got)
	}
	w.edge.FailNext(ingest.KindRateLimited, 90*time.Second, 1)
	if a, err := x.SendBatch(ctx, me, batchOf(t, 2), now); err != nil || a.Error != ingest.KindRateLimited || a.RetryAfter < 90*time.Second {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err := x.SendBatch(ctx, me, batchOf(t, 2), now.Add(-time.Hour)); err != nil || a.Error != ingest.KindClock || a.ServerTime.IsZero() {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err := x.EraseStatistics(ctx, me, now); err != nil || !a.Accepted {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := x.SendBatch(ctx, "somebody", batchOf(t, 2), now); !errors.Is(err, link.ErrNoIdentity) {
		t.Fatalf("a batch for another ID: %v", err)
	}
	other, err := contractstest.Identity(2)
	if err != nil {
		t.Fatal(err)
	}
	w.edge.Merge(me, other.ID())
	if a, err := x.SendBatch(ctx, me, batchOf(t, 2), now); err != nil || a.Error != ingest.KindMerged || a.Into != other.ID() {
		t.Fatalf("%+v %v", a, err)
	}
	n := w.rec.n.Load()
	w.sw.Enabled = false
	if _, ok := x.PopID(ctx); ok {
		t.Error("an ID while popcan.app is off")
	}
	if _, err := x.SendBatch(ctx, me, batchOf(t, 3), now); !errors.Is(err, link.ErrOff) {
		t.Error(err)
	}
	if _, err := x.EraseStatistics(ctx, me, now); !errors.Is(err, link.ErrOff) || w.rec.n.Load() != n {
		t.Errorf("%v, %d requests while popcan.app is off", err, w.rec.n.Load()-n)
	}
}

func TestABatchSaysNothingBesideItsBody(t *testing.T) {
	var got []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Clone())
		rw.Header().Set("Retry-After", "60")
		rw.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	me, err := contractstest.Identity(1)
	if err != nil {
		t.Fatal(err)
	}
	c := portal.New(contractstest.Epoch)
	if a, err := c.Batch(t.Context(), srv.URL, me, batchOf(t, 1), contractstest.Epoch()); err != nil || a.Error != ingest.KindUnavailable || a.RetryAfter != time.Minute {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := c.EraseStatistics(t.Context(), srv.URL, me, contractstest.Epoch()); err != nil {
		t.Fatal(err)
	}
	signed, err := contractstest.BatchRequest(t.Context(), me, contractstest.Batch(1, "2026-12-01"), contractstest.Epoch(), false)
	if err != nil {
		t.Fatal(err)
	}
	usual := []string{"User-Agent", "Accept", "Accept-Encoding", "Content-Type", "Content-Length"}
	for name := range signed.Header {
		usual = append(usual, name)
	}
	for _, h := range got {
		for name := range h {
			if !slices.Contains(usual, name) {
				t.Errorf("header %s", name)
			}
		}
		if h.Get("User-Agent") != "Popcan" {
			t.Errorf("%q", h.Get("User-Agent"))
		}
	}
	if len(got) != 2 {
		t.Fatalf("%d requests", len(got))
	}
}
