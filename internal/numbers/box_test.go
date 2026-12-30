package numbers

import (
	"context"
	"errors"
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

type dialler struct{ box *fritzboxtest.Box }

func (dialler) Ready(context.Context) (fritzbox.Way, error) { return fritzbox.WayPhone, nil }
func (d dialler) Dial(_ context.Context, code string) error { d.box.DialCode(code); return nil }
func (dialler) Code(context.Context) (string, error)        { return "", errors.New("no") }
func (dialler) Waiting(context.Context, time.Time)          {}

func TestABoxInTheHomeNetworkIsAProvider(t *testing.T) {
	a, box, sec, ctx := apitest.New(t), fritzboxtest.New(t), memory.New(), t.Context()
	svc := New(Options{
		Store: a.Store, Secrets: sec, Settings: &settingsFake{m: map[string]string{}}, Now: box.Clock,
		Providers: []telephony.Provider{fritzbox.New(fritzbox.Options{Dial: box.Dial, Now: box.Clock, Wait: box.Wait, Confirmer: func(telephony.Credentials) fritzbox.Confirmer { return dialler{box} }})},
	})
	if _, err := svc.Connect(ctx, NumbersAccountInput{Provider: fritzbox.Kind, Name: "Hall", Account: fritzboxtest.User, Secret: fritzboxtest.Password}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	id, err := sec.Put(ctx, "", secrets.Secret{Kind: secrets.KindPassword, Name: "Box", Value: fritzboxtest.Password})
	if err != nil {
		t.Fatal(err)
	}
	q, now := a.Store.Q, box.Clock().Unix()
	if err := errors.Join(
		q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: "ta_box", Provider: fritzbox.Kind, Name: "Hall", Account: fritzboxtest.User, SecretID: id, HookID: "hook", CreatedAt: now}),
		q.TelBoxInsert(ctx, db.TelBoxInsertParams{AccountID: "ta_box", Address: fritzboxtest.Host, Certificate: box.Certificate(), Numbers: "[]", CreatedAt: now}),
		q.TelBoxPhoneInsert(ctx, db.TelBoxPhoneInsertParams{AccountID: "ta_box", Number: fritzboxtest.Number, Username: "popcan-1", CreatedAt: now}),
	); err != nil {
		t.Fatal(err)
	}
	if acc, err := svc.Refresh(ctx, "ta_box"); err != nil || acc.Error != "" || !acc.Polls {
		t.Fatalf("%+v %v", acc, err)
	}
	box.Add(fritzboxtest.SMS{UID: 1, From: "+37060000001", Text: "Your code is 739204", Date: box.Clock().Format(time.RFC3339), Status: "received"})
	for range 2 {
		svc.PollAll(ctx)
	}
	o, err := svc.Overview(ctx)
	if err != nil || len(o.Lines) != 2 || o.Threads != 1 || o.Unread != 1 || o.HomeBoxes {
		t.Fatalf("%+v %v", o, err)
	}
	line := ""
	for _, l := range o.Lines {
		if l.Number == fritzboxtest.Number {
			line = l.ID
		}
	}
	r, err := svc.Send(ctx, Viewer{Owner: true}, SmsSendInput{Line: line, To: "+37060000001", Text: "Thank you"})
	if err != nil || r.Status != StatusSent || len(r.Thread.Messages) != 2 || len(box.Sent()) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := svc.UpdateAccount(ctx, "ta_box", NumbersAccountInput{Name: "Hall", Account: "other"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	told := ""
	svc.OnDropBox(func(_ context.Context, account string) int { told = account; return 2 })
	if left, err := svc.Disconnect(ctx, "ta_box", false); err != nil || told != "ta_box" || left != 2 {
		t.Fatal(err, told, left)
	}
	if l, err := q.TelBoxPhones(ctx, "ta_box"); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	if _, err := q.TelBoxGet(ctx, "ta_box"); err == nil {
		t.Fatal("the box is still there")
	}
}
