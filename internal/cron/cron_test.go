package cron

import (
	"testing"
	"time"
)

func TestNext(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 30, 0, 0, time.UTC)
	tests := []struct {
		spec string
		want time.Time
	}{
		{"0 18 * * *", time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)},
		{"*/15 * * * *", time.Date(2026, 12, 5, 10, 45, 0, 0, time.UTC)},
		{"30 10 * * *", time.Date(2026, 12, 6, 10, 30, 0, 0, time.UTC)},
		{"0 3 1 * *", time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)},
		{"0 0 * * 1", time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)},
		{"0 0 * * 7", time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)},
		{"0 0 29 2 *", time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)},
		{"0 9-17/4 * * 1-5", time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)},
		{"5,10 11 * * *", time.Date(2026, 12, 5, 11, 5, 0, 0, time.UTC)},
		{"0 0 31 2 *", time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.spec, func(t *testing.T) {
			s, err := Parse(tt.spec)
			if err != nil {
				t.Fatal(err)
			}
			if got := s.Next(base); !got.Equal(tt.want) {
				t.Fatalf("got %v want %v", got, tt.want)
			}
		})
	}
}

func TestParseInvalid(t *testing.T) {
	for _, spec := range []string{"", "* * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "* * * * 8", "5-1 * * * *", "*/0 * * * *", "a * * * *", "* * * * * *"} {
		if _, err := Parse(spec); err == nil {
			t.Errorf("%q parsed", spec)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"0 18 * * *", "*/5 1-3 1,15 * 0-7", "1/2 * * * *"} {
		f.Add(s)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, spec string) {
		s, err := Parse(spec)
		if err != nil {
			return
		}
		if n := s.Next(base); !n.IsZero() && !n.After(base) {
			t.Fatalf("next %v not after base", n)
		}
	})
}
