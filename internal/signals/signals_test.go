package signals

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/work"
)

var clock = time.Unix(1_800_000_000, 0)

type fakeWorks struct {
	mu    sync.Mutex
	views []work.View
}

func (f *fakeWorks) List() []work.View {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.views)
}

func (f *fakeWorks) set(v ...work.View) {
	f.mu.Lock()
	f.views = v
	f.mu.Unlock()
}

func holding(id string, keys []string, apps ...string) work.View {
	v := work.View{ID: id, Named: keys}
	if len(apps) > 0 {
		v.Leases = []work.LeaseView{{Apps: apps}}
	}
	return v
}

type env struct {
	svc    *Service
	works  *fakeWorks
	flows  map[string][]Flow
	traces []string
	polls  [][]string
	onPoll func()
	mu     sync.Mutex
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{works: &fakeWorks{}, flows: map[string][]Flow{}}
	e.svc = New(Options{
		Store: st, Works: e.works, Now: func() time.Time { return clock },
		Flows: func(w string) []Flow { e.mu.Lock(); defer e.mu.Unlock(); return e.flows[w] },
		Poll: func(_ context.Context, boxes []string) {
			e.mu.Lock()
			e.polls = append(e.polls, boxes)
			f := e.onPoll
			e.mu.Unlock()
			if f != nil {
				f()
			}
		},
		Record: func(_ context.Context, w, kind string, data any) {
			e.mu.Lock()
			defer e.mu.Unlock()
			m := data.(map[string]any)
			s := w + ":" + kind + ":" + m["event"].(string)
			if c, ok := m["code"].(string); ok {
				s += ":" + c
			}
			e.traces = append(e.traces, s)
		},
	})
	return e
}

var all = Access{Mail: true, SMS: true, Notifications: true}

func smsTo(id, number, text string) SMS {
	return SMS{ID: id, Line: "tl_1", Number: number, From: "Greenleaf", Text: text, Code: msgscan.Code(text)}
}

func TestExactRecipientGoesToItsHolder(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", []string{"line:+15550100"}), holding("wk_b", nil))
	e.svc.FromSMS(ctx, smsTo("ts_1", "+15550100", "Your Greenleaf code is 482913"))
	if _, err := e.svc.Wait(ctx, "wk_b", all, Query{}, 0); !errors.Is(err, ErrTimeout) {
		t.Fatalf("other work got it: %v", err)
	}
	s, err := e.svc.Wait(ctx, "wk_a", all, Query{Kind: KindOTP, Channel: ChannelSMS}, 0)
	if err != nil || s.Code != "482913" || s.Match.Score != 1 || s.Match.Work != "wk_a" || !s.Claimed || s.To != "line:+15550100" {
		t.Fatalf("got %+v %v", s, err)
	}
	if !strings.Contains(s.Excerpt, "<code 6>") || strings.Contains(s.Excerpt, "482913") {
		t.Fatalf("excerpt %q", s.Excerpt)
	}
	if _, err := e.svc.Wait(ctx, "wk_a", all, Query{}, 0); !errors.Is(err, ErrTimeout) {
		t.Fatal("claimed twice")
	}
	if !slices.Equal(e.traces, []string{"wk_a:signal:matched:<code 6>", "wk_a:signal:claimed"}) {
		t.Fatalf("traces %v", e.traces)
	}
}

func TestATieGoesToNobody(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", nil, "com.greenleaf"), holding("wk_b", nil, "com.greenleaf@10"))
	for _, w := range []string{"wk_a", "wk_b"} {
		e.svc.Typed(work.With(ctx, &work.Work{ID: w}), "+1 (555) 010-0100")
		if _, err := e.svc.List(ctx, w, all); err != nil {
			t.Fatal(err)
		}
	}
	e.svc.FromSMS(ctx, smsTo("ts_1", "+15550100", "Your code is 482913"))
	for _, w := range []string{"wk_a", "wk_b"} {
		if l, _ := e.svc.List(ctx, w, all); len(l) != 0 {
			t.Fatalf("%s sees %+v", w, l)
		}
	}
}

func TestUnsureMatchHidesTheValue(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", nil, "com.greenleaf"))
	if _, err := e.svc.List(ctx, "wk_a", Access{}); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := e.svc.List(ctx, "wk_a", Access{Mail: true}); err != nil {
		t.Fatal(err)
	}
	e.svc.FromNotification(ctx, Notification{App: "com.greenleaf", AppLabel: "Greenleaf", Key: "k1", Title: "Greenleaf", Body: "Your code is 551 090"})
	l, err := e.svc.List(ctx, "wk_a", Access{Mail: true})
	if err != nil || len(l) != 1 || l[0].Code != "" || l[0].CodeLength != 6 || l[0].Match.Score != 0.5 || l[0].Claimed {
		t.Fatalf("list %+v %v", l, err)
	}
	s, err := e.svc.Wait(ctx, "wk_a", Access{Mail: true}, Query{App: "com.greenleaf"}, 0)
	if err != nil || s.Code != "551 090" {
		t.Fatalf("explicit claim %+v %v", s, err)
	}
	l, _ = e.svc.List(ctx, "wk_a", Access{Mail: true})
	if len(l) != 1 || l[0].Code != "551 090" || !l[0].Claimed {
		t.Fatalf("after claim %+v", l)
	}
}

func TestScoringNeverWidensAccess(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_nosms", nil), holding("wk_ok", nil))
	for _, w := range []string{"wk_nosms", "wk_ok"} {
		e.svc.Typed(work.With(ctx, &work.Work{ID: w}), "+15550100")
	}
	_, _ = e.svc.List(ctx, "wk_nosms", Access{Mail: true})
	_, _ = e.svc.List(ctx, "wk_ok", Access{SMS: true})
	e.svc.FromSMS(ctx, smsTo("ts_1", "+15550100", "code 482913"))
	if _, err := e.svc.Wait(ctx, "wk_nosms", Access{Mail: true}, Query{}, 0); !errors.Is(err, ErrTimeout) {
		t.Fatal("work without SMS access got an SMS code")
	}
	if s, err := e.svc.Wait(ctx, "wk_ok", Access{SMS: true}, Query{}, 0); err != nil || s.Code != "482913" || s.Match.Score != 0.6 {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestWaitIsWokenByAnArrival(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", []string{"alias:shop@alias.example"}))
	started := make(chan struct{}, 1)
	e.onPoll = func() {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	got := make(chan Signal, 1)
	go func() {
		s, err := e.svc.Wait(ctx, "wk_a", Access{Mail: true}, Query{Channel: ChannelMail}, time.Minute)
		if err != nil {
			t.Error(err)
		}
		got <- s
	}()
	<-started
	e.svc.FromMail(ctx, Mail{
		ID: "mm_1", Mailbox: "ma_1", From: "no-reply@shop.example", FromName: "Shop", To: []string{"shop@alias.example"}, Subject: "Confirm", Text: "Click below",
		Anchors: []msgscan.Anchor{{URL: "https://shop.example/verify?t=secret", Text: "Confirm email"}},
	})
	s := <-got
	if s.Kind != KindLink || s.Link == nil || s.Link.URL != "https://shop.example/verify?t=secret" || s.Link.Kind != msgscan.LinkConfirm {
		t.Fatalf("%+v", s)
	}
}

func TestMailIsPolledWhileAWorkWaits(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", nil))
	e.flows["wk_a"] = []Flow{{Host: "api.greenleaf.example", Method: "POST", Path: "/v1/auth/otp", At: clock.Add(-20 * time.Second)}}
	e.onPoll = func() {
		e.svc.FromMail(ctx, Mail{ID: "mm_1", Mailbox: "ma_2", From: "no-reply@mail.greenleaf.example", To: []string{"me@example.com"}, Subject: "Your Greenleaf code", Text: "Use A7K9QX to sign in", Code: msgscan.Code("Your Greenleaf code\nUse A7K9QX to sign in")})
	}
	acc := Access{Mail: true, Mailboxes: []string{"ma_2"}}
	s, err := e.svc.Wait(ctx, "wk_a", acc, Query{Channel: ChannelMail}, 30*time.Second)
	if err != nil || s.Code != "A7K9QX" || s.Match.Score != 0.9 {
		t.Fatalf("%+v %v", s, err)
	}
	e.mu.Lock()
	first := e.polls[0]
	e.mu.Unlock()
	if !slices.Equal(first, []string{"ma_2"}) {
		t.Fatalf("polls %v", first)
	}
	e.svc.FromMail(ctx, Mail{ID: "mm_2", Mailbox: "ma_1", From: "no-reply@greenleaf.example", Subject: "code", Text: "code 123456", Code: "123456"})
	if _, err := e.svc.Wait(ctx, "wk_a", acc, Query{}, 0); !errors.Is(err, ErrTimeout) {
		t.Fatal("code from a mailbox outside the list")
	}
}

func TestOneCodeNeverReachesTwo(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", []string{"line:+15550100"}))
	e.svc.FromSMS(ctx, smsTo("ts_1", "+15550100", "code 482913"))
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 8 {
		wg.Go(func() {
			if _, err := e.svc.Wait(ctx, "wk_a", all, Query{}, 0); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("claimed %d times", won)
	}
}

func TestALureIsAWarningOnly(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", []string{"account:ma_1"}))
	text := "Verify your email to finish: https://app.greenleaf.example/verify#token=abc"
	if !msgscan.Lure(text) {
		t.Fatal("the text no longer looks like a lure")
	}
	e.svc.FromMail(ctx, Mail{ID: "mm_1", Mailbox: "ma_1", From: "no-reply@greenleaf.example", Subject: "Welcome", Text: text, Lure: true})
	l, err := e.svc.List(ctx, "wk_a", all)
	if err != nil || len(l) != 1 || l[0].Link == nil || strings.Contains(l[0].Link.URL, "abc") || strings.Contains(l[0].Excerpt, "https://") {
		t.Fatalf("listed %+v %v", l, err)
	}
	s, err := e.svc.Wait(ctx, "wk_a", all, Query{Kind: KindLink}, 0)
	if err != nil || s.Link == nil || s.Link.URL != "https://app.greenleaf.example/verify#token=abc" || !s.Lure {
		t.Fatalf("claimed %+v %v", s, err)
	}
}

func TestDuplicatesAndPruning(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	n := Notification{App: "com.greenleaf", Key: "k1", Title: "Greenleaf", Body: "code 482913"}
	e.svc.FromNotification(ctx, n)
	e.svc.FromNotification(ctx, n)
	e.svc.FromNotification(ctx, Notification{App: "com.chat", Key: "k2", Title: "Bob", Body: "see you at 10"})
	if c, _ := e.svc.q.SignalCount(ctx); c != 1 {
		t.Fatalf("stored %d", c)
	}
	clock = clock.Add(Keep + time.Minute)
	defer func() { clock = clock.Add(-Keep - time.Minute) }()
	e.svc.Sweep(ctx)
	if c, _ := e.svc.q.SignalCount(ctx); c != 0 {
		t.Fatalf("kept %d", c)
	}
}

func TestInvalidRequests(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, q := range []Query{{Kind: "push"}, {Channel: "fax"}, {From: strings.Repeat("x", 101)}, {App: strings.Repeat("a", 256)}} {
		if _, err := e.svc.Wait(ctx, "wk_a", all, q, 0); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", q, err)
		}
	}
	if _, err := e.svc.Wait(ctx, "", all, Query{}, 0); !errors.Is(err, ErrInvalid) {
		t.Error("empty work")
	}
	if err := e.svc.Expect("wk_a", Access{}, Query{}, time.Minute); !errors.Is(err, ErrDenied) {
		t.Error("expect without access")
	}
}

func TestTheCodeOfWhatStartedAWorkIsItsOwn(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", nil), holding("wk_b", nil))
	e.svc.Started("wk_a", "sms:ts_1")
	e.svc.Started("wk_b", "sms:ts_0")
	for _, w := range []string{"wk_a", "wk_b"} {
		if _, err := e.svc.List(ctx, w, all); err != nil {
			t.Fatal(err)
		}
	}
	e.svc.FromSMS(ctx, smsTo("ts_1", "+15550100", "Your code is 482913"))
	if l, _ := e.svc.List(ctx, "wk_b", all); len(l) != 0 {
		t.Fatalf("another work sees %+v", l)
	}
	if s, err := e.svc.Wait(ctx, "wk_a", all, Query{Kind: KindOTP}, 0); err != nil || s.Code != "482913" {
		t.Fatalf("%+v %v", s, err)
	}
	e.svc.FromSMS(ctx, smsTo("ts_2", "+15550100", "Your code is 111222"))
	if _, err := e.svc.Wait(ctx, "wk_a", all, Query{Kind: KindOTP}, 0); !errors.Is(err, ErrTimeout) {
		t.Fatalf("a code of another message came with it: %v", err)
	}
}

func TestTheExcerptHidesACodeHoweverItIsGrouped(t *testing.T) {
	for _, c := range []struct{ text, code string }{{"Your code is 739-204", "739 204"}, {"Log in for booking 739204 https://greenleaf.example/login", ""}} {
		if got := excerpt(c.text, c.code); strings.Contains(got, "204") || !strings.Contains(got, "<code 6>") {
			t.Errorf("%q", got)
		}
	}
}
