package housekeeping_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/housekeeping"
	"github.com/popcan-app/popcan/internal/trace"
)

func TestAFullDiskLosesOldTracesThenCallsAndNeverBackups(t *testing.T) {
	for _, c := range []struct {
		name    string
		perItem int64
		traces  []string
		calls   int
	}{
		{"room", 1000, []string{"wk_new", "wk_mid", "wk_old"}, 0},
		{"one trace is enough", 50, []string{"wk_new", "wk_mid"}, 0},
		{"calls follow", 1, []string{"wk_new"}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			at := f.now
			tr := trace.New(f.e.Store.Q, f.dir+"/traces", func() time.Time { return at })
			for _, w := range []struct {
				id  string
				age time.Duration
			}{{"wk_old", 3 * day}, {"wk_mid", 2 * day}, {"wk_new", time.Hour}} {
				at = f.now.Add(-w.age)
				if err := tr.Add(t.Context(), w.id, "action", nil, []byte("shot")); err != nil {
					t.Fatal(err)
				}
			}
			backup := f.file(t, "backups/old.tar.gz", 100, 900*day)
			free := int64(120)
			if c.perItem == 1000 {
				free = 900
			}
			calls := 0
			svc := housekeeping.New(housekeeping.Options{
				Q: f.e.Store.Q, DataDir: f.dir, Values: f.vals, Now: func() time.Time { return f.now },
				Disk: func(string) (int64, int64, bool) {
					l, _ := tr.List(t.Context(), 0)
					return 1000, free + int64(3-len(l))*c.perItem, true
				},
				OldTraces: tr.Shed,
				PastCalls: func(context.Context) (int64, error) { calls++; return 7, nil },
			})
			freed, err := svc.Tick(t.Context())
			if err != nil || (freed > 0) != (len(c.traces) < 3) {
				t.Fatal(freed, err)
			}
			var left []string
			l, _ := tr.List(t.Context(), 0)
			for _, x := range l {
				left = append(left, x.Work)
			}
			slices.Sort(left)
			want := slices.Sorted(slices.Values(c.traces))
			if !slices.Equal(left, want) || calls != c.calls {
				t.Fatalf("left %v, want %v; calls asked %d times", left, want, calls)
			}
			if _, err := os.Stat(backup); err != nil {
				t.Fatal("the backup is gone", err)
			}
		})
	}
}

func TestAFailedReliefIsReported(t *testing.T) {
	f := newFixture(t)
	f.disk.free = 10
	broken := errors.New("broken")
	svc := housekeeping.New(housekeeping.Options{
		Q: f.e.Store.Q, DataDir: f.dir, Values: f.vals, Now: func() time.Time { return f.now },
		Disk:      func(string) (int64, int64, bool) { return f.disk.total, f.disk.free, true },
		OldTraces: func(context.Context, time.Time, func() bool) (int64, error) { return 5, broken },
	})
	if freed, err := svc.Tick(t.Context()); freed != 5 || !errors.Is(err, broken) {
		t.Fatal(freed, err)
	}
}
