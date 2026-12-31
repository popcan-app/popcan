package calls

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

const boxNumber = "+37060000000"

// onBox makes a line of a box whose telephone is the SIP account that comes out.
func onBox(t *testing.T, st *store.Store, svc *Service, in SipTrunkInput) (SipTrunk, string) {
	t.Helper()
	ctx, q := t.Context(), st.Q
	if err := errors.Join(
		q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: "ta_box", Provider: "fritzbox", Name: "Hall", HookID: "hook-box", CreatedAt: 1}),
		q.TelBoxInsert(ctx, db.TelBoxInsertParams{AccountID: "ta_box", Address: in.Host, Certificate: "c", Numbers: "[]", CreatedAt: 1}),
		q.TelBoxPhoneInsert(ctx, db.TelBoxPhoneInsertParams{AccountID: "ta_box", Number: boxNumber, Username: in.Username, CreatedAt: 1}),
		q.TelLineUpsert(ctx, db.TelLineUpsertParams{ID: "tl_box", AccountID: "ta_box", Number: boxNumber, Label: "Hall", Accent: "ok", Caps: `["voice"]`, CreatedAt: 1}),
	); err != nil {
		t.Fatal(err)
	}
	in.Name, in.Transport, in.Line = "Hall", "tcp", "tl_box"
	tr, err := svc.CreateTrunk(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	p := db.TelBoxPhoneReadyParams{AccountID: "ta_box", Number: boxNumber}
	p.TrunkID.String, p.TrunkID.Valid = tr.ID, true
	if _, err := q.TelBoxPhoneReady(ctx, p); err != nil {
		t.Fatal(err)
	}
	return tr, "tl_box"
}

func TestACodeIsDialledOnTheBoxAndLeavesNoTrace(t *testing.T) {
	t.Parallel()
	e := newE2E(t, false)
	tr, _ := onBox(t, e.st, e.svc, SipTrunkInput{Host: "127.0.0.1", Port: e.prov.TCPPort(), Username: siptest.User, Password: siptest.Password})
	eventuallyE2E(t, "the telephone to sign in", func() bool {
		s, err := e.svc.SipTrunk(t.Context(), tr.ID)
		return err == nil && s.State == string(voice.RegRegistered)
	})
	for _, answer := range []bool{false, true} {
		done := make(chan error, 1)
		go func() { done <- e.svc.DialCode(within(t), tr.ID, "*13822") }()
		in, err := e.prov.NextDial(within(t))
		if err != nil || in.To() != "*13822" || in.From() != siptest.User {
			t.Fatal(in, err)
		}
		var leg voicetest.Leg
		if answer {
			leg, err = in.Answer(within(t))
		} else {
			err = in.Reject(within(t), 403)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(answer, err)
		}
		if leg != nil {
			select {
			case <-leg.Done():
			case <-within(t).Done():
				t.Fatal("nobody hung up")
			}
		}
	}
	if l, err := e.st.Q.TelCallList(t.Context(), db.TelCallListParams{Waited: 1, Lim: 10}); err != nil || len(l) != 0 {
		t.Fatal(len(l), err)
	}
	for _, code := range []string{"112", "+37060000001", "*1", "*138221234", "*13822#", "#991*15901590*"} {
		if err := e.svc.DialCode(t.Context(), tr.ID, code); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", code, err)
		}
	}
	if _, err := e.st.Q.TelBoxSetAddress(t.Context(), db.TelBoxSetAddressParams{Address: "192.168.178.1", Certificate: "c", AccountID: "ta_box"}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DialCode(t.Context(), tr.ID, "*13822"); !errors.Is(err, ErrNoVoice) {
		t.Fatal("a code went to a server that is not the box", err)
	}
	if err := e.svc.DialCode(t.Context(), e.trunk.ID, "*13822"); !errors.Is(err, ErrNoVoice) {
		t.Fatal(err)
	}
}

func TestACodeThatNeverReachedTheBox(t *testing.T) {
	t.Parallel()
	e := setup(t)
	tr, _ := onBox(t, e.st, e.svc, SipTrunkInput{Host: "192.168.178.1", Username: "popcan-1", Password: "example-password"})
	for err, want := range map[error]error{voice.ErrUnreachable: ErrDial, voice.ErrTooMany: ErrDial, voice.ErrBusy: nil, voice.ErrDeclined: nil, voice.ErrNotFound: nil} {
		e.phone.mu.Lock()
		e.phone.onDial = func(context.Context, voice.DialRequest) (voice.Leg, error) { return nil, err }
		e.phone.mu.Unlock()
		if got := e.svc.DialCode(t.Context(), tr.ID, "*13822"); !errors.Is(got, want) {
			t.Errorf("%v: %v", err, got)
		}
	}
}

func TestNumbersOnTheLineOfABox(t *testing.T) {
	t.Parallel()
	for to, want := range map[string]string{"+37060000001": "0037060000001", "1500": "1500", "*21#": "*21#"} {
		if r := (boxLine{}).dial(voice.DialRequest{To: to, From: boxNumber}); r.To != want || r.From != "" {
			t.Errorf("%s is dialled as %+v", to, r)
		}
		if r := (boxLine{bare: true}).dial(voice.DialRequest{To: to}); r.To != strings.TrimPrefix(want, "00") {
			t.Errorf("%s is dialled over the SIM card as %+v", to, r)
		}
	}
	line := db.TelLine{Number: boxNumber}
	for from, want := range map[string]string{"060000001": "+37060000001", "0037060000001": "+37060000001", "+4930000000": "+4930000000", "37060000001": "+37060000001", "620": "620", "**620": "620"} {
		if got := peerOf(boxPeer(voice.Party{Number: from}, line), line.Number); got != want {
			t.Errorf("%s calls as %s, want %s", from, got, want)
		}
	}
	if got := peerOf(boxPeer(voice.Party{Number: "060000001", Anonymous: true}, line), line.Number); got != "" {
		t.Fatal(got)
	}
	if c := checkNumber("112", boxNumber); c.code != "emergency" || c.to != "" {
		t.Fatal(c)
	}
}

func TestACallerOfABoxIsKnownByTheWholeNumber(t *testing.T) {
	t.Parallel()
	e := setup(t)
	tr, _ := onBox(t, e.st, e.svc, SipTrunkInput{Host: "192.168.178.1", Username: "popcan-1", Password: "example-password"})
	o := newOffer(tr.ID, voice.Party{Number: "060000001"}, "")
	e.phone.in <- o
	select {
	case <-o.rang:
	case <-time.After(e2eWait):
		t.Fatal("no ring")
	}
	l, err := e.st.Q.TelCallList(t.Context(), db.TelCallListParams{Waited: 1, Lim: 10})
	if err != nil || len(l) != 1 || l[0].Peer != "+37060000001" {
		t.Fatal(l, err)
	}
	o.cancel()
}

func TestTheLineOfABoxKnowsHowItIsDialled(t *testing.T) {
	t.Parallel()
	e := newE2E(t, false)
	tr, _ := onBox(t, e.st, e.svc, SipTrunkInput{Host: "192.168.178.1", Username: "popcan-1", Password: "example-password"})
	for stored, want := range map[string]bool{`[]`: false, `[{"Raw":"` + boxNumber + `","Bare":true}]`: true, `[{"Raw":"+37060000009","Bare":true}]`: false} {
		if _, err := e.st.DB.ExecContext(t.Context(), `UPDATE tel_boxes SET numbers = ?`, stored); err != nil {
			t.Fatal(err)
		}
		if l := e.svc.atBox(t.Context(), tr.ID); l == nil || l.bare != want {
			t.Errorf("%s: %+v", stored, l)
		}
	}
	if l := e.svc.atBox(t.Context(), "another"); l != nil {
		t.Fatalf("%+v", l)
	}
}
