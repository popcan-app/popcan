package asks

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

type env struct {
	*Service
	in     *inbox.Service
	policy *agentpolicy.Policy
	now    *time.Time
	audit  *[]string
	closed *[]Ask
}

func asksFirst() *agentpolicy.Policy {
	return &agentpolicy.Policy{Working: true, Read: agentpolicy.ReadCodes, Phone: agentpolicy.Yes, SignIn: agentpolicy.Ask, Send: agentpolicy.Ask, Spend: agentpolicy.Ask, Delete: agentpolicy.Ask, PayCurrency: "EUR"}
}

func alone() agentpolicy.Policy {
	p := *asksFirst()
	p.SignIn, p.Send, p.Delete = agentpolicy.SignInSaved, agentpolicy.Limit, agentpolicy.Yes
	return p
}

func pays(p agentpolicy.Policy, limit, day int64) agentpolicy.Policy {
	p.Spend, p.PayLimit, p.PayDayLimit = agentpolicy.Limit, limit, day
	return p
}

func neverPays() agentpolicy.Policy {
	p := pays(alone(), 100, 100)
	p.Spend = agentpolicy.Never
	return p
}

func setup(t testing.TB) env {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	log := slog.New(slog.DiscardHandler)
	e := env{in: inbox.New(st.Q, clock, log), policy: asksFirst(), now: &now, audit: &[]string{}, closed: &[]Ask{}}
	var mu sync.Mutex
	e.Service = New(Deps{
		Q: st.Q, Inbox: e.in, Now: clock, Log: log, Policy: func(context.Context) agentpolicy.Policy { return *e.policy },
		Audit: func(_ context.Context, actor, action, target string) {
			mu.Lock()
			*e.audit = append(*e.audit, actor+" "+action+" "+target)
			mu.Unlock()
		},
	})
	e.in.OnResolved(Asker, inbox.CallbackFunc(e.Resolved))
	e.OnClosed(func(_ context.Context, a Ask) { *e.closed = append(*e.closed, a) })
	return e
}

func (e env) req(t *testing.T, c Caller, r Request) Ask {
	t.Helper()
	a, err := e.Request(t.Context(), c, r)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (e env) decide(t *testing.T, a Ask, d inbox.Decision) {
	t.Helper()
	it, err := e.in.Get(t.Context(), a.Item)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.in.Decide(t.Context(), a.Item, it.Nonce, d); err != nil {
		t.Fatal(err)
	}
}

func pay(amount, currency, to string) Request {
	n, ok := askform.Amount(amount)
	return Request{Kind: KindPay, Action: "shop#buy", Step: 2, Title: "Pay", Amount: n, Known: ok, Currency: currency, To: to}
}

func runOf(id, after string) Caller {
	return Caller{Key: "skill:shop", Label: "Skill shop", Run: id, After: after, Unattended: true}
}

func TestConfirmationsFollowTheSwitch(t *testing.T) {
	e := setup(t)
	r := Request{Kind: KindConfirm, Action: "x", Title: "Send it"}
	if a := e.req(t, runOf("run_1", ""), r); a.Status != StatusPending {
		t.Fatal(a)
	}
	*e.policy = alone()
	a := e.req(t, runOf("run_2", ""), r)
	if a.Status != StatusAllowed || !a.Auto {
		t.Fatal(a)
	}
	if got := *e.audit; len(got) != 1 || got[0] != "skill:shop auto-approve "+a.ID {
		t.Fatal(got)
	}
	items, _, err := e.in.List(t.Context(), inbox.FilterAll, "", 10)
	if err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	for _, it := range items {
		if it.Kind == inbox.KindInfo && (it.Unread || it.NeedsYou || !strings.Contains(it.Body, "Send it")) {
			t.Error("an automatic approval is shown and does not call the owner", it)
		}
	}
	if a := e.req(t, runOf("run_3", ""), pay("1", "EUR", "Shop")); a.Status != StatusPending {
		t.Error("the confirmation switch must not cover payments", a)
	}
}

func TestPaymentLimits(t *testing.T) {
	for name, tc := range map[string]struct {
		p    agentpolicy.Policy
		r    Request
		auto bool
	}{
		"off":                    {alone(), pay("1", "EUR", "S"), false},
		"on":                     {pays(*asksFirst(), 1000, 1000), pay("900", "EUR", "S"), true},
		"no limit for one":       {pays(*asksFirst(), 0, 100), pay("1", "EUR", "S"), false},
		"no limit for a day":     {pays(*asksFirst(), 100, 0), pay("1", "EUR", "S"), false},
		"never":                  {neverPays(), pay("1", "EUR", "S"), false},
		"unknown amount":         {pays(*asksFirst(), 1000, 1000), Request{Kind: KindPay, Title: "Pay"}, false},
		"at the limit":           {pays(*asksFirst(), 20, 1000), pay("20", "EUR", "S"), true},
		"above the limit":        {pays(*asksFirst(), 20, 1000), pay("20.001", "EUR", "S"), false},
		"other currency":         {pays(*asksFirst(), 20, 1000), pay("1", "USD", "S"), false},
		"day limit":              {pays(*asksFirst(), 1000, 20), pay("20.01", "EUR", "S"), false},
		"other currency per day": {pays(*asksFirst(), 1000, 20), pay("1", "JPY", "S"), false},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			*e.policy = tc.p
			if a := e.req(t, runOf("run_1", ""), tc.r); (a.Status == StatusAllowed) != tc.auto {
				t.Fatal(a)
			}
		})
	}
}

func TestTheDayLimitHoldsForPaymentsAtOnce(t *testing.T) {
	e := setup(t)
	*e.policy = pays(*asksFirst(), 1000, 50)
	var wg sync.WaitGroup
	var mu sync.Mutex
	passed := 0
	for i := range 12 {
		wg.Go(func() {
			r := pay("10", "EUR", "Shop")
			r.Step = i
			a, err := e.Request(t.Context(), runOf("run_1", ""), r)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Error(err)
			} else if a.Status == StatusAllowed {
				passed++
			}
		})
	}
	wg.Wait()
	if passed != 5 {
		t.Fatal(passed)
	}
	*e.now = e.now.Add(25 * time.Hour)
	if a := e.req(t, runOf("run_2", ""), pay("50", "EUR", "Shop")); a.Status != StatusAllowed {
		t.Fatal("a day later the sum starts again", a)
	}
	if a := e.req(t, runOf("run_2", ""), pay("1", "EUR", "Shop")); a.Status != StatusPending {
		t.Fatal(a)
	}
}

func TestARepeatedRunDoesNotCountItsPaymentTwice(t *testing.T) {
	e := setup(t)
	*e.policy = pays(*asksFirst(), 1000, 10)
	if a := e.req(t, runOf("run_1", ""), pay("10", "EUR", "Shop")); a.Status != StatusAllowed {
		t.Fatal(a)
	}
	if a := e.req(t, runOf("run_2", "run_1"), pay("10", "EUR", "Shop")); a.Status != StatusAllowed {
		t.Fatal("the run that goes on asks for the same payment again", a)
	}
	e.policy.Spend = agentpolicy.Ask
	if a := e.req(t, runOf("run_3", "run_2"), pay("10", "EUR", "Shop")); a.Status != StatusPending {
		t.Fatal("an automatic yes does not outlive the switch", a)
	}
}

func TestAnApprovalIsForOnePaymentOnly(t *testing.T) {
	base := pay("10", "EUR", "Shop")
	change := func(f func(*Request)) Request { r := base; f(&r); return r }
	for name, tc := range map[string]struct {
		c  Caller
		r  Request
		ok bool
	}{
		"the same":            {runOf("run_2", "run_1"), base, true},
		"more money":          {runOf("run_2", "run_1"), change(func(r *Request) { r.Amount++ }), false},
		"another currency":    {runOf("run_2", "run_1"), change(func(r *Request) { r.Currency = "USD" }), false},
		"another recipient":   {runOf("run_2", "run_1"), change(func(r *Request) { r.To = "Shop 2" }), false},
		"another step":        {runOf("run_2", "run_1"), change(func(r *Request) { r.Step++ }), false},
		"another function":    {runOf("run_2", "run_1"), change(func(r *Request) { r.Action = "shop#tip" }), false},
		"another title":       {runOf("run_2", "run_1"), change(func(r *Request) { r.Title = "Pay twice" }), false},
		"an unknown amount":   {runOf("run_2", "run_1"), change(func(r *Request) { r.Known, r.Amount, r.Currency = false, 0, "" }), false},
		"a run of its own":    {runOf("run_2", ""), base, false},
		"after another run":   {runOf("run_2", "run_9"), base, false},
		"another skill's run": {Caller{Key: "skill:evil", Run: "run_2", After: "run_1", Unattended: true}, base, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			a := e.req(t, runOf("run_1", ""), base)
			e.decide(t, a, inbox.AllowOnce)
			got := e.req(t, tc.c, tc.r)
			if (got.Status == StatusAllowed) != tc.ok {
				t.Fatal(got)
			}
			if tc.ok {
				if again := e.req(t, tc.c, tc.r); again.Status != StatusPending {
					t.Fatal("one yes pays once", again)
				}
			}
		})
	}
	e := setup(t)
	a := e.req(t, runOf("run_1", ""), base)
	e.decide(t, a, inbox.AllowOnce)
	*e.now = e.now.Add(Fresh + time.Second)
	if got := e.req(t, runOf("run_2", "run_1"), base); got.Status != StatusPending {
		t.Fatal("an old yes is asked for again", got)
	}
}

func TestAChatStepIsUsedOnce(t *testing.T) {
	e := setup(t)
	c := Caller{Key: "agent:builtin", Chat: "cht_1", Unattended: true}
	r := Request{Kind: KindConfirm, Action: "net_fetch {}", Title: "Use net_fetch"}
	a := e.req(t, c, r)
	if a.Status != StatusPending || !e.Waiting(t.Context(), "cht_1") || e.Waiting(t.Context(), "") {
		t.Fatal(a)
	}
	if same := e.req(t, c, r); same.ID != a.ID {
		t.Fatal("one request at a time")
	}
	e.decide(t, a, inbox.AllowOnce)
	if e.Waiting(t.Context(), "cht_1") {
		t.Fatal("answered")
	}
	for name, other := range map[string]Caller{
		"another chat": {Key: "agent:builtin", Chat: "cht_2", Unattended: true}, "another caller": {Key: "token:t", Chat: "cht_1", Unattended: true}, "no chat": {Key: "agent:builtin", Unattended: true},
	} {
		if got := e.req(t, other, r); got.Status != StatusPending {
			t.Error(name, got)
		}
	}
	if got := e.req(t, c, r); got.Status != StatusAllowed || got.ID != a.ID {
		t.Fatal(got)
	}
	if got := e.req(t, c, r); got.Status != StatusPending {
		t.Fatal("the step was allowed once", got)
	}
}

func TestQuestions(t *testing.T) {
	e := setup(t)
	*e.policy = pays(alone(), 1000, 1000)
	r := Request{Kind: KindQuestion, Title: "Which size?", Fields: []askform.AskField{{Name: "size", Kind: askform.KindSize, Options: askform.OptionsOf("M", "L")}}}
	a := e.req(t, runOf("run_1", ""), r)
	if a.Status != StatusPending {
		t.Fatal("no switch answers a question", a)
	}
	it, _ := e.in.Get(t.Context(), a.Item)
	if err := e.in.Answer(t.Context(), a.Item, it.Nonce, `{"size":"XXL"}`); err == nil {
		t.Fatal("not one of the options")
	}
	if err := e.in.Answer(t.Context(), a.Item, it.Nonce, `{"size":"L"}`); err != nil {
		t.Fatal(err)
	}
	if got := e.req(t, runOf("run_2", "run_1"), r); got.Status != StatusAnswered || got.Answer != `{"size":"L"}` {
		t.Fatal(got)
	}
	if len(*e.closed) != 1 {
		t.Fatal(*e.closed)
	}
	if _, err := e.Request(t.Context(), runOf("run_1", ""), Request{Kind: KindQuestion, Title: "What is your password?"}); !errors.Is(err, askform.ErrInvalid) {
		t.Fatal(err)
	}
	if a := e.req(t, Caller{Key: "token:t"}, Request{Kind: KindQuestion, Title: "Which?", Options: []string{"A", "B"}}); a.Run != "" {
		t.Fatal(a)
	} else if _, err := e.Own(t.Context(), Caller{Key: "token:u"}, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("another client's question", err)
	}
}

func TestCardCodes(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	a := e.req(t, runOf("run_1", ""), pay("10", "EUR", "Shop"))
	other := e.req(t, runOf("run_1", ""), pay("11", "EUR", "Shop"))
	for name, try := range map[string]func() (string, string, string){
		"no code":         func() (string, string, string) { return "token:t", a.ID, "" },
		"a guess":         func() (string, string, string) { e.Code(ctx, "token:t", a.ID); return "token:t", a.ID, "guess" },
		"another client":  func() (string, string, string) { return "token:u", a.ID, e.Code(ctx, "token:t", a.ID) },
		"another request": func() (string, string, string) { return "token:t", other.ID, e.Code(ctx, "token:t", a.ID) },
		"a replaced code": func() (string, string, string) {
			c := e.Code(ctx, "token:t", a.ID)
			e.Code(ctx, "token:t", a.ID)
			return "token:t", a.ID, c
		},
		"after a bad guess": func() (string, string, string) {
			c := e.Code(ctx, "token:t", a.ID)
			_, _ = e.Answer(ctx, "token:t", a.ID, "x", Reply{})
			return "token:t", a.ID, c
		},
	} {
		h, id, c := try()
		if _, err := e.Answer(ctx, h, id, c, Reply{}); !errors.Is(err, ErrCode) {
			t.Error(name, err)
		}
	}
	late := e.Code(ctx, "token:t", a.ID)
	*e.now = e.now.Add(CodeTTL)
	if _, err := e.Answer(ctx, "token:t", a.ID, late, Reply{}); !errors.Is(err, ErrCode) {
		t.Fatal("expired", err)
	}
	if got, _ := e.Get(ctx, a.ID); got.Status != StatusPending {
		t.Fatal(got)
	}
	c := e.Code(ctx, "token:t", a.ID)
	if got, err := e.Answer(ctx, "token:t", a.ID, c, Reply{}); err != nil || got.Status != StatusAllowed {
		t.Fatal(got, err)
	}
	if _, err := e.Answer(ctx, "token:t", a.ID, c, Reply{}); !errors.Is(err, ErrClosed) {
		t.Fatal("once", err)
	}
	if e.Code(ctx, "token:t", a.ID) != "" {
		t.Fatal("no code for a closed request")
	}
	if got := (*e.audit)[len(*e.audit)-1]; got != "token:t ask-allow "+a.ID+":10.00:EUR" {
		t.Fatal(got)
	}
	it, _ := e.in.Get(ctx, a.Item)
	if it.Status != inbox.StatusAllowed {
		t.Fatal("the Inbox shows the same answer", it)
	}
}

func TestOneCodeIsSpentOnceUnderARace(t *testing.T) {
	e := setup(t)
	a := e.req(t, runOf("run_1", ""), pay("10", "EUR", "Shop"))
	c := e.Code(t.Context(), "token:t", a.ID)
	var wg sync.WaitGroup
	var mu sync.Mutex
	n := 0
	for range 16 {
		wg.Go(func() {
			if _, err := e.Answer(t.Context(), "token:t", a.ID, c, Reply{}); err == nil {
				mu.Lock()
				n++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if n != 1 || len(*e.closed) != 1 {
		t.Fatal(n, *e.closed)
	}
}

func TestSweep(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	lost := e.req(t, runOf("run_1", ""), pay("10", "EUR", "Shop"))
	e.in.OnResolved(Asker, inbox.CallbackFunc(func(context.Context, inbox.Resolution) error { return nil }))
	e.decide(t, lost, inbox.AllowOnce)
	e.in.OnResolved(Asker, inbox.CallbackFunc(e.Resolved))
	old := e.req(t, runOf("run_5", ""), pay("10", "EUR", "Shop"))
	e.Sweep(ctx)
	if got, _ := e.Get(ctx, lost.ID); got.Status != StatusAllowed {
		t.Fatal("an answer given right before a crash counts", got)
	}
	if got, _ := e.Get(ctx, old.ID); got.Status != StatusPending {
		t.Fatal(got)
	}
	*e.now = e.now.Add(UnattendedTTL + time.Second)
	e.Sweep(ctx)
	if got, _ := e.Get(ctx, old.ID); got.Status != StatusExpired {
		t.Fatal(got)
	}
	*e.now = e.now.Add(keep + time.Hour)
	e.Sweep(ctx)
	if _, err := e.Get(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestBadRequests(t *testing.T) {
	e := setup(t)
	for name, r := range map[string]Request{
		"no title": {Kind: KindConfirm}, "no kind": {Title: "x"}, "no currency": {Kind: KindPay, Title: "x", Known: true, Amount: 1},
		"negative": {Kind: KindPay, Title: "x", Known: true, Amount: -1, Currency: "EUR"}, "amount nobody knows": {Kind: KindPay, Title: "x", Amount: 5},
	} {
		if _, err := e.Request(t.Context(), runOf("run_1", ""), r); err == nil {
			t.Error(name)
		}
	}
	for i := range maxPendingOf {
		r := pay("1", "EUR", "Shop")
		r.Step = i
		e.req(t, runOf("run_1", ""), r)
	}
	if _, err := e.Request(t.Context(), runOf("run_1", ""), pay("2", "EUR", "Shop")); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
}

func FuzzAnswer(f *testing.F) {
	e := setup(f)
	a, err := e.Request(f.Context(), runOf("run_1", ""), Request{Kind: KindQuestion, Title: "Which size?", Fields: []askform.AskField{{Name: "size", Kind: askform.KindSize, Options: askform.OptionsOf("M", "L")}}})
	if err != nil {
		f.Fatal(err)
	}
	f.Add("code", `{"size":"M"}`, false)
	f.Add("", `{"size":"M"}`, true)
	f.Fuzz(func(t *testing.T, code, answer string, deny bool) {
		e.Code(t.Context(), "token:t", a.ID)
		if got, err := e.Answer(t.Context(), "token:t", a.ID, code, Reply{Answer: answer, Deny: deny}); err == nil {
			t.Fatalf("answered with %q: %+v", code, got)
		}
	})
}

func TestALimitIsTheOwnersWhateverTheSwitchesSay(t *testing.T) {
	e := setup(t)
	*e.policy = alone()
	limit := &askform.AskLimit{Channel: askform.ChannelSMS, Period: askform.PeriodDay, Used: 5, Limit: 5, Count: 1}
	r := Request{Kind: KindConfirm, Action: "send sms\nx", Title: "Send an SMS", Once: true, Limit: limit, Task: "task_1"}
	if _, ok := e.Answered(t.Context(), runOf("run_1", ""), r); ok {
		t.Fatal("answered before it was asked")
	}
	a := e.req(t, runOf("run_1", ""), r)
	if a.Status != StatusPending || a.Limit == nil || a.Limit.Text() != "5 of 5 SMS today" {
		t.Fatalf("%+v", a)
	}
	it, err := e.in.Get(t.Context(), a.Item)
	if err != nil || it.Limit == nil || *it.Limit != *limit || it.TaskID != "task_1" {
		t.Fatalf("%+v %v", it, err)
	}
	if _, ok := e.Answered(t.Context(), runOf("run_1", ""), r); ok {
		t.Fatal("a waiting request is no answer")
	}
	e.decide(t, a, inbox.AllowOnce)

	other := r
	other.Action = "send sms\ny"
	if _, ok := e.Answered(t.Context(), runOf("run_2", "run_1"), other); ok {
		t.Fatal("the yes covered another message")
	}
	if _, ok := e.Answered(t.Context(), runOf("run_9", ""), r); ok {
		t.Fatal("the yes covered another run")
	}
	again := r
	again.Limit = &askform.AskLimit{Channel: askform.ChannelSMS, Period: askform.PeriodDay, Used: 7, Limit: 5, Count: 1}
	if got, ok := e.Answered(t.Context(), runOf("run_2", "run_1"), again); !ok || got.Status != StatusAllowed {
		t.Fatal("the count went on and the yes was lost", got, ok)
	}
	for _, c := range []Caller{runOf("run_2", "run_1"), runOf("run_3", "run_2")} {
		if _, ok := e.Answered(t.Context(), c, r); ok {
			t.Fatal("one yes let two messages go")
		}
	}
}

func TestSomeRequestsOnlyTheOwnerAnswers(t *testing.T) {
	e := setup(t)
	*e.policy = pays(alone(), 1000, 1000)
	c := runOf("run_1", "")
	c.OnlyOwner = true
	confirm := Request{Kind: KindConfirm, Action: "x", Title: "Send it", Grant: "agent:send"}
	for _, r := range []Request{confirm, pay("1", "EUR", "Shop")} {
		a := e.req(t, c, r)
		if a.Status != StatusPending || a.Auto {
			t.Fatalf("%+v", a)
		}
		if it, err := e.in.Get(t.Context(), a.Item); err != nil || it.CanAlways {
			t.Fatalf("%+v %v", it, err)
		}
	}
	*e.policy = *asksFirst()
	free := e.req(t, runOf("run_2", ""), confirm)
	it, _ := e.in.Get(t.Context(), free.Item)
	if err := e.in.Decide(t.Context(), it.ID, it.Nonce, inbox.AllowAlways); err != nil {
		t.Fatal(err)
	}
	if a := e.req(t, runOf("run_3", ""), confirm); a.Status != StatusAllowed {
		t.Fatalf("the standing approval is not set up: %+v", a)
	}
	c.Run = "run_4"
	if a := e.req(t, c, confirm); a.Status != StatusPending {
		t.Fatalf("a standing approval covered it: %+v", a)
	}
}

func TestWhatTheOwnerDoesThemselvesWaitsAlsoWhileAgentsArePaused(t *testing.T) {
	e := setup(t)
	r := Request{Kind: KindConfirm, Action: "x", Title: "Sign in with a passkey"}
	for _, p := range []agentpolicy.Policy{alone(), {}} {
		*e.policy = p
		if a := e.req(t, Caller{Key: "passkeys", Own: true}, r); a.Status != StatusPending {
			t.Fatalf("%+v", a)
		}
	}
	if a := e.req(t, runOf("run_1", ""), r); a.Status != StatusDenied {
		t.Fatalf("a paused agent asked: %+v", a)
	}
}

func TestTheOwnersOwnWordsAnswerOptions(t *testing.T) {
	e := setup(t)
	for own, ok := range map[bool]bool{true: true, false: false} {
		f := []askform.AskField{{Name: "q1", Kind: askform.KindChoice, Options: askform.OptionsOf("A", "B"), Own: own}}
		a := e.req(t, Caller{Key: "agent:builtin", Chat: "chat_1"}, Request{Kind: KindQuestion, Title: "Which?", Fields: f})
		it, err := e.in.Get(t.Context(), a.Item)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.in.Answer(t.Context(), a.Item, it.Nonce, `{"q1":"Neither, take C"}`); (err == nil) != ok {
			t.Fatalf("own=%v: %v", own, err)
		}
	}
}

func TestATaskHasOneOpenQuestion(t *testing.T) {
	for name, tc := range map[string]struct {
		event       bool
		first, then string
		task        string
		open        int // of the first run
	}{
		"by the clock, other words": {false, "Which size?", "What size do you want?", "task_1", 0},
		"two events":                {true, "Answer Bo?", "Answer Ann?", "task_1", 2},
		"two events, same words":    {true, "Answer Bo?", "Answer Bo?", "task_1", 1},
		"no task":                   {false, "Which size?", "Which size?", "", 2},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			ask := func(chat, title string) Ask {
				return e.req(t, Caller{Key: "agent:builtin", Chat: chat, Unattended: true}, Request{Kind: KindQuestion, Title: title, Task: tc.task, EachRun: tc.event})
			}
			first := ask("chat_1", tc.first)
			second := ask("chat_1", "And which colour?")
			ask("chat_2", tc.then)
			open := 0
			for _, a := range []Ask{first, second} {
				if got, err := e.Get(t.Context(), a.ID); err != nil {
					t.Fatal(err)
				} else if got.Status == StatusPending {
					open++
				} else if it, _ := e.in.Get(t.Context(), a.Item); !got.Told() || it.Status != inbox.StatusExpired || it.Result == nil || it.Result.State != inbox.ResultAgain {
					t.Fatalf("%+v %+v", got, it)
				}
			}
			if open != tc.open {
				t.Fatalf("%d of the first run are open, want %d", open, tc.open)
			}
		})
	}
}

func TestATaskThatAsksEveryNightDoesNotFillTheRoom(t *testing.T) {
	e := setup(t)
	for i := range maxPendingOf + 5 {
		e.req(t, Caller{Key: "agent:builtin", Chat: "chat_" + strconv.Itoa(i), Unattended: true}, Request{Kind: KindQuestion, Title: "Which?", Task: "task_1"})
	}
}

func TestAnAnswerNobodyReadIsFoundAfterARestart(t *testing.T) {
	e := setup(t)
	ask := func(chat string, r Request, unattended bool) Ask {
		return e.req(t, Caller{Key: "agent:builtin", Chat: chat, Unattended: unattended}, r)
	}
	q := Request{Kind: KindQuestion, Title: "Which?", Options: []string{"A", "B"}}
	step := Request{Kind: KindConfirm, Action: "x", Title: "Allow it?"}
	mine, read, late := ask("chat_1", q, false), ask("chat_2", q, false), ask("chat_4", step, false)
	for _, a := range []Ask{mine, read} {
		it, _ := e.in.Get(t.Context(), a.Item)
		if err := e.in.Answer(t.Context(), a.Item, it.Nonce, "A"); err != nil {
			t.Fatal(err)
		}
	}
	e.decide(t, late, inbox.AllowOnce)
	e.Tell(t.Context(), read.ID)
	*e.now = e.now.Add(5 * time.Hour)
	if l := e.Untold(t.Context()); len(l) != 1 || l[0].ID != mine.ID {
		t.Fatalf("%+v", l)
	}
	*e.now = e.now.Add(24 * time.Hour)
	if l := e.Untold(t.Context()); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
}
