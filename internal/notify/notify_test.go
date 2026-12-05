package notify

import (
	"context"
	"strings"
	"testing"
	"time"
)

type vals map[string]string

func (v vals) Get(_ context.Context, k string) string  { return v[k] }
func (v vals) Location(context.Context) *time.Location { return time.UTC }

func TestRouter(t *testing.T) {
	ctx := context.Background()
	v := vals{"notify.failed": "inbox", "notify.apps": "inbox"}
	now := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
	var posted []Failure
	r := New(v, func(_ context.Context, f Failure) error { posted = append(posted, f); return nil }, func() time.Time { return now })
	if !r.AppNotifications(ctx) {
		t.Fatal("apps off by default")
	}
	v["notify.apps"] = "off"
	if r.AppNotifications(ctx) {
		t.Fatal("apps not off")
	}
	_ = r.Failed(ctx, Failure{Sender: "Backups", Title: "A backup failed"})
	if len(posted) != 1 {
		t.Fatal("inbox mode did not post")
	}
	v["notify.failed"] = "digest"
	for i := range maxDigest + 5 {
		_ = r.Failed(ctx, Failure{Sender: "Tasks", Title: strings.Repeat("x", i%3+1)})
	}
	if len(posted) != 1 || r.Pending() != maxDigest+5 {
		t.Fatalf("digest posted early: %d %d", len(posted), r.Pending())
	}
	_ = r.Tick(ctx)
	if len(posted) != 1 {
		t.Fatal("digest before 09:00")
	}
	now = now.Add(2 * time.Hour)
	_ = r.Tick(ctx)
	if len(posted) != 2 || !strings.Contains(posted[1].Title, "105 failures") || !strings.Contains(posted[1].Body, "and 5 more") {
		t.Fatalf("digest %+v", posted)
	}
	_ = r.Failed(ctx, Failure{Sender: "Tasks", Title: "t"})
	_ = r.Tick(ctx)
	if len(posted) != 2 {
		t.Fatal("two digests on one day")
	}
	now = now.Add(24 * time.Hour)
	_ = r.Tick(ctx)
	if len(posted) != 3 || posted[2].Title != "1 failure since the last digest" {
		t.Fatalf("next day %+v", posted[2])
	}
}
