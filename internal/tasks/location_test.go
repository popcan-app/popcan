package tasks_test

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/tasks"
)

func TestSetLocationReschedules(t *testing.T) {
	svc, _, _ := setup(t)
	ctx := t.Context()
	on, err := svc.Create(ctx, owner, tasks.Input{Name: "Promos", Kind: "script", Enabled: true, Ref: "greenleaf#activate", Cron: "0 14 * * *", Device: "pixel-1"})
	if err != nil {
		t.Fatal(err)
	}
	off, _ := svc.Create(ctx, owner, tasks.Input{Name: "Off", Kind: "script", Enabled: false, Ref: "greenleaf#activate", Cron: "0 14 * * *", Device: "pixel-1"})
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	if err := svc.SetLocation(ctx, tokyo); err != nil {
		t.Fatal(err)
	}
	if z := svc.Zone(); z.Name != "Asia/Tokyo" || z.OffsetMinutes != 9*60 {
		t.Fatalf("zone %+v", z)
	}
	got, _ := svc.Get(ctx, on.ID)
	if want := time.Date(2026, 12, 5, 14, 0, 0, 0, tokyo).Unix(); got.NextAt != want {
		t.Fatalf("next %d want %d", got.NextAt, want)
	}
	if g, _ := svc.Get(ctx, off.ID); g.NextAt != 0 {
		t.Fatalf("disabled task scheduled: %d", g.NextAt)
	}
	if err := svc.SetLocation(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if z := svc.Zone(); z.Name != "UTC" || z.OffsetMinutes != 0 {
		t.Fatalf("zone %+v", z)
	}
	if g, _ := svc.Get(ctx, on.ID); g.NextAt != on.NextAt {
		t.Fatal("nil location is not UTC")
	}
}
