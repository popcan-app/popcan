package signals

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/msgscan"
)

func confirmMail(id, to, link string) Mail {
	return Mail{ID: id, Mailbox: "ma_1", From: "no-reply@shop.example", To: []string{to}, Subject: "Welcome", Text: "One more step", Anchors: []msgscan.Anchor{{URL: link, Text: "Confirm email"}}}
}

func claimed(t *testing.T, e *env, ctx context.Context, wk string, m Mail) Signal {
	t.Helper()
	e.svc.FromMail(ctx, m)
	s, err := e.svc.Wait(ctx, wk, all, Query{Kind: KindLink}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func later(t *testing.T, d time.Duration) {
	was := clock
	clock = clock.Add(d)
	t.Cleanup(func() { clock = was })
}

func TestALinkBelongsToWhoClaimedItAndOpensOnce(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", []string{"account:ma_1"}), holding("wk_b", nil))
	const link = "https://shop.example/verify?t=secret"
	sig := claimed(t, e, ctx, "wk_a", confirmMail("mm_1", "me@example.com", link))
	if b, _ := json.Marshal(sig); strings.Contains(string(b), "secret") {
		t.Fatalf("the address was handed out: %s", b)
	}
	for name, try := range map[string]func() error{
		"another work": func() error { _, err := e.svc.Link(ctx, "wk_b", all, sig.ID); return err },
		"no work":      func() error { _, err := e.svc.Link(ctx, "", all, sig.ID); return err },
		"another chat": func() error {
			_, err := e.svc.Link(chatref.With(ctx, chatref.Ref{Chat: "c1"}), "wk_b", all, sig.ID)
			return err
		},
		"an unknown signal": func() error { _, err := e.svc.Link(ctx, "wk_a", all, "sg_no"); return err },
	} {
		if err := try(); !errors.Is(err, ErrNoLink) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := e.svc.Link(ctx, "wk_a", Access{SMS: true}, sig.ID); !errors.Is(err, ErrDenied) {
		t.Fatalf("mail is closed to the caller now: %v", err)
	}
	l, err := e.svc.Link(ctx, "wk_a", all, sig.ID)
	if err != nil || l.URL != link || l.Site != "shop.example" || l.Risk != "" || l.Exact || len(l.Sites) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 8 {
		wg.Go(func() {
			if e.svc.OpenLink(ctx, "wk_a", l) == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("opened %d times", won)
	}
	if l, err = e.svc.Link(ctx, "wk_a", all, sig.ID); err != nil || !l.Opened || !errors.Is(e.svc.OpenLink(ctx, "wk_a", l), ErrOpened) {
		t.Fatalf("%+v %v", l, err)
	}
	if err := e.svc.LinkStrayed(ctx, "wk_a", l, "other.example"); err != nil {
		t.Fatal(err)
	}
	if l, _ = e.svc.Link(ctx, "wk_a", all, sig.ID); l.Strayed != "other.example" || e.svc.OpenLink(ctx, "wk_a", l) != nil || !errors.Is(e.svc.OpenLink(ctx, "wk_a", l), ErrOpened) {
		t.Fatalf("a link that strayed opens once more: %+v", l)
	}
}

func TestAnUnclaimedLinkOpensForNobody(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", []string{"account:ma_1"}))
	e.svc.FromMail(ctx, confirmMail("mm_1", "me@example.com", "https://shop.example/verify?t=secret"))
	l, err := e.svc.List(ctx, "wk_a", all)
	if err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	if _, err := e.svc.Link(ctx, "wk_a", all, l[0].ID); !errors.Is(err, ErrNoLink) {
		t.Fatal(err)
	}
}

func TestOnlyWhatATaskDidBeforeTheMailCounts(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", []string{"account:ma_1"}))
	e.flows["wk_a"] = []Flow{
		{Host: "api.app.example", Method: "POST", Path: "/v1/login", At: clock},
		{Host: "ads.example", Method: "GET", Path: "/login", At: clock},
		{Host: "late.example", Method: "POST", Path: "/login", At: clock.Add(2 * time.Minute)},
	}
	e.svc.Visits(ctx, "wk_a", "www.shop.example")
	later(t, time.Minute)
	sig := claimed(t, e, ctx, "wk_a", confirmMail("mm_1", "shop-x7@alias.example", "https://click.example.net/q1"))
	later(t, time.Minute)
	e.svc.Visits(ctx, "wk_a", "click.example.net")
	e.svc.Given(ctx, "wk_a", "shop-x7@alias.example")
	l, err := e.svc.Link(ctx, "wk_a", all, sig.ID)
	if err != nil || strings.Join(l.Sites, " ") != "app.example shop.example" || l.Exact {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestAnAddressMadeForATaskIsItsOwn(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	chat := chatref.With(ctx, chatref.Ref{Chat: "c1"})
	e.works.set(holding("wk_1", nil), holding("wk_b", nil))
	e.svc.Given(chat, "wk_1", "shop-x7@alias.example")
	_, _ = e.svc.List(ctx, "wk_b", all)
	e.works.set(holding("wk_2", nil), holding("wk_b", nil))
	later(t, time.Minute)
	sig := claimed(t, e, chat, "wk_2", confirmMail("mm_1", "Shop-X7@alias.example", "https://click.example.net/q1"))
	if sig.Match.Score < weightGiven {
		t.Fatalf("%+v", sig.Match)
	}
	e.works.set(holding("wk_3", nil))
	l, err := e.svc.Link(chat, "wk_3", all, sig.ID)
	if err != nil || !l.Exact {
		t.Fatalf("the chat goes on in another work: %+v %v", l, err)
	}
	e.works.set(holding("wk_c", []string{"alias:me@example.com", "account:ma_1"}))
	sig = claimed(t, e, ctx, "wk_c", confirmMail("mm_2", "me@example.com", "https://click.example.net/q2"))
	if l, err = e.svc.Link(ctx, "wk_c", all, sig.ID); err != nil || l.Exact {
		t.Fatalf("a leased name is no proof that the address is the task's: %+v %v", l, err)
	}
}

func TestTheWordsOfALinkTellItsRisk(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", []string{"account:ma_1"}))
	m := confirmMail("mm_1", "me@example.com", "https://shop.example/confirm/1")
	m.Anchors[0].Text = "Confirm payment"
	sig := claimed(t, e, ctx, "wk_a", m)
	if l, err := e.svc.Link(ctx, "wk_a", all, sig.ID); err != nil || l.Risk != msgscan.RiskPayment {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestTheExcerptHidesALinkThatHoldsTheCode(t *testing.T) {
	got := excerpt("Your code is 482913 or https://shop.example/v?code=482913&token=topsecret now", "482913")
	if got != "Your code is <code 6> or <link> now" {
		t.Fatal(got)
	}
}

func TestTheRiskOfALinkStaysWithIt(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("wk_a", []string{"account:ma_1"}))
	m := confirmMail("mm_1", "me@example.com", "https://shop.example/confirm/1")
	m.Subject = "Confirm your new email address"
	sig := claimed(t, e, ctx, "wk_a", m)
	l, err := e.svc.Link(ctx, "wk_a", all, sig.ID)
	if err != nil || l.Risk != msgscan.RiskEmail {
		t.Fatalf("%+v %v", l, err)
	}
	if err := e.svc.AskedAboutLink(ctx, l, "ask_1"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AskedAboutLink(ctx, l, "ask_2"); !errors.Is(err, ErrOpened) {
		t.Fatalf("asked twice: %v", err)
	}
	if err := e.svc.OpenLink(ctx, "wk_a", l); !errors.Is(err, ErrOpened) {
		t.Fatalf("opened from before the question: %v", err)
	}
}
