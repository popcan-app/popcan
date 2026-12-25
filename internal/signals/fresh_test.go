package signals

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/work"
)

func started(id string, keys ...string) work.View {
	v := holding(id, keys)
	v.Started = clock.Unix()
	return v
}

func codeMail(id, to, code string) Mail {
	return Mail{ID: id, Mailbox: "ma_1", From: "no-reply@greenleaf.example", To: []string{to}, Subject: "Your code", Text: "Your code is " + code, Code: code}
}

func TestACodeFromBeforeTheWorkIsNotItsOwn(t *testing.T) {
	for _, keys := range [][]string{nil, {"account:ma_1"}} {
		e := newEnv(t)
		ctx := context.Background()
		e.svc.FromMail(ctx, codeMail("mm_1", "me@example.com", "111111"))
		later(t, time.Minute)
		e.works.set(started("wk_a", keys...))
		later(t, 2*time.Second)
		in := work.With(ctx, &work.Work{ID: "wk_a"})
		e.svc.Typed(in, "me@example.com")
		if s, err := e.svc.Wait(in, "wk_a", all, Query{}, 0); !errors.Is(err, ErrTimeout) {
			t.Fatalf("an old code: %+v %v", s, err)
		}
		if l, err := e.svc.List(in, "wk_a", all); err != nil || len(l) != 0 {
			t.Fatal(l, err)
		}
		later(t, 2*time.Second)
		e.svc.FromMail(ctx, codeMail("mm_2", "me@example.com", "222222"))
		later(t, time.Minute)
		if s, err := e.svc.Wait(in, "wk_a", all, Query{}, 0); err != nil || s.Code != "222222" {
			t.Fatalf("the code that came between: %+v %v", s, err)
		}
	}
}

func TestACodeFromBeforeTheAddressWasTypedAgainIsOld(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	in := work.With(ctx, &work.Work{ID: "wk_a"})
	e.works.set(started("wk_a", "account:ma_1"))
	e.svc.Typed(in, "me@example.com")
	later(t, time.Second)
	e.svc.FromMail(ctx, codeMail("mm_1", "me@example.com", "111111"))
	later(t, time.Second)
	e.svc.Typed(in, "other@example.com")
	later(t, time.Minute)
	e.svc.Typed(in, "me@example.com")
	if s, err := e.svc.Wait(in, "wk_a", all, Query{}, 0); !errors.Is(err, ErrTimeout) {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestAChatFindsTheCodeItsEarlierWorkAskedFor(t *testing.T) {
	e := newEnv(t)
	chat := chatref.With(context.Background(), chatref.Ref{Chat: "c1"})
	e.works.set(started("wk_1"))
	e.svc.Typed(work.With(chat, &work.Work{ID: "wk_1"}), "me@example.com")
	later(t, time.Minute)
	e.works.set()
	e.svc.FromMail(context.Background(), codeMail("mm_1", "me@example.com", "111111"))
	later(t, time.Minute)
	e.works.set(started("wk_2"))
	if s, err := e.svc.Wait(chat, "wk_2", all, Query{}, 0); err != nil || s.Code != "111111" {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestTheMessageThatStartedAWorkIsNotTooOldForIt(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.svc.FromMail(ctx, codeMail("mm_1", "me@example.com", "111111"))
	later(t, 5*time.Second)
	e.works.set(started("wk_a"))
	e.svc.Started("wk_a", "mail:mm_1")
	if s, err := e.svc.Wait(ctx, "wk_a", all, Query{}, 0); err != nil || s.Code != "111111" {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestAMailSeenLateCountsFromWhenItWasSent(t *testing.T) {
	for name, c := range map[string]struct {
		age time.Duration
		ok  bool
	}{"now": {0, true}, "sender's clock": {90 * time.Second, true}, "seen late": {4 * time.Minute, false}, "seen very late": {20 * time.Minute, false}, "time zone": {time.Hour, true}} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			e.works.set(started("wk_a", "account:ma_1"))
			later(t, 5*time.Second)
			m := codeMail("mm_1", "me@example.com", "111111")
			m.Sent = clock.Add(-c.age)
			e.svc.FromMail(ctx, m)
			if _, err := e.svc.Wait(ctx, "wk_a", all, Query{}, 0); (err == nil) != c.ok {
				t.Fatal(err)
			}
		})
	}
}
