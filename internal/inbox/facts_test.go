package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func question(t *testing.T, s *Service, r QuestionRequest) InboxItem {
	t.Helper()
	if r.Title == "" {
		r.Title, r.Options = "Which one?", []string{"A", "B"}
	}
	id, err := s.Ask(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	return get(t, s, id)
}

func get(t *testing.T, s *Service, id string) InboxItem {
	t.Helper()
	it, err := s.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func TestAQuestionCanBeDeclined(t *testing.T) {
	s, _ := newSvc(t)
	rec := &recorder{}
	s.OnResolved("x", rec)
	it := question(t, s, QuestionRequest{Asker: "x", Ref: "r"})
	if err := s.Decide(t.Context(), it.ID, it.Nonce, AllowOnce); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a question was allowed: %v", err)
	}
	if err := s.Decide(In(t.Context(), "bell"), it.ID, it.Nonce, Deny); err != nil {
		t.Fatal(err)
	}
	if got := get(t, s, it.ID); got.Status != StatusDenied || got.AnsweredIn != "bell" || got.AnsweredAt == 0 || got.NeedsYou {
		t.Fatalf("%+v", got)
	}
	if len(rec.got) != 1 || rec.got[0].Decision != Deny || rec.got[0].Kind != KindQuestion {
		t.Fatalf("%+v", rec.got)
	}
}

func TestASignInIsDeclinedByItsAsker(t *testing.T) {
	s, _ := newSvc(t)
	var got []Resolution
	var fails error
	s.OnResolved("signin", CallbackFunc(func(ctx context.Context, r Resolution) error {
		got = append(got, r)
		if fails != nil {
			return fails
		}
		return s.Close(ctx, r.ItemID, StatusDenied)
	}))
	id, err := s.SignIn(t.Context(), SignInItem{Asker: "signin", Request: "sig_1", Sender: "Claude", Title: "Sign in to Shop"})
	if err != nil {
		t.Fatal(err)
	}
	it := get(t, s, id)
	if err := s.Decide(t.Context(), id, "wrong", Deny); !errors.Is(err, ErrNotPending) || len(got) != 0 {
		t.Fatalf("a wrong code declined it: %v", err)
	}
	fails = errors.New("closed")
	if err := s.Decide(t.Context(), id, it.Nonce, Deny); !errors.Is(err, ErrNotPending) {
		t.Fatal(err)
	}
	fails = nil
	if err := s.Decide(In(t.Context(), "home"), id, it.Nonce, Deny); err != nil {
		t.Fatal(err)
	}
	if now := get(t, s, id); now.Status != StatusDenied || now.AnsweredIn != "home" || got[0].Ref != "sig_1" {
		t.Fatalf("%+v %+v", now, got)
	}
}

func TestAnAnswerThatDoesNothingSaysSo(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store.Q, time.Now, store.NopLogger())
	Register(e.API, s)
	e.Start()
	e.Owner()
	why := error(&NothingError{Why: "The mail no longer waits."})
	s.OnResolved("x", CallbackFunc(func(context.Context, Resolution) error { return why }))
	for want, err := range map[string]error{"The mail no longer waits.": why, settledBefore: errors.New("an internal detail")} {
		why = err
		it := question(t, s, QuestionRequest{Asker: "x", Ref: "r"})
		code, body := e.Do(http.MethodPost, "/api/v1/inbox/"+it.ID+"/answer", `{"answer":"A","nonce":"`+it.Nonce+`","place":"home"}`)
		if code != http.StatusConflict || !strings.Contains(body, `"no-effect"`) || strings.Contains(body, "internal detail") {
			t.Fatalf("%d %s", code, body)
		}
		got := get(t, s, it.ID)
		if got.Status != StatusAnswered || got.AnsweredIn != "home" || got.Result == nil || got.Result.State != ResultNothing || got.Result.Reason != want || got.Result.At == 0 {
			t.Fatalf("%+v %+v", got, got.Result)
		}
	}
	it := question(t, s, QuestionRequest{Asker: "x", Ref: "r"})
	if code, body := e.Do(http.MethodPost, "/api/v1/inbox/"+it.ID+"/answer", `{"answer":"A","nonce":"`+it.Nonce+`","place":"elsewhere"}`); code != 422 {
		t.Fatalf("%d %s", code, body)
	}
}

func TestARequestSettledElsewhereClosesQuietly(t *testing.T) {
	s, _ := newSvc(t)
	rec := &recorder{}
	s.OnResolved("x", rec)
	a := question(t, s, QuestionRequest{Asker: "x", Ref: "r"})
	b := question(t, s, QuestionRequest{Asker: "x", Ref: "other"})
	c := question(t, s, QuestionRequest{Asker: "y", Ref: "r"})
	s.Settle(t.Context(), "x", "r", StatusAnswered, "B", "C")
	if got := get(t, s, a.ID); got.Status != StatusAnswered || got.Answer != "B" || got.AnsweredIn != InChange || got.AnsweredAt == 0 {
		t.Fatalf("%+v", got)
	}
	for _, it := range []InboxItem{b, c} {
		if get(t, s, it.ID).Status != StatusPending {
			t.Fatal("another request was closed")
		}
	}
	if len(rec.got) != 0 {
		t.Fatalf("the asker was told: %+v", rec.got)
	}
	if err := s.Answer(t.Context(), a.ID, a.Nonce, "A"); !errors.Is(err, ErrNotPending) {
		t.Fatal(err)
	}
}

func TestTheFactsOfARequestStandApart(t *testing.T) {
	s, c := newSvc(t)
	facts := Facts{
		Effect: "Sends it", Warning: WarnSends, To: "kim@example.com", Quote: &InboxQuote{By: "Kim", Text: strings.Repeat("x", 5000)},
		Added: slices.Repeat([]InboxRight{{Name: "net", Skill: "shop"}}, 100), Kept: []InboxRight{{Name: "calendar.read"}}, Calendar: "unread",
	}
	it := question(t, s, QuestionRequest{Asker: "x", Ref: "r", SenderKey: "agent:token:tok_1", TTL: 7 * 24 * time.Hour, Facts: facts})
	if it.Effect != "Sends it" || it.Warning != WarnSends || it.To != "kim@example.com" || it.Calendar != "unread" || len(it.Kept) != 1 {
		t.Fatalf("%+v", it)
	}
	if len(it.Added) != maxRights || len(it.Quote.Text) > maxQuote+4 {
		t.Fatalf("%d rights, %d of the quote", len(it.Added), len(it.Quote.Text))
	}
	if it.ExpiresAt != c.now().Add(7*24*time.Hour).Unix() {
		t.Fatal("a week was cut")
	}
	if plain := question(t, s, QuestionRequest{Asker: "x", Ref: "p"}); plain.Effect+plain.Warning+plain.To+plain.Calendar != "" || plain.Quote != nil || plain.Result != nil {
		t.Fatalf("%+v", plain)
	}
}

func TestAnAskerIsNamedByItsKey(t *testing.T) {
	for key, want := range map[string]InboxAsker{
		"agent:skill:shop":    {Kind: "skill", ID: "shop"},
		"agent:token:tok_1":   {Kind: "program", ID: "tok_1"},
		"agent:token-tok-1":   {Kind: "program", ID: "tok_1"},
		"agent:agent:builtin": {Kind: "agent", ID: "builtin"},
		"mail:token:tok_1":    {Kind: "program", ID: "tok_1"},
		"mail:token:builtin":  {Kind: "agent", ID: "builtin"},
		"mail:Assistant":      {Kind: "agent"},
		"numbers:token:tok_1": {Kind: "program", ID: "tok_1"},
		"numbers:token:":      {Kind: "agent"},
		"numbers:failed":      {Kind: "system"},
		"skills:shop":         {Kind: "system"},
		"app:com.example.app": {Kind: "app", ID: "com.example.app"},
		"":                    {Kind: "system"},
	} {
		if got := askerOf(db.InboxItem{Source: "agent", SenderKey: key}); got != want {
			t.Errorf("%q: %+v", key, got)
		}
	}
}

func TestOnlyRequestsAreCountedAsWaiting(t *testing.T) {
	s, _ := newSvc(t)
	it := question(t, s, QuestionRequest{Asker: "x", Ref: "r"})
	if _, err := s.RequestApproval(t.Context(), ApprovalRequest{Asker: "x", Title: "Pay?"}); err != nil {
		t.Fatal(err)
	}
	if n := s.Counts(t.Context()).Waiting; n != 2 {
		t.Fatal(n)
	}
	if err := s.Decide(t.Context(), it.ID, it.Nonce, Deny); err != nil {
		t.Fatal(err)
	}
	if n := s.Counts(t.Context()).Waiting; n != 1 {
		t.Fatal(n)
	}
}

func TestAResultIsKeptWithItsRequest(t *testing.T) {
	s, _ := newSvc(t)
	it := question(t, s, QuestionRequest{Asker: "x", Ref: "r"})
	s.Report(t.Context(), it.ID, InboxResult{State: ResultDone})
	if get(t, s, it.ID).Result != nil {
		t.Fatal("an open request has a result")
	}
	if err := s.Answer(t.Context(), it.ID, it.Nonce, "A"); err != nil {
		t.Fatal(err)
	}
	s.Report(t.Context(), it.ID, InboxResult{State: ResultFailed, Reason: strings.Repeat("no ", 500), Thread: "thr_1"})
	s.Report(t.Context(), "", InboxResult{State: ResultDone})
	b, _ := json.Marshal(get(t, s, it.ID).Result)
	var got InboxResult
	if json.Unmarshal(b, &got) != nil || got.State != ResultFailed || got.Thread != "thr_1" || len(got.Reason) > maxFact+4 {
		t.Fatalf("%s", b)
	}
}
