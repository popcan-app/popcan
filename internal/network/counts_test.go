package network

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestFlushStoresAllCountsOrNone(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s, err := New(ctx, st, func() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	one := func(q string) (n int64) {
		t.Helper()
		if err := st.DB.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	s.RecordDNS(traffic.DNSQuery{Name: "h.example.com", Ms: 3})
	s.RecordFlow(traffic.Flow{Exit: "direct", Rule: "r1", ReqSize: 5})
	s.Add(fleet.PhoneID, "wg-1", 7)
	exec("CREATE TRIGGER full BEFORE INSERT ON rule_daily BEGIN SELECT RAISE(ABORT, 'full'); END")
	if err := s.Flush(ctx); err == nil {
		t.Fatal("the last insert failed and the flush did not")
	}
	if n := one("SELECT (SELECT COUNT(*) FROM dns_daily) + (SELECT COUNT(*) FROM dns_hourly) + (SELECT COUNT(*) FROM net_daily)"); n != 0 {
		t.Fatalf("%d rows of a failed flush are stored", n)
	}
	s.RecordDNS(traffic.DNSQuery{Name: "h.example.com", Ms: 4})
	exec("DROP TRIGGER full")
	for range 2 {
		if err := s.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string]int64{
		"SELECT queries FROM dns_daily":                 2,
		"SELECT total_ms FROM dns_hourly":               7,
		"SELECT SUM(bytes) FROM net_daily":              12,
		"SELECT hits FROM rule_daily WHERE rule = 'r1'": 1,
	} {
		if n := one(q); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
	before := one("SELECT total_changes()")
	if err := s.Flush(ctx); err != nil || one("SELECT total_changes()") != before {
		t.Fatal("a flush without counts wrote", err)
	}
}

func BenchmarkFlush(b *testing.B) {
	st, err := store.Open(b.Context(), filepath.Join(b.TempDir(), "popcan.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	s, err := New(b.Context(), st, time.Now)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		for i := range 200 {
			s.RecordDNS(traffic.DNSQuery{Name: fmt.Sprintf("h%d.example.com", i), Ms: 3})
		}
		for i := range 20 {
			s.RecordFlow(traffic.Flow{Exit: fmt.Sprintf("wg-%d", i%4), Rule: fmt.Sprintf("r%d", i)})
		}
		if err := s.Flush(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
}
