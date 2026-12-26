package network

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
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

type queryCounter struct {
	db.DBTX
	n *int
}

func (q queryCounter) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if strings.Contains(query, "CountDNSDomains") {
		*q.n++
	}
	return q.DBTX.QueryRowContext(ctx, query, args...)
}

func TestTheDomainsOfAFullDayAreCountedOnce(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	const day = "2026-12-05"
	if _, err := st.DB.ExecContext(t.Context(), `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
INSERT INTO dns_daily (day, device, domain, queries, blocked) SELECT ?, ?, 'h' || i, 1, 0 FROM n`, DNSDomainsPerDay-1, day, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	c := newCounts()
	c.dns[dnsKey{day, "h1"}] = [2]int64{5, 0}
	for i := range 100 {
		c.dns[dnsKey{day, "new" + strconv.Itoa(i)}] = [2]int64{2, 1}
	}
	n := 0
	if err := c.fold(t.Context(), db.New(queryCounter{st.DB, &n})); err != nil {
		t.Fatal(err)
	}
	want := map[dnsKey][2]int64{{day, "h1"}: {5, 0}, {day, OtherDomain}: {200, 100}}
	if n != 1 || !maps.Equal(c.dns, want) {
		t.Fatalf("counted %d times, %v", n, c.dns)
	}
}
