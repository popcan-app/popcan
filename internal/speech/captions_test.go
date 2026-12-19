package speech

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/store"
)

func TestMinutesStartAgainEachDay(t *testing.T) {
	now := time.Date(2026, 12, 19, 23, 59, 0, 0, time.UTC)
	m := minutes{now: func() time.Time { return now }}
	m.add(90 * hear.Rate)
	if m.seconds() != 90 {
		t.Fatal(m.seconds())
	}
	now = now.Add(2 * time.Minute)
	if m.seconds() != 0 {
		t.Fatal(m.seconds())
	}
	m.add(hear.Rate)
	if m.seconds() != 1 {
		t.Fatal(m.seconds())
	}
}

func TestMinutesOutliveARestartAndCountCalls(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	s := New(Deps{Usage: st.Q})
	s.captioned.now = clock
	s.captioned.add(30 * hear.Rate)
	s.CountCaption(5 * hear.Rate)
	again := New(Deps{Usage: st.Q})
	again.captioned.now = clock
	if again.CaptionSeconds() != 35 {
		t.Fatal(again.CaptionSeconds())
	}
	now = now.AddDate(0, 0, 40)
	if again.CaptionSeconds() != 0 {
		t.Fatal(again.CaptionSeconds())
	}
	if v, err := st.Q.GetCaptionSeconds(t.Context(), "2026-12-19"); err == nil {
		t.Fatalf("an old day was kept: %v", v)
	}
}
