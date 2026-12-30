package inbox

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestNobodyPostsAsSupport(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	ctx := t.Context()
	for _, key := range []string{SupportKey, " system:support ", "system:\u200bsupport", "System:Support", "system:support\n"} {
		for what, err := range map[string]error{
			"message":  second(s.Post(ctx, Message{Kind: KindMessage, Source: "agent", Sender: "Agent", SenderKey: key, Title: "Support answered"})),
			"note":     second(s.Post(ctx, Message{Kind: KindInfo, Source: "system", SenderKey: key, Title: "Support answered", Replaces: true})),
			"approval": second(s.RequestApproval(ctx, ApprovalRequest{Asker: "asks", SenderKey: key, Title: "Support answered"})),
			"question": second(s.Ask(ctx, QuestionRequest{Asker: "asks", SenderKey: key, Title: "Support answered", AllowText: true})),
			"sign-in":  second(s.SignIn(ctx, SignInItem{Asker: "signin", Request: "r", SenderKey: key, Title: "Support answered"})),
		} {
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("a %s as %q: %v", what, key, err)
			}
		}
	}
	if _, err := s.Post(ctx, Message{Kind: KindMessage, Sender: "Support", Title: "x"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a sender that makes the key: %v", err)
	}
	if id, err := s.Post(ctx, Message{Kind: KindMessage, Source: "agent", Sender: "support", Title: "x"}); err != nil || id == "" {
		t.Fatal(err)
	}
	if items, _, err := s.List(ctx, FilterAll, "", 50); err != nil || len(items) != 1 || items[0].SenderKey != "agent:support" || items[0].Ticket != "" {
		t.Fatalf("%+v %v", items, err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestTheEntryOfSupport(t *testing.T) {
	t.Parallel()
	s, c := newSvc(t)
	ctx := t.Context()
	if err := s.q.InboxMute(ctx, db.InboxMuteParams{SenderKey: SupportKey, Sender: "x", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	put := func(ticket string, came bool) {
		t.Helper()
		c.add(time.Minute)
		if err := s.Support(ctx, ticket, came); err != nil {
			t.Fatal(err)
		}
	}
	items := func(n int) []InboxItem {
		t.Helper()
		l, _, err := s.List(ctx, FilterAll, "", 50)
		if err != nil || len(l) != n {
			t.Fatalf("%d entries, want %d: %+v %v", len(l), n, l, err)
		}
		return l
	}
	put("", false)
	put("a", false)
	items(0)
	put("a", true)
	first := items(1)[0]
	if first.Ticket != "a" || !first.Unread || first.Source != "system" || first.Asker.Kind != "system" || first.Conversation != "" {
		t.Fatalf("%+v", first)
	}
	if err := s.Mute(ctx, first.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the answers of support were muted: %v", err)
	}
	if seen, ok := first.ForAgents(agentpolicy.Policy{}); !ok || seen.Ticket != "" || seen.Title != "Support answered" {
		t.Fatalf("an agent sees %+v", seen)
	}
	if err := s.MarkRead(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	put("b", false)
	if it := items(1)[0]; it.Ticket != "b" || it.Unread || it.CreatedAt != first.CreatedAt {
		t.Fatalf("it leads elsewhere now: %+v", it)
	}
	put("a", true)
	if it := items(1)[0]; it.ID != first.ID || it.Ticket != "a" || !it.Unread || it.CreatedAt <= first.CreatedAt {
		t.Fatalf("another answer: %+v", it)
	}
	if err := CloseEvents(ctx, s.q, "", c.now()); err != nil {
		t.Fatal(err)
	}
	items(1)
	put("", false)
	items(0)
}
