package app

import (
	"context"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/store"
)

type fakeRepairs struct{ chat string }

func (f fakeRepairs) Answer(_ context.Context, runID string, yes bool) (repair.Repair, error) {
	if !yes {
		return repair.Repair{Run: runID, Status: repair.StatusDeclined}, nil
	}
	return repair.Repair{Run: runID, Status: repair.StatusRunning, Chat: f.chat}, nil
}

type heardRepairs struct {
	fakeRepairs
	expired *[]string
}

func (h heardRepairs) Expired(_ context.Context, runID string) error {
	*h.expired = append(*h.expired, runID)
	return nil
}

func (fakeRepairs) Expired(context.Context, string) error { return nil }

func TestAnExpiredRepairQuestionIsNoAnswer(t *testing.T) {
	t.Parallel()
	var got []string
	f := repairAnswered(nil, heardRepairs{expired: &got})
	if err := f(t.Context(), inbox.Resolution{Ref: "run_1", Decision: inbox.Expired}); err != nil || !slices.Equal(got, []string{"run_1"}) {
		t.Fatalf("%v %v", got, err)
	}
}

func TestRepairAnswerLinksTheRepairChat(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	in := a.Surfaces.Inbox
	in.OnResolved(repair.Asker, repairAnswered(in, fakeRepairs{chat: "cht_repair"}))
	for _, tc := range []struct {
		answer, chat string
	}{{repairYes, "cht_repair"}, {"Leave it", ""}} {
		run := "run_" + tc.answer
		if err := (repairAsk{in}).Ask(ctx, run, "The run failed", "Repair it?"); err != nil {
			t.Fatal(err)
		}
		all, _, err := in.List(ctx, inbox.FilterNeeds, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(all, func(it inbox.InboxItem) bool {
			return it.Kind == inbox.KindQuestion && it.Status == inbox.StatusPending
		})
		if i < 0 {
			t.Fatalf("no repair question: %+v", all)
		}
		if err := in.Answer(ctx, all[i].ID, all[i].Nonce, tc.answer); err != nil {
			t.Fatal(err)
		}
		got, err := in.Get(ctx, all[i].ID)
		if err != nil || got.Chat != tc.chat {
			t.Fatalf("%s: chat %q, want %q (%v)", tc.answer, got.Chat, tc.chat, err)
		}
	}
}
