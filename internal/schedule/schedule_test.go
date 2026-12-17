package schedule

import (
	"errors"
	"testing"
	"time"
)

func TestParseCron(t *testing.T) {
	base := time.Date(2026, 12, 4, 13, 20, 30, 0, time.UTC)
	cases := []struct {
		expr string
		next []string
	}{
		{"0 8 * * *", []string{"2026-12-05T08:00", "2026-12-06T08:00"}},
		{"*/15 * * * *", []string{"2026-12-04T13:30", "2026-12-04T13:45"}},
		{"0 8-20/2 * * *", []string{"2026-12-04T14:00", "2026-12-04T16:00"}},
		{"0 9 * * mon", []string{"2026-12-07T09:00", "2026-12-14T09:00"}},
		{"0 3 * * 7", []string{"2026-12-06T03:00", "2026-12-13T03:00"}},
		{"30 1 29 2 *", []string{"2028-02-29T01:30", "2032-02-29T01:30"}},
		{"0 0 1 * 1", []string{"2026-12-07T00:00", "2026-12-14T00:00"}},
		{"@hourly", []string{"2026-12-04T14:00", "2026-12-04T15:00"}},
		{"  0   12 1,15 jan-mar  * ", []string{"2027-01-01T12:00", "2027-01-15T12:00"}},
	}
	for _, c := range cases {
		cr, err := ParseCron(c.expr)
		if err != nil {
			t.Fatalf("%q: %v", c.expr, err)
		}
		got := cr.NextN(base, len(c.next))
		for i, want := range c.next {
			if i >= len(got) || got[i].Format("2006-01-02T15:04") != want {
				t.Fatalf("%q: got %v want %v", c.expr, got, c.next)
			}
		}
	}
}

func TestParseCronRejects(t *testing.T) {
	for _, expr := range []string{
		"", "* * * *", "* * * * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "* * * * 8",
		"5-1 * * * *", "*/0 * * * *", "*/61 * * * *", "-1 * * * *", "a * * * *", "0 0 30 2 *", "0 0 31 4,6 *",
		"1,,2 * * * *", "@reboot", "001 * * * *",
	} {
		if _, err := ParseCron(expr); !errors.Is(err, ErrCron) {
			t.Errorf("%q accepted", expr)
		}
	}
}

func TestNextAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no tzdata")
	}
	cr, _ := ParseCron("30 2 * * *")
	got, ok := cr.Next(time.Date(2026, 3, 28, 12, 0, 0, 0, loc))
	if !ok || !got.After(time.Date(2026, 3, 28, 12, 0, 0, 0, loc)) {
		t.Fatal(got, ok)
	}
}

func FuzzParseCron(f *testing.F) {
	for _, s := range []string{"0 8 * * *", "*/5 1-3 1,2 jan-dec mon-fri", "@daily", "0 0 31 2 *", "7/7 */3 * * 0-7"} {
		f.Add(s)
	}
	base := time.Date(2026, 12, 4, 13, 20, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, s string) {
		c, err := ParseCron(s)
		if err != nil {
			return
		}
		again, err := ParseCron(c.String())
		if err != nil || again != c {
			t.Fatalf("not stable: %q -> %q", s, c.String())
		}
		next, ok := c.Next(base)
		if ok && (!next.After(base) || next.Second() != 0) {
			t.Fatalf("bad next %v", next)
		}
	})
}
