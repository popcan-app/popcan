package apphistory

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/store"
)

const app = "com.example.shop"

func setup(t *testing.T) (*Service, *audit.Log, *time.Time) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	return New(st.Q, clock), audit.New(st.Q, clock, nil), &now
}

func TestOneLinePerWork(t *testing.T) {
	s, _, now := setup(t)
	ctx := t.Context()
	agent := Who{Kind: KindAgent, Actor: "agent:builtin", Label: "Built-in agent", Work: "wk_1", Chat: "chat_1"}
	for range 100 {
		if err := s.Use(ctx, app, agent); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(5 * time.Second)
	}
	other := agent
	other.Work = "wk_2"
	if err := s.Use(ctx, app, other); err != nil {
		t.Fatal(err)
	}
	owner := Who{Kind: KindOwner}
	_ = s.Use(ctx, app, owner)
	*now = now.Add(time.Hour)
	_ = s.Use(ctx, app, owner)
	_ = s.Use(ctx, app+"@10", owner)
	got, next, err := s.List(ctx, app, "", 0)
	if err != nil || next != "" || len(got) != 4 {
		t.Fatal(got, next, err)
	}
	first := got[3]
	if first.Kind != KindAgent || first.Until-first.At < 450 || first.Chat != "chat_1" {
		t.Fatalf("%+v", first)
	}
	last, err := s.LastUses(ctx)
	if err != nil || last[app].Kind != KindOwner || last[app].At != now.Unix() || last[app+"@10"].At == 0 {
		t.Fatal(last, err)
	}
}

func TestPagesMergeTheAuditLogWithoutLossOrRepeats(t *testing.T) {
	s, log, now := setup(t)
	ctx := t.Context()
	want := 0
	for i := range 40 {
		if i%3 == 0 {
			*now = now.Add(time.Second)
		}
		if i%2 == 0 {
			if err := s.Record(ctx, app, Updated, Who{Kind: KindPopcan}, strconv.Itoa(i)); err != nil {
				t.Fatal(err)
			}
		} else if err := log.Record(ctx, "token:tok_1", "devices-apps-launch", app, 200); err != nil {
			t.Fatal(err)
		}
		want++
	}
	_ = log.Record(ctx, "owner", "devices-apps-launch", app, 403)
	_ = log.Record(ctx, "owner", "vault-reveal", app, 200)
	_ = log.Record(ctx, "owner", "devices-apps-launch", "com.example.other", 200)
	for _, size := range []int{1, 3, 7, 100} {
		seen, page := map[string]bool{}, ""
		at := int64(1 << 62)
		for {
			got, next, err := s.List(ctx, app, page, size)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range got {
				if seen[e.ID] || e.At > at {
					t.Fatalf("size %d: %+v again or out of order", size, e)
				}
				seen[e.ID], at = true, e.At
			}
			if next == "" {
				break
			}
			page = next
		}
		if len(seen) != want {
			t.Fatalf("size %d: %d of %d", size, len(seen), want)
		}
	}
}

func TestEveryAuditedOperationIsFound(t *testing.T) {
	s, log, _ := setup(t)
	for op := range audited {
		if err := log.Record(t.Context(), "owner", op, app, 200); err != nil {
			t.Fatal(err)
		}
	}
	got, _, err := s.List(t.Context(), app, "", 100)
	if err != nil || len(got) != len(audited) {
		t.Fatal(len(got), err)
	}
}

func TestNothingButNamesIsKept(t *testing.T) {
	s, _, _ := setup(t)
	ctx := t.Context()
	if err := s.Record(ctx, app, Failed, Who{Kind: KindClient, Actor: "token:x y", Label: strings.Repeat("n", 500) + "\x1b[2J"}, "the server said <b>no</b>"); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.List(ctx, app, "", 10)
	if err != nil || len(got) != 1 || got[0].Code != "" || len([]rune(got[0].Label)) > 80 {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []string{"", "../x", "com.example.a@0"} {
		if err := s.Use(ctx, bad, Who{Kind: KindOwner}); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
		if _, _, err := s.List(ctx, bad, "", 1); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
	if err := s.Record(ctx, app, "typed hunter2", Who{Kind: KindOwner}, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestOldEventsGo(t *testing.T) {
	s, _, now := setup(t)
	_ = s.Record(t.Context(), app, Installed, Who{Kind: KindOwner}, "1")
	*now = now.Add(Keep + time.Hour)
	_ = s.Record(t.Context(), app, Updated, Who{Kind: KindOwner}, "2")
	if err := s.Prune(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, _, _ := s.List(t.Context(), app, "", 10)
	if len(got) != 1 || got[0].Action != Updated {
		t.Fatalf("%+v", got)
	}
}

func FuzzCursor(f *testing.F) {
	f.Add("")
	f.Add(cursor{5, 6, 7}.String())
	f.Fuzz(func(t *testing.T, s string) {
		c, err := parseCursor(s)
		if err == nil && (c.at < 0 || c.event < 0 || c.entry < 0) {
			t.Fatal(c)
		}
	})
}
