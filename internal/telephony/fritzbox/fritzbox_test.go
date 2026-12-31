package fritzbox_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox/fritzboxtest"
	"github.com/popcan-app/popcan/internal/telephony/telephonytest"
	"github.com/popcan-app/popcan/internal/totp"
)

type hand struct {
	box    *fritzboxtest.Box
	way    fritzbox.Way
	nobody bool
	lazy   bool
	dialed []string
	until  time.Time
	after  func()
}

func (h *hand) Ready(context.Context) (fritzbox.Way, error) {
	if h.nobody {
		return "", errors.New("nobody")
	}
	return h.way, nil
}

func (h *hand) Dial(_ context.Context, code string) error {
	h.dialed = append(h.dialed, code)
	if h.after != nil {
		h.after()
	}
	if !h.lazy {
		h.box.DialCode(code)
	}
	return nil
}

func (h *hand) Code(context.Context) (string, error) {
	if h.lazy {
		return "000000", nil
	}
	c, _ := totp.Code(h.box.TOTP, h.box.Clock())
	return c, nil
}

func (h *hand) Waiting(_ context.Context, until time.Time) {
	h.until = until
	if !h.lazy {
		h.box.Press()
	}
}

func start(t *testing.T) (*fritzboxtest.Box, *hand, *fritzbox.Provider) {
	b := fritzboxtest.New(t)
	h := &hand{box: b, way: fritzbox.WayPhone}
	return b, h, provider(b, h)
}

func provider(b *fritzboxtest.Box, h *hand) *fritzbox.Provider {
	return fritzbox.New(fritzbox.Options{Dial: b.Dial, Now: b.Clock, Wait: b.Wait, Confirmer: func(telephony.Credentials) fritzbox.Confirmer { return h }})
}

func want(t *testing.T, err error, f fritzbox.Fault, kind error) {
	t.Helper()
	if got, _ := fritzbox.FaultOf(err); err == nil || got != f || !errors.Is(err, kind) {
		t.Errorf("%v (%s), want %s of %v", err, got, f, kind)
	}
}

func TestConformance(t *testing.T) {
	telephonytest.Run(t, func(t *testing.T) telephonytest.Env {
		b, _, p := start(t)
		bad := b.Cred()
		bad.Secret = "other-password"
		return telephonytest.Env{
			Provider: p, Cred: b.Cred(), Bad: bad, Number: fritzboxtest.Number, Now: b.Clock(),
			Seed: func(m telephony.Message) {
				s := fritzboxtest.SMS{UID: 7, From: m.From, Text: m.Text, Date: m.At.Format(time.RFC3339), Status: "received"}
				if m.Direction == telephony.Out {
					s.UID, s.From, s.To, s.Status = 8, "", m.To, "sent"
				}
				b.Add(s)
			},
			RemoteID: func(m telephony.Message) string { return "7-" + strconv.FormatInt(m.At.Unix(), 10) },
			Sent: func() []telephonytest.Sent {
				var out []telephonytest.Sent
				for _, s := range b.Sent() {
					out = append(out, telephonytest.Sent{From: fritzboxtest.Number, To: s.To, Text: s.Text})
				}
				return out
			},
		}
	})
}

func TestWhatTheBoxHas(t *testing.T) {
	b, _, p := start(t)
	nums, err := p.Numbers(t.Context(), b.Cred())
	if err != nil || len(nums) != 2 || nums[0].Number != fritzboxtest.Number || len(nums[0].Caps) != 2 ||
		nums[1].Number != "+37037000000" || nums[1].RemoteID != fritzboxtest.Landline || len(nums[1].Caps) != 1 {
		t.Fatalf("%+v %v", nums, err)
	}
	r, err := p.Box(b.Cred()).Rights(t.Context())
	if err != nil || r["Phone"] != 2 {
		t.Fatal(r, err)
	}
	b.Set(func(f *fritzboxtest.Faults) { f.NoCountry, f.NoGSM = true, true })
	if nums, err = p.Numbers(t.Context(), b.Cred()); err != nil || len(nums) != 1 || len(nums[0].Caps) != 1 {
		t.Fatalf("without a country and SMS: %+v %v", nums, err)
	}
	all, err := p.Box(b.Cred()).Numbers(t.Context())
	if err != nil || len(all) != 2 || all[1].Full != "" || all[1].Raw != fritzboxtest.Landline || !all[0].Bare || all[1].Bare {
		t.Fatalf("%+v %v", all, err)
	}
	_, err = p.Poll(t.Context(), b.Cred(), fritzboxtest.Number, time.Time{})
	want(t, err, fritzbox.FaultNoSMS, telephony.ErrUnsupported)
}

func TestAWrongPasswordIsTriedOnce(t *testing.T) {
	b, _, p := start(t)
	bad := b.Cred()
	bad.Secret = "wrong"
	for range 3 {
		_, err := p.Poll(t.Context(), bad, fritzboxtest.Number, time.Time{})
		want(t, err, fritzbox.FaultAuth, telephony.ErrAuth)
	}
	if _, err := p.Box(bad).Numbers(t.Context()); !errors.Is(err, telephony.ErrAuth) || b.SignIns() != 1 {
		t.Fatal(b.SignIns(), err)
	}
	_, err := p.Poll(t.Context(), b.Cred(), fritzboxtest.Number, time.Time{})
	want(t, err, fritzbox.FaultSignInBlocked, telephony.ErrAuth)
	if _, until := fritzbox.FaultOf(err); !until.After(b.Clock()) || b.SignIns() != 1 {
		t.Fatal(until, b.SignIns())
	}
	_ = b.Wait(t.Context(), 5*time.Second)
	if _, err := p.Poll(t.Context(), b.Cred(), fritzboxtest.Number, time.Time{}); err != nil {
		t.Fatal(err)
	}
	p.Box(bad).Retry()
	_, err = p.Poll(t.Context(), bad, fritzboxtest.Number, time.Time{})
	if want(t, err, fritzbox.FaultAuth, telephony.ErrAuth); b.SignIns() != 3 {
		t.Fatal(b.SignIns())
	}
}

func TestASessionThatEndedIsMadeAnew(t *testing.T) {
	b, _, p := start(t)
	for range 3 {
		if _, err := p.Poll(t.Context(), b.Cred(), fritzboxtest.Number, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	if b.SignIns() != 1 {
		t.Fatal(b.SignIns())
	}
	b.Expire()
	if _, err := p.Poll(t.Context(), b.Cred(), fritzboxtest.Number, time.Time{}); err != nil || b.SignIns() != 2 {
		t.Fatal(err, b.SignIns())
	}
	b.Expire()
	if _, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi"); err != nil || len(b.Sent()) != 1 {
		t.Fatal(err, b.Sent())
	}
	p.Box(b.Cred()).SignOut(t.Context())
	if _, err := p.Poll(t.Context(), b.Cred(), fritzboxtest.Number, time.Time{}); err != nil || b.SignIns() != 4 {
		t.Fatal(err, b.SignIns())
	}
}

func TestBadAnswers(t *testing.T) {
	b, _, p := start(t)
	for name, c := range map[string]struct {
		set func(*fritzboxtest.Faults)
	}{
		"garbage":  {func(f *fritzboxtest.Faults) { f.Garbage = true }},
		"huge":     {func(f *fritzboxtest.Faults) { f.Huge = true }},
		"redirect": {func(f *fritzboxtest.Faults) { f.Redirect = true }},
	} {
		b.Set(func(f *fritzboxtest.Faults) { *f = fritzboxtest.Faults{}; c.set(f) })
		_, err := p.Poll(t.Context(), b.Cred(), fritzboxtest.Number, time.Time{})
		if want(t, err, fritzbox.FaultBox, telephony.ErrProvider); t.Failed() {
			t.Fatal(name)
		}
		if _, err = p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi"); !errors.Is(err, telephony.ErrRejected) || b.Started() != 0 {
			t.Fatal(name, err, b.Started())
		}
	}
}

func TestLongAndOddLists(t *testing.T) {
	b, _, p := start(t)
	base := b.Clock().Add(-time.Hour)
	for i := range 1500 {
		b.Add(fritzboxtest.SMS{UID: i, From: "+37060000001", Text: "n", Date: base.Add(time.Duration(i) * time.Second).Format(time.RFC3339), Status: "received"})
	}
	b.Add(fritzboxtest.SMS{UID: 9001, From: "Bank", Text: strings.Repeat("я", 3000) + "\u202e", Date: "2026-12-30T13:59:59+1", Status: "new"})
	b.Add(fritzboxtest.SMS{UID: 9002, From: "+37060000002", Text: "no date", Date: "yesterday", Status: "new"})
	b.Add(fritzboxtest.SMS{UID: 9003, From: "\u202e", Text: "nobody", Date: "yesterday", Status: "new"})
	b.Add(fritzboxtest.SMS{UID: 9004, From: "+37060000002", Text: "old", Date: "2020-01-01T00:00:00Z", Status: "new"})
	got, err := p.Poll(t.Context(), b.Cred(), fritzboxtest.Number, base)
	if err != nil || len(got) != 1000 {
		t.Fatal(len(got), err)
	}
	last := got[len(got)-1]
	if last.From != "Bank" || len([]rune(last.Text)) > telephony.MaxText || strings.Contains(last.Text, "\u202e") || !last.At.Equal(time.Date(2026, 12, 30, 12, 59, 59, 0, time.UTC)) {
		t.Fatal(last.From, last.At, len(last.Text))
	}
	if slices.ContainsFunc(got, func(m telephony.Message) bool { return m.Text == "old" || m.Text == "nobody" }) {
		t.Fatal("an old message or one of nobody came")
	}
}

func TestEveryWayToConfirm(t *testing.T) {
	for _, way := range []fritzbox.Way{fritzbox.WayPhone, fritzbox.WayCode, fritzbox.WayPress} {
		b, h, p := start(t)
		h.way = way
		m, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
		if err != nil || len(b.Sent()) != 1 || !strings.HasPrefix(m.RemoteID, "500-") || b.Failed() != 0 {
			t.Fatal(way, m, err)
		}
		if (way == fritzbox.WayPhone) != (len(h.dialed) == 1) || (way == fritzbox.WayPress) != !h.until.IsZero() {
			t.Fatal(way, h.dialed, h.until)
		}
	}
}

func TestLongTextsGoInParts(t *testing.T) {
	b, _, p := start(t)
	text := strings.TrimSpace(strings.Repeat("Meet me at the harbour. 🙂 ", 7))
	m, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", text)
	var got strings.Builder
	n := len(b.Sent())
	for i, s := range b.Sent() {
		part, ok := strings.CutPrefix(s.Text, strconv.Itoa(i+1)+"/"+strconv.Itoa(n)+" ")
		if !ok || len(utf16.Encode([]rune(s.Text))) > fritzbox.MaxPart {
			t.Errorf("part %d: %q", i, s.Text)
		}
		got.WriteString(part)
	}
	joined := got.String()
	if len(m.Parts) != n || slices.ContainsFunc(m.Parts, func(p telephony.PartState) bool { return p != telephony.PartSent }) {
		t.Error(m.Parts)
	}
	if err != nil || joined != text || m.Text != text || len(b.Sent()) != len(fritzbox.Parts(text)) || b.Started() != len(b.Sent()) {
		t.Fatal(err, joined)
	}
	_, err = p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", strings.Repeat("a", fritzbox.MaxPart*fritzbox.MaxParts+1))
	want(t, err, fritzbox.FaultInput, telephony.ErrInvalid)
}

func TestNothingIsStartedThatNobodyConfirms(t *testing.T) {
	b, h, p := start(t)
	send := func() error {
		_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
		return err
	}
	h.nobody = true
	want(t, send(), fritzbox.FaultConfirmNobody, telephony.ErrRejected)
	_, err := p.Box(b.Cred()).SetPhone(t.Context(), phone())
	want(t, err, fritzbox.FaultConfirmNobody, telephony.ErrRejected)
	h.nobody = false
	b.Set(func(f *fritzboxtest.Faults) { f.NoTFA = true })
	want(t, send(), fritzbox.FaultConfirmOff, telephony.ErrRejected)
	if b.Started() != 0 {
		t.Fatal(b.Started())
	}
	bare := fritzbox.New(fritzbox.Options{Dial: b.Dial, Now: b.Clock, Wait: b.Wait})
	_, err = bare.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	want(t, err, fritzbox.FaultConfirmNobody, telephony.ErrRejected)
}

func TestTheThirdFailureIsLeftToTheOwner(t *testing.T) {
	b, h, p := start(t)
	h.lazy = true
	for _, way := range []fritzbox.Way{fritzbox.WayPhone, fritzbox.WayCode} {
		h.way = way
		_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
		want(t, err, fritzbox.FaultConfirmExpired, telephony.ErrRejected)
	}
	h.lazy = false
	_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	want(t, err, fritzbox.FaultConfirmHeld, telephony.ErrRejected)
	if _, until := fritzbox.FaultOf(err); b.Started() != 2 || b.Failed() != 2 || !until.After(b.Clock()) {
		t.Fatal(b.Started(), b.Failed(), until)
	}
	if !b.Idle() {
		t.Fatal("a confirmation still runs")
	}
	_ = b.Wait(t.Context(), time.Hour)
	if _, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi"); err != nil || len(b.Sent()) != 1 {
		t.Fatal(err)
	}
}

func TestASuccessBetweenFailuresDoesNotHideThem(t *testing.T) {
	b, h, p := start(t)
	for _, lazy := range []bool{true, false, true, false} {
		h.lazy = lazy
		_, _ = p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	}
	if b.Started() != 3 || len(b.Sent()) != 1 {
		t.Fatal(b.Started(), len(b.Sent()))
	}
}

func TestOnlyACodeIsDialled(t *testing.T) {
	for s, dial := range map[string]string{
		"button,dtmf;*13822": "*13822", "dtmf;+37060000000": "", "dtmf;112": "", "dtmf;*13822#0900": "", "dtmf;*1123456789": "", "": "", strings.Repeat("a,", 200): "",
	} {
		if a := fritzbox.ParseAsk(s); a.Dial != dial {
			t.Errorf("%q: %+v", s, a)
		}
	}
	b, h, p := start(t)
	b.Set(func(f *fritzboxtest.Faults) { f.NoMethods = true })
	_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	if want(t, err, fritzbox.FaultConfirmNobody, telephony.ErrRejected); len(h.dialed) != 0 || b.Failed() != 1 {
		t.Fatal(h.dialed, b.Failed())
	}
}

func TestAConfirmationOfSomebodyElseIsLeftAlone(t *testing.T) {
	b, _, p := start(t)
	b.Begin()
	_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	want(t, err, fritzbox.FaultConfirmBusy, telephony.ErrRejected)
	_, err = p.Box(b.Cred()).SetPhone(t.Context(), phone())
	want(t, err, fritzbox.FaultConfirmBusy, telephony.ErrRejected)
	if b.Failed() != 0 || !b.Press() {
		t.Fatal("the other confirmation was ended")
	}
}

func TestTwoAtOnceGoOneAfterTheOther(t *testing.T) {
	b, _, p := start(t)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(b.Sent()) != 5 || b.Failed() != 0 || b.SignIns() != 1 {
		t.Fatal(len(b.Sent()), b.Failed(), b.SignIns())
	}
}

func TestWhatIsKnownOfAMessageThatDidNotWork(t *testing.T) {
	b, _, p := start(t)
	send := func(f func(*fritzboxtest.Faults)) error {
		b.Set(func(x *fritzboxtest.Faults) { *x = fritzboxtest.Faults{}; f(x) })
		_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
		return err
	}
	want(t, send(func(f *fritzboxtest.Faults) { f.SendState = "saveerror" }), fritzbox.FaultRefused, telephony.ErrRejected)
	want(t, send(func(f *fritzboxtest.Faults) { f.CutSend = true }), fritzbox.FaultAway, telephony.ErrUnsure)
	want(t, send(func(f *fritzboxtest.Faults) { f.SecondState = "saveerror" }), fritzbox.FaultRefused, telephony.ErrUnsure)
	want(t, send(func(f *fritzboxtest.Faults) { f.SendState = "queued" }), fritzbox.FaultBox, telephony.ErrUnsure)
	before := b.Started()
	want(t, send(func(f *fritzboxtest.Faults) { f.PageSend = true }), fritzbox.FaultBox, telephony.ErrUnsure)
	if b.Started() != before+1 {
		t.Error("a message the box may have sent was sent again")
	}
	err := send(func(f *fritzboxtest.Faults) { f.LockAfterSend = true })
	if want(t, err, fritzbox.FaultBox, telephony.ErrUnsure); errors.Is(err, telephony.ErrAuth) {
		t.Error("a message the box took counts as not sent")
	}
}

// TestTheListSaysWhatBecameOfAMessage when the box took it and did not answer.
func TestTheListSaysWhatBecameOfAMessage(t *testing.T) {
	b, _, p := start(t)
	send := func(state string) error {
		b.Set(func(x *fritzboxtest.Faults) { *x = fritzboxtest.Faults{CutSend: true, Lists: state} })
		_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
		return err
	}
	if err := send("sent"); err != nil {
		t.Fatal(err)
	}
	if err := send("pending"); err != nil || !slices.Equal(b.Handed(), []string{"501"}) {
		t.Fatal(b.Handed(), err)
	}
	want(t, send("error"), fritzbox.FaultRefused, telephony.ErrRejected)
	if len(b.Sent()) != 3 {
		t.Fatal("sent again", len(b.Sent()))
	}
}

func TestAMessageTheBoxOnlyKeepsIsNotSent(t *testing.T) {
	b, _, p := start(t)
	send := func(f fritzboxtest.Faults) error {
		b.Set(func(x *fritzboxtest.Faults) { *x = f })
		_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
		return err
	}
	for i, f := range []fritzboxtest.Faults{{Lists: "pending", Stuck: true}, {Lists: "pending", Stuck: true, CutSend: true}} {
		want(t, send(f), fritzbox.FaultBox, telephony.ErrUnsure)
		if n := len(b.Handed()); n != i+1 {
			t.Fatal("second step", n)
		}
	}
	want(t, send(fritzboxtest.Faults{Lists: "error"}), fritzbox.FaultRefused, telephony.ErrRejected)
	if err := send(fritzboxtest.Faults{Lists: "pending"}); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyItsOwnTelephoneMayCallAbroad(t *testing.T) {
	b, h, p := start(t)
	h.way = fritzbox.WayPress
	b.AddPhone(fritzboxtest.Phone{Index: 0, User: "kitchen", Name: "Kitchen", Domestic: true})
	b.AddPhone(fritzboxtest.Phone{Index: 2, User: "hall", Name: "Hall"})
	box := p.Box(b.Cred())
	if _, err := box.SetPhone(t.Context(), phone()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := box.AllowAbroad(t.Context(), "popcan-1"); err != nil {
			t.Fatal(err)
		}
		for _, q := range b.Phones() {
			if q.Domestic != (q.User == "kitchen") {
				t.Fatalf("%+v", b.Phones())
			}
		}
	}
	b.AddPhone(fritzboxtest.Phone{Index: 5, User: "other", Name: "Popcan", Domestic: true})
	want(t, box.AllowAbroad(t.Context(), "popcan-1"), fritzbox.FaultRefused, telephony.ErrRejected)
	want(t, box.AllowAbroad(t.Context(), "nobody"), fritzbox.FaultRefused, telephony.ErrRejected)
}

func phone() fritzbox.NewPhone {
	return fritzbox.NewPhone{User: "popcan-1", Password: "a-long.password_1", Name: "Popcan", Number: fritzbox.Number{Raw: fritzboxtest.Number, Type: "eGSM", Index: "0"}}
}

func TestATelephoneIsMadeOnceAndRemoved(t *testing.T) {
	b, h, p := start(t)
	h.way = fritzbox.WayPress
	b.AddPhone(fritzboxtest.Phone{Index: 0, User: "kitchen", Name: "Kitchen"})
	box := p.Box(b.Cred())
	for range 2 {
		got, err := box.SetPhone(t.Context(), phone())
		if err != nil || got.Index != 1 || got.User != "popcan-1" || got.Outgoing != fritzboxtest.Number || !slices.Equal(got.Incoming, []string{fritzboxtest.Number}) {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if l := b.Phones(); len(l) != 2 || l[0].User != "kitchen" || l[1].Password != "a-long.password_1" {
		t.Fatalf("%+v", l)
	}
	for range 2 {
		if err := box.DropPhone(t.Context(), "popcan-1"); err != nil || len(b.Phones()) != 1 {
			t.Fatal(err, b.Phones())
		}
	}
	for i := range fritzbox.MaxPhones - 1 {
		b.AddPhone(fritzboxtest.Phone{Index: i + 1, User: "more" + strconv.Itoa(i)})
	}
	started := b.Started()
	_, err := box.SetPhone(t.Context(), phone())
	want(t, err, fritzbox.FaultPhonesFull, telephony.ErrRejected)
	bad := phone()
	bad.Password = "short"
	_, err = box.SetPhone(t.Context(), bad)
	if want(t, err, fritzbox.FaultInput, telephony.ErrInvalid); b.Started() != started {
		t.Fatal("a confirmation began")
	}
}

func TestAStoppedPressEndsTheConfirmation(t *testing.T) {
	b, h, p := start(t)
	h.way, h.lazy = fritzbox.WayPress, true
	_, err := p.Box(b.Cred()).SetPhone(t.Context(), phone())
	if want(t, err, fritzbox.FaultConfirmExpired, telephony.ErrRejected); b.Failed() != 1 || len(b.Phones()) != 0 || !b.Idle() {
		t.Fatal(b.Failed(), b.Phones())
	}
}

func TestOnlyThePinnedCertificate(t *testing.T) {
	b, _, p := start(t)
	first := b.Cred()
	first.Key = ""
	_, err := p.Box(first).Numbers(t.Context())
	want(t, err, fritzbox.FaultCertificate, telephony.ErrConnect)
	fp, err := p.Box(first).Certificate(t.Context())
	if err != nil || fp != b.Certificate() {
		t.Fatal(fp, err)
	}
	other := b.Cred()
	other.Key = strings.Repeat("0", 64)
	_, err = p.Box(other).Numbers(t.Context())
	want(t, err, fritzbox.FaultCertificate, telephony.ErrConnect)
	if err != nil && strings.Contains(err.Error(), fritzboxtest.Host) {
		t.Fatal("the address is in the error")
	}
}

func TestOnlyTheHomeNetworkIsReached(t *testing.T) {
	for in, out := range map[string]string{
		"192.168.178.1": "192.168.178.1", " http://FRITZ.box/ ": "fritz.box", "https://192.168.178.1": "192.168.178.1", "fd00::1": "fd00::1", "[fd00::1]": "fd00::1",
		"192.0.2.1": "", "127.0.0.1": "", "::1": "", "169.254.169.254": "", "fe80::1%en0": "", "http://a:b@fritz.box": "", "http://fritz.box:8080": "", "": "", "a b": "", "192.168.178": "", "ftp://fritz.box": "",
	} {
		got, err := fritzbox.CleanAddress(in)
		if got != out || (err == nil) != (out != "") {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	p := fritzbox.New(fritzbox.Options{})
	for _, host := range []string{"127.0.0.1", "localhost", "192.0.2.1"} {
		_, err := p.Poll(t.Context(), telephony.Credentials{Host: host, Account: "a", Secret: "b"}, fritzboxtest.Number, time.Time{})
		want(t, err, fritzbox.FaultAddress, telephony.ErrConnect)
		_, err = p.Box(telephony.Credentials{Host: host}).Certificate(t.Context())
		want(t, err, fritzbox.FaultAddress, telephony.ErrConnect)
	}
}

func TestPartsKeepWhatIsDrawnAsOneTogether(t *testing.T) {
	family := "👨‍👩‍👧"
	for _, text := range []string{strings.Repeat(family, 20), strings.Repeat("e\u0301", 90), strings.Repeat("ž", 100)} {
		parts := fritzbox.Parts(text)
		if len(parts) < 2 || len(parts) > fritzbox.MaxParts {
			t.Fatal(len(parts))
		}
		for i, p := range parts {
			body := []rune(p)[4:]
			if len(utf16.Encode([]rune(p))) > fritzbox.MaxPart || body[0] == '\u200d' || body[0] == '\u0301' || body[len(body)-1] == '\u200d' {
				t.Errorf("part %d of %d is torn", i+1, len(parts))
			}
		}
	}
	if p := fritzbox.Parts(strings.Repeat("ž", 70)); len(p) != 1 {
		t.Fatal(len(p))
	}
}

func TestTheStateOfEachPart(t *testing.T) {
	b, h, p := start(t)
	text := strings.Repeat("word ", 35)
	n := 0
	h.after = func() {
		if n++; n == 2 {
			b.Set(func(f *fritzboxtest.Faults) { f.CutSend = true })
		}
	}
	m, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", text)
	if !errors.Is(err, telephony.ErrPartial) || !slices.Equal(m.Parts, []telephony.PartState{telephony.PartSent, telephony.PartUnsure, telephony.PartStayed}) {
		t.Fatal(m.Parts, err)
	}
}

type keeper struct {
	mu    sync.Mutex
	tries fritzbox.Tries
}

func (k *keeper) Tries(context.Context, string) fritzbox.Tries {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.tries
}

func (k *keeper) SetTries(_ context.Context, _ string, t fritzbox.Tries) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.tries = t
}

func TestAConfirmationCountsWhileItRuns(t *testing.T) {
	b := fritzboxtest.New(t)
	k, during := &keeper{}, 0
	h := &hand{box: b, way: fritzbox.WayPhone}
	h.after = func() { during = len(k.Tries(t.Context(), "")) }
	p := fritzbox.New(fritzbox.Options{Dial: b.Dial, Now: b.Clock, Wait: b.Wait, Keeper: k, Confirmer: func(telephony.Credentials) fritzbox.Confirmer { return h }})
	if _, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi"); err != nil || during != 1 || len(k.tries) != 0 {
		t.Fatal(err, during, k.tries)
	}
	if _, err := p.Box(b.Cred()).SetPhone(t.Context(), phone()); err != nil || during != 1 || len(k.tries) != 0 {
		t.Fatal(err, during, k.tries)
	}
}

func TestAPasswordThatStaysWrongIsTriedLessAndLess(t *testing.T) {
	b, _, p := start(t)
	bad := b.Cred()
	bad.Secret = "wrong"
	for range 24 * 60 {
		_, _ = p.Poll(t.Context(), bad, fritzboxtest.Number, time.Time{})
		_ = b.Wait(t.Context(), time.Minute)
	}
	if n := b.SignIns(); n < 2 || n > 8 {
		t.Fatal(n)
	}
}

type person struct{ *hand }

func (p person) Ready(ctx context.Context) (fritzbox.Way, error) {
	if !telephony.PersonWaits(ctx) {
		return "", errors.New("nobody")
	}
	return p.hand.Ready(ctx)
}

func (p person) Waiting(ctx context.Context, until time.Time) {
	p.hand.Waiting(ctx, until)
	p.after()
}

func TestNoPressIsAskedForOnceTheOwnerLeft(t *testing.T) {
	b := fritzboxtest.New(t)
	ctx, leave := context.WithCancel(telephony.WithPerson(t.Context()))
	h := person{&hand{box: b, way: fritzbox.WayPress, after: leave}}
	p := fritzbox.New(fritzbox.Options{Dial: b.Dial, Now: b.Clock, Wait: b.Wait, Confirmer: func(telephony.Credentials) fritzbox.Confirmer { return h }})
	m, err := p.Send(ctx, b.Cred(), fritzboxtest.Number, "+37060000001", strings.Repeat("word ", 20))
	if !errors.Is(err, telephony.ErrPartial) || b.Started() != 1 || len(b.Sent()) != 1 || !slices.Equal(m.Parts, []telephony.PartState{telephony.PartSent, telephony.PartStayed}) {
		t.Fatal(err, b.Started(), m.Parts)
	}
	if _, err := p.Send(ctx, b.Cred(), fritzboxtest.Number, "+37060000001", "hi"); err == nil || b.Started() != 1 {
		t.Fatal(err, b.Started())
	}
}

func use(t *testing.T, b *fritzboxtest.Box, h *hand, cred telephony.Credentials) error {
	t.Helper()
	p := provider(b, h)
	_, err := p.Poll(t.Context(), cred, fritzboxtest.Number, time.Time{})
	if _, sent := p.Send(t.Context(), cred, fritzboxtest.Number, "+37060000001", "hi"); (sent == nil) != (err == nil) || errors.Is(sent, telephony.ErrUnsure) {
		t.Errorf("read %v, sent %v", err, sent)
	}
	p.Box(cred).SignOut(t.Context())
	return err
}

func TestThePagesComeOverTLS(t *testing.T) {
	b, h, p := start(t)
	if plain, err := p.Box(b.Cred()).Plain(t.Context()); plain || err != nil || b.SignIns() != 0 {
		t.Fatal(plain, err)
	}
	if err := use(t, b, h, b.Cred()); err != nil || len(b.Sent()) != 1 {
		t.Fatal(err)
	}
	if b.Plain() != 0 {
		t.Fatal("something went without TLS")
	}
}

func TestOnlyTheFirstContactFindsABoxWithoutTLS(t *testing.T) {
	for name, set := range map[string]func(*fritzboxtest.Faults){
		"closed": func(f *fritzboxtest.Faults) { f.NoTLS = true },
		"other":  func(f *fritzboxtest.Faults) { f.OtherTLS = true },
	} {
		b, h, p := start(t)
		b.Set(set)
		cred := b.Cred()
		plain, err := p.Box(cred).Plain(t.Context())
		if !plain || err != nil || b.Plain() != 0 {
			t.Fatal(name, plain, err)
		}
		cred.Plain = plain
		if err := use(t, b, h, cred); err != nil || b.Plain() == 0 || len(b.Sent()) != 1 {
			t.Fatal(name, err)
		}
	}
	b, _, p := start(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if plain, err := p.Box(b.Cred()).Plain(ctx); plain || err == nil {
		t.Fatal("a look that was broken off decided")
	}
	cred := b.Cred()
	cred.Key = ""
	_, err := p.Box(cred).Plain(t.Context())
	want(t, err, fritzbox.FaultCertificate, telephony.ErrConnect)
}

func TestNothingLeadsBackFromTLS(t *testing.T) {
	b, h, _ := start(t)
	if err := use(t, b, h, b.Cred()); err != nil {
		t.Fatal(err)
	}
	signIns := b.SignIns()
	b.Set(func(f *fritzboxtest.Faults) { f.NoTLS = true })
	want(t, use(t, b, h, b.Cred()), fritzbox.FaultAway, telephony.ErrConnect)
	b.Set(func(f *fritzboxtest.Faults) { f.NoTLS, f.OtherTLS = false, true })
	want(t, use(t, b, h, b.Cred()), fritzbox.FaultCertificate, telephony.ErrConnect)
	if b.Plain() != 0 || b.SignIns() != signIns {
		t.Fatal(b.Plain(), b.SignIns())
	}
}

func TestARuleSetDuringTheConfirmationStays(t *testing.T) {
	b, h, p := start(t)
	box := p.Box(b.Cred())
	if _, err := box.SetPhone(t.Context(), phone()); err != nil {
		t.Fatal(err)
	}
	h.after = func() { b.AddPhone(fritzboxtest.Phone{Index: 7, User: "kitchen", Name: "Kitchen", Domestic: true}) }
	h.dialed = nil
	if err := box.AllowAbroad(t.Context(), "popcan-1"); err != nil {
		t.Fatal(err)
	}
	if len(h.dialed) != 1 {
		t.Fatal("no confirmation", h.dialed)
	}
	for _, q := range b.Phones() {
		if q.Domestic != (q.User == "kitchen") {
			t.Fatalf("%+v", b.Phones())
		}
	}
}

func TestALostAnswerLeavesNoConfirmationOpen(t *testing.T) {
	b, _, p := start(t)
	box := p.Box(b.Cred())
	if _, err := box.SetPhone(t.Context(), phone()); err != nil {
		t.Fatal(err)
	}
	b.Set(func(f *fritzboxtest.Faults) { f.CutNational = true })
	want(t, box.AllowAbroad(t.Context(), "popcan-1"), fritzbox.FaultAway, telephony.ErrUnsure)
	if !b.Idle() || b.Failed() != 1 {
		t.Fatal("a confirmation is left open", b.Failed())
	}
}

func TestAStoppedSetupDoesNotWaitForAPress(t *testing.T) {
	b, h, p := start(t)
	box := p.Box(b.Cred())
	if _, err := box.SetPhone(t.Context(), phone()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	h.lazy, h.after = true, cancel
	from := b.Clock()
	if err := box.AllowAbroad(ctx, "popcan-1"); err == nil || !b.Idle() || b.Clock().Sub(from) > 5*time.Second {
		t.Fatal("it waits on", b.Clock().Sub(from))
	}
}

func TestTheListIsAskedAlsoWhenTheSecondStepHadNoAnswer(t *testing.T) {
	b, _, p := start(t)
	send := func(f fritzboxtest.Faults) error {
		b.Set(func(x *fritzboxtest.Faults) { *x = f })
		_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
		return err
	}
	if err := send(fritzboxtest.Faults{Lists: "pending", CutSecond: true}); err != nil {
		t.Fatal(err)
	}
	want(t, send(fritzboxtest.Faults{Lists: "pending", CutSecond: true, Stuck: true}), fritzbox.FaultBox, telephony.ErrUnsure)
	if n := len(b.Handed()); n != 2 {
		t.Fatal("second step", n)
	}
}

func TestAListThatCannotBeReadDoesNotSaySent(t *testing.T) {
	b, _, p := start(t)
	b.Set(func(f *fritzboxtest.Faults) { f.Lists, f.Stuck, f.CutList = "pending", true, true })
	_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	want(t, err, fritzbox.FaultBox, telephony.ErrUnsure)
}

func TestTheSecondStepAsksForTheConfirmation(t *testing.T) {
	b, h, p := start(t)
	send := func(f fritzboxtest.Faults) error {
		f.SecondAsks = true
		b.Set(func(x *fritzboxtest.Faults) { *x = f })
		_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
		return err
	}
	for i, f := range []fritzboxtest.Faults{{}, {CutSend: true}, {CutSend: true}, {CutSend: true}, {PageFirst: true}, {CutSecond: true}} {
		if err := send(f); err != nil || len(b.Sent()) != i+1 || b.Started() != i+1 || b.Failed() != 0 || !b.Idle() {
			t.Fatalf("%d: %v, sent %d, asked %d, failed %d", i, err, len(b.Sent()), b.Started(), b.Failed())
		}
	}
	kept := len(b.Listed())
	if kept != 6 {
		t.Fatal("copies are left in the box", b.Listed())
	}
	h.lazy = true
	want(t, send(fritzboxtest.Faults{}), fritzbox.FaultConfirmExpired, telephony.ErrRejected)
	if len(b.Listed()) != kept || b.Failed() != 1 {
		t.Fatal("what was not confirmed is left in the box", len(b.Listed()), b.Failed())
	}
}

func TestAnSMSThatStaysInTheBoxMayStillGoOut(t *testing.T) {
	b, h, p := start(t)
	h.lazy = true
	b.Set(func(f *fritzboxtest.Faults) { f.SecondAsks, f.KeepsAll = true, true })
	_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	want(t, err, fritzbox.FaultConfirmExpired, telephony.ErrUnsure)
	if len(b.Listed()) != 1 || len(b.Sent()) != 0 {
		t.Fatal(len(b.Listed()), len(b.Sent()))
	}
}

func TestABlockedConfirmationIsToldAsSuch(t *testing.T) {
	b, _, p := start(t)
	b.Set(func(f *fritzboxtest.Faults) { f.SecondAsks = true })
	for range 3 {
		b.Begin()
		_ = b.Wait(t.Context(), 10*time.Minute)
	}
	_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	want(t, err, fritzbox.FaultConfirmBlocked, telephony.ErrRejected)
	if _, until := fritzbox.FaultOf(err); !until.Equal(b.Clock().Add(fritzbox.LockedFor)) {
		t.Fatal(until)
	}
	_, err = p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	want(t, err, fritzbox.FaultConfirmHeld, telephony.ErrRejected)
	if len(b.Listed()) != 0 || len(b.Sent()) != 0 {
		t.Fatal("the SMS is left in the box")
	}
}

func TestAnSMSWhoseQuestionWasLostIsNotLeftInTheBox(t *testing.T) {
	b, _, p := start(t)
	b.Set(func(f *fritzboxtest.Faults) { f.SecondAsks, f.CutAsk = true, true })
	_, err := p.Send(t.Context(), b.Cred(), fritzboxtest.Number, "+37060000001", "hi")
	want(t, err, fritzbox.FaultBox, telephony.ErrUnsure)
	if len(b.Listed()) != 0 || len(b.Sent()) != 0 || !b.Idle() {
		t.Fatal(b.Listed(), len(b.Sent()))
	}
}
