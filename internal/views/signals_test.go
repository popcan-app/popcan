package views

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestATickIsCappedAndTakesTheOldestFirst(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := New(Deps{Now: func() time.Time { return now }})
	for i := range perTick + 8 {
		slug := fmt.Sprintf("s%02d", i)
		s.use.views[slug] = []known{{name: "a", spec: scripthost.ViewSpec{Kind: scripthost.ViewPage, Clock: 1}, at: now.Unix() - int64(i)}}
		s.SeenPage(slug, "a")
	}
	s.Tick(t.Context())
	dirty, all := s.take()
	if len(dirty) != perTick || all || dirty["s39"] {
		t.Fatalf("%d, %v", len(dirty), dirty["s39"])
	}
	if _, ok := dirty["s39"]; !ok {
		t.Fatal("the oldest has to wait")
	}
	if _, ok := dirty["s00"]; ok {
		t.Fatal("the newest went first")
	}
}

func TestTheClockFollowsTheZone(t *testing.T) {
	at := time.Date(2027, 1, 15, 22, 45, 0, 0, time.UTC)
	zone := time.FixedZone("x", 3600)
	s := New(Deps{Now: func() time.Time { return at }, Zone: func(context.Context) *time.Location { return zone }})
	spec := &scripthost.ViewSpec{Clock: 24 * 60}
	day := s.signals(t.Context(), spec)
	if at = at.Add(30 * time.Minute); s.signals(t.Context(), spec) == day {
		t.Fatal("the day did not change at midnight of the zone")
	}
	day = s.signals(t.Context(), spec)
	if at = at.Add(45 * time.Minute); s.signals(t.Context(), spec) != day {
		t.Fatal("the day changed at midnight of UTC")
	}
}
