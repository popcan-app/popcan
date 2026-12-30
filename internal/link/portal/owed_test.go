package portal_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/link"
	"github.com/popcan-app/popcan/internal/link/portal"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

type way struct{ link.Statistics }

func (w way) EraseStatistics(ctx context.Context, popID string, at time.Time) (ingest.Answer, error) {
	ans, err := w.Statistics.EraseStatistics(ctx, popID, at)
	if errors.Is(err, link.ErrNoIdentity) {
		err = stats.ErrNoID
	}
	return ans, err
}

func TestTheOldIDSignsItsDeletionAfterItWasReplacedOrForgotten(t *testing.T) {
	for name, leave := range map[string]func(context.Context, *link.Service) error{
		"created": func(ctx context.Context, s *link.Service) error {
			_, err := s.CreateID(ctx, true)
			return err
		},
		"restored": func(ctx context.Context, s *link.Service) error {
			other, err := contractstest.Identity(2)
			if err != nil {
				return err
			}
			_, err = s.RestoreID(ctx, other.Mnemonic(), true)
			return err
		},
		"forgotten": func(ctx context.Context, s *link.Service) error { return s.ForgetID(ctx) },
	} {
		t.Run(name, func(t *testing.T) {
			ctx, c := t.Context(), &clock{t: contractstest.Epoch()}
			edge := contractstest.NewEdge(contractstest.Config{Now: c.now})
			srv := httptest.NewServer(edge)
			t.Cleanup(srv.Close)
			db, err := store.Open(ctx, storetest.File(t))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			words := memory.New()
			portalAt := "http://127.0.0.1:1"
			var counts *stats.Service
			start := func() *link.Service {
				keeper := link.NewKeeper(db.Q, words, nil, c.now)
				keeper.Owed = func(ctx context.Context, popID string) bool { return counts.Owes(ctx, popID) }
				return link.New(link.Options{
					Q: db.Q, Root: contractstest.Public(contractstest.RootKey()), Fetch: portal.New(c.now), Identity: keeper, Now: c.now,
					Switches: func(context.Context) link.Switches { return link.Switches{Enabled: true, Portal: portalAt} },
				})
			}
			svc := start()
			file := filepath.Join(t.TempDir(), stats.File)
			if counts, err = stats.Open(ctx, file, stats.Options{Now: c.now, Link: way{svc.Statistics()}}); err != nil {
				t.Fatal(err)
			}
			if err := svc.BeginID(ctx); err != nil {
				t.Fatal(err)
			}
			old, err := svc.Words(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(counts.Turn(ctx), counts.Erase(ctx), leave(ctx, svc)); err != nil {
				t.Fatal(err)
			}
			left := words.Len()
			svc = start()
			if err := errors.Join(counts.Close(), svc.Statistics().Settle(ctx)); err != nil {
				t.Fatal(err)
			}
			if counts, err = stats.Open(ctx, file, stats.Options{Now: c.now, Link: way{svc.Statistics()}}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = counts.Close() })
			if err := errors.Join(svc.Statistics().Settle(ctx), counts.Turn(ctx)); err != nil {
				t.Fatal(err)
			}
			if words.Len() != left || len(edge.Requests()) != 0 {
				t.Fatalf("%d words, %d requests while popcan.app is away", words.Len(), len(edge.Requests()))
			}
			portalAt = srv.URL
			c.mu.Lock()
			c.t = c.t.Add(12 * time.Hour)
			c.mu.Unlock()
			if err := counts.Turn(ctx); err != nil {
				t.Fatal(err)
			}
			got := edge.Requests()
			if len(got) != 1 || got[0].Kind != contractstest.KindStatisticsDelete || got[0].ID != old.ID {
				t.Fatalf("%+v", got)
			}
			if words.Len() != left-1 {
				t.Fatalf("%d words are left of %d", words.Len(), left)
			}
			if st, err := counts.Status(ctx); err != nil || st.Erasing {
				t.Fatalf("%+v %v", st, err)
			}
		})
	}
}
