package speech

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/speech/hear"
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
