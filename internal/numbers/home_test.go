package numbers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox/fritzboxtest"
)

type homeEnv struct {
	*Service
	t     *testing.T
	box   *fritzboxtest.Box
	q     *db.Queries
	boxes map[string]*homeSeen
	again func() *Service
	line  string
	told  []string
}

func home(t *testing.T) *homeEnv {
	a, sec := apitest.New(t), memory.New()
	e := &homeEnv{t: t, box: fritzboxtest.New(t), q: a.Store.Q, boxes: map[string]*homeSeen{}}
	e.again = func() *Service {
		s := New(Options{
			Store: a.Store, Secrets: sec, Settings: &settingsFake{m: map[string]string{KeySendSMS: SendLimit}}, Now: e.box.Clock,
			Providers: []telephony.Provider{fritzbox.New(fritzbox.Options{Dial: e.box.Dial, Now: e.box.Clock, Wait: e.box.Wait, Confirmer: func(telephony.Credentials) fritzbox.Confirmer { return dialler{e.box} }})},
		})
		s.OnNew(func(_ context.Context, m NewSMS) { e.told = append(e.told, m.Text) })
		return s
	}
	e.Service = e.again()
	ctx := t.Context()
	id, err := sec.Put(ctx, "", secrets.Secret{Kind: secrets.KindPassword, Name: "Box", Value: fritzboxtest.Password})
	now := e.box.Clock().Unix()
	if err := errors.Join(err,
		e.q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: "ta_box", Provider: fritzbox.Kind, Name: "Hall", Account: fritzboxtest.User, SecretID: id, HookID: "hook", CreatedAt: now}),
		e.q.TelBoxInsert(ctx, db.TelBoxInsertParams{AccountID: "ta_box", Address: fritzboxtest.Host, Certificate: e.box.Certificate(), Numbers: "[]", CreatedAt: now}),
	); err != nil {
		t.Fatal(err)
	}
	if acc, err := e.Refresh(ctx, "ta_box"); err != nil || acc.Error != "" {
		t.Fatal(acc, err)
	}
	l, ok, err := e.lineFor(ctx, "ta_box", fritzboxtest.Number)
	if err != nil || !ok {
		t.Fatal(err)
	}
	e.line = l.ID
	return e
}

func (e *homeEnv) comes(uid int, text string, ago time.Duration) {
	e.box.Add(fritzboxtest.SMS{UID: uid, From: "+37060000001", Text: text, Date: e.box.Clock().Add(-ago).Format(time.RFC3339), Status: "received"})
}

func (e *homeEnv) poll(times int) {
	for range times {
		e.pollHome(e.t.Context(), e.boxes)
		_ = e.box.Wait(e.t.Context(), homeEvery)
	}
}

func (e *homeEnv) stored() []SmsMessage {
	e.t.Helper()
	o, err := e.Threads(e.t.Context(), Viewer{Owner: true}, "", "", 50)
	if err != nil || len(o.Items) > 1 {
		e.t.Fatal(o, err)
	}
	if len(o.Items) == 0 {
		return nil
	}
	d, err := e.Thread(e.t.Context(), Viewer{Owner: true}, o.Items[0].ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return d.Messages
}

func TestAnOldListIsNoNewsAndNothingComesTwice(t *testing.T) {
	e := home(t)
	e.comes(1, "from last week", 8*24*time.Hour)
	e.comes(2, "from an hour ago", time.Hour)
	e.box.Add(fritzboxtest.SMS{UID: 3, From: "+37060000001", Text: "from who knows when", Date: "1970-01-01T01:00:00+01:00", Status: "received"})
	_ = e.box.Wait(t.Context(), time.Second)
	e.comes(4, "Your code is 739204", 0)
	e.poll(3)
	if len(e.told) != 1 || !strings.Contains(e.told[0], "739204") || len(e.stored()) != 3 || e.Unread(t.Context()) != 1 {
		t.Fatal(e.told, len(e.stored()), e.Unread(t.Context()))
	}
	e.Service, e.boxes = e.again(), map[string]*homeSeen{}
	e.poll(2)
	_ = e.box.Wait(t.Context(), 5*24*time.Hour)
	e.poll(1)
	e.comes(5, "after the restart", 0)
	e.comes(6, "three days on its way", 72*time.Hour)
	e.poll(2)
	if len(e.told) != 3 || len(e.stored()) != 5 {
		t.Fatal(e.told, len(e.stored()))
	}
}

func TestADayOfPollingIsOneSignIn(t *testing.T) {
	e := home(t)
	e.poll(100)
	if n := e.box.SignIns(); n != 1 {
		t.Fatal(n)
	}
	e.box.Expire()
	e.poll(10)
	if n := e.box.SignIns(); n != 2 {
		t.Fatal(n)
	}
}

func TestABoxThatFailsIsAskedLessOften(t *testing.T) {
	e := home(t)
	e.poll(1)
	e.box.Set(func(f *fritzboxtest.Faults) { f.Garbage = true })
	before := e.boxes["ta_box"]
	e.poll(24)
	if a, err := e.Account(t.Context(), "ta_box"); err != nil || a.Error != errProvider {
		t.Fatal(a, err)
	}
	if before.pause != homeSlow {
		t.Fatal(before.pause)
	}
	e.comes(1, "while it was broken", 0)
	e.box.Set(func(f *fritzboxtest.Faults) { f.Garbage = false })
	e.poll(13)
	if a, err := e.Account(t.Context(), "ta_box"); err != nil || a.Error != "" || len(e.told) != 1 {
		t.Fatal(a, err, e.told)
	}
}

func TestADeletedMessageStaysDeleted(t *testing.T) {
	e := home(t)
	_ = e.box.Wait(t.Context(), time.Second)
	e.comes(1, "gone", 0)
	e.poll(1)
	l, err := e.Threads(t.Context(), Viewer{Owner: true}, "", "", 5)
	if err != nil || len(l.Items) != 1 {
		t.Fatal(l, err)
	}
	if err := e.DeleteThread(t.Context(), l.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	e.boxes = map[string]*homeSeen{}
	for range 35 {
		_ = e.box.Wait(t.Context(), 24*time.Hour)
		e.poll(1)
		e.sweepSpend(t.Context())
	}
	if len(e.stored()) != 0 {
		t.Fatal("it is back")
	}
}

func TestALongTextSaysWhatBecameOfItsParts(t *testing.T) {
	e := home(t)
	r, err := e.Send(t.Context(), Viewer{Owner: true}, SmsSendInput{Line: e.line, To: "+37060000001", Text: strings.Repeat("word ", 30)})
	if err != nil || len(r.Thread.Messages) != 1 || strings.Join(r.Thread.Messages[0].Parts, " ") != "sent sent sent" {
		t.Fatalf("%+v %v", r.Thread, err)
	}
	if _, err := e.Send(t.Context(), Viewer{Owner: true}, SmsSendInput{Line: e.line, To: "+37060000001", Text: strings.Repeat("word ", 60)}); !errors.Is(err, ErrLong) || len(e.box.Sent()) != 3 {
		t.Fatal(err, len(e.box.Sent()))
	}
	l, err := e.q.TelLineGet(t.Context(), e.line)
	if err != nil {
		t.Fatal(err)
	}
	if n := e.message(t.Context(), l, "+37060000001", strings.Repeat("word ", 30)).Count; n != 3 {
		t.Fatal(n)
	}
	o, err := e.spendTotals(t.Context())
	if err != nil || len(o.money) != 0 {
		t.Fatal(o, err)
	}
}
