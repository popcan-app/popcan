package inbox

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
)

type waiter struct {
	recorder
	until map[string]time.Time
	fail  error
}

func (w *waiter) Extend(_ context.Context, ref string, until time.Time) error {
	if w.fail != nil {
		return w.fail
	}
	w.until[ref] = until
	return nil
}

func TestExtendGivesTheSameSpanAgainUpToAWeek(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	w := &waiter{until: map[string]time.Time{}}
	s.OnResolved("asks", w)
	tk, err := s.RequestApproval(ctx, ApprovalRequest{Asker: "asks", Ref: "ask_1", Title: "Pay?", TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	it, _ := s.Get(ctx, tk.ID)
	if !it.CanExtend {
		t.Fatal("a request of an extender cannot be extended")
	}
	c.add(50 * time.Minute)
	until, err := s.Extend(ctx, tk.ID)
	if err != nil || until != it.ExpiresAt+3600 || w.until["ask_1"].Unix() != until {
		t.Fatalf("extend: %v %d %v", err, until, w.until)
	}
	if it, _ = s.Get(ctx, tk.ID); it.ExpiresAt != until {
		t.Fatalf("item still expires at %d", it.ExpiresAt)
	}
	created := it.CreatedAt
	for range 200 {
		if _, err = s.Extend(ctx, tk.ID); err != nil {
			break
		}
	}
	if !errors.Is(err, ErrNoMoreTime) {
		t.Fatalf("extended without end: %v", err)
	}
	if it, _ = s.Get(ctx, tk.ID); it.ExpiresAt != created+int64(maxLife/time.Second) {
		t.Fatalf("last deadline %d, want a week after %d", it.ExpiresAt, created)
	}
}

func TestExtendRefusesWhatCannotWait(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	s.OnResolved("agent", &recorder{})
	w := &waiter{until: map[string]time.Time{}}
	s.OnResolved("asks", w)
	plain, _ := s.RequestApproval(ctx, ApprovalRequest{Asker: "agent", Ref: "r", Title: "Pay?"})
	if it, _ := s.Get(ctx, plain.ID); it.CanExtend {
		t.Fatal("an asker that keeps its own deadline was offered more time")
	}
	if _, err := s.Extend(ctx, plain.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("plain asker: %v", err)
	}
	gone, _ := s.RequestApproval(ctx, ApprovalRequest{Asker: "asks", Ref: "ask_2", Title: "Pay?", TTL: time.Minute})
	c.add(2 * time.Minute)
	if _, err := s.Extend(ctx, gone.ID); !errors.Is(err, ErrNotPending) {
		t.Fatalf("expired: %v", err)
	}
	closed, _ := s.RequestApproval(ctx, ApprovalRequest{Asker: "asks", Ref: "ask_3", Title: "Pay?"})
	w.fail = errors.New("closed")
	if _, err := s.Extend(ctx, closed.ID); !errors.Is(err, ErrNotPending) {
		t.Fatalf("asker refused: %v", err)
	}
	if _, err := s.Extend(ctx, "inb_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestAPIOnlyOwnerExtends(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store.Q, time.Now, store.NopLogger())
	s.OnResolved("asks", &waiter{until: map[string]time.Time{}})
	Register(e.API, s)
	e.Start()
	e.Owner()
	ctx := context.Background()
	tk, _ := s.RequestApproval(ctx, ApprovalRequest{Asker: "asks", Ref: "ask_1", Title: "Pay?"})
	_, tok, err := e.Auth.CreateAPIToken(ctx, "mcp", []string{"inbox.*"})
	if err != nil {
		t.Fatal(err)
	}
	owner := e.Token
	e.Token = tok
	if c, _ := e.Do(http.MethodPost, "/api/v1/inbox/"+tk.ID+"/extend", ""); c != 403 {
		t.Fatalf("a token kept a request waiting: %d", c)
	}
	e.Token = owner
	if c, body := e.Do(http.MethodPost, "/api/v1/inbox/"+tk.ID+"/extend", ""); c != 200 {
		t.Fatalf("owner: %d %s", c, body)
	}
}

func TestExtendTellsTheChatThatWaits(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	s.OnResolved("asks", &waiter{until: map[string]time.Time{}})
	tk, err := s.RequestApproval(ctx, ApprovalRequest{Asker: "asks", Ref: "ask_1", Title: "Pay?", Chat: "chat_1", TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	var heard []string
	s.OnChat(func(chat string) { heard = append(heard, chat) })
	if _, err := s.Extend(ctx, tk.ID); err != nil {
		t.Fatal(err)
	}
	if len(heard) != 1 || heard[0] != "chat_1" {
		t.Fatalf("heard %v", heard)
	}
}
