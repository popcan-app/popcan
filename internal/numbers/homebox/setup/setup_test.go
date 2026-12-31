package setup

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox/fritzboxtest"
	"github.com/popcan-app/popcan/internal/voice"
)

// line is the SIP side: an account is signed in while the box has its telephone with its password.
type line struct {
	box *fritzboxtest.Box
	mu  sync.Mutex
	cfg voice.Config
	off atomic.Bool
	// deaf is a box that takes no codes from this telephone.
	deaf atomic.Bool
}

func (l *line) Configure(_ context.Context, c voice.Config) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = c
	return c.Validate()
}

func (l *line) Registrations() []voice.Registration {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []voice.Registration
	for _, a := range l.cfg.Trunks {
		r := voice.Registration{Account: a.ID, State: voice.RegFailed, Error: voice.RegAuth}
		for _, p := range l.box.Phones() {
			if p.User == a.Username && p.Password == a.Password {
				r = voice.Registration{Account: a.ID, State: voice.RegRegistered}
			}
		}
		if l.off.Load() {
			r = voice.Registration{Account: a.ID, State: voice.RegFailed, Error: voice.RegConnect}
		}
		out = append(out, r)
	}
	return out
}

func (l *line) Dial(_ context.Context, r voice.DialRequest) (voice.Leg, error) {
	if !l.deaf.Load() {
		l.box.DialCode(r.To)
	}
	return nil, voice.ErrDeclined
}
func (l *line) Incoming() <-chan voice.Offer { return nil }
func (l *line) Close() error                 { return nil }

type settings struct{}

func (settings) Get(context.Context, string) string { return "" }

type env struct {
	t                  *testing.T
	box                *fritzboxtest.Box
	sip                *line
	st                 *store.Store
	sec                *memory.Store
	log                *bytes.Buffer
	s                  *Service
	numbers            *numbers.Service
	calls              *calls.Service
	stop               context.CancelFunc
	press              atomic.Bool
	hold               chan struct{}
	left               int
	leftUser, identity string
}

func open(t *testing.T) *env {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	b := fritzboxtest.New(t)
	e := &env{t: t, box: b, sip: &line{box: b}, st: st, sec: memory.New(), log: &bytes.Buffer{}}
	e.press.Store(true)
	e.start()
	return e
}

// start is a server that begins, with what the one before stored.
func (e *env) start() {
	ctx, cancel := context.WithCancel(context.WithoutCancel(e.t.Context()))
	log := slog.New(slog.NewTextHandler(e.log, nil))
	e.stop = cancel
	wait := func(ctx context.Context, d time.Duration) error {
		if e.hold != nil {
			select {
			case <-e.hold:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if e.press.Load() {
			e.box.Press()
		}
		return e.box.Wait(ctx, d)
	}
	e.s = New(ctx, Options{Store: e.st, Secrets: e.sec, Now: e.box.Clock, Wait: e.box.Wait, Log: log, Identity: func(context.Context) string { return e.identity }, Left: func(_ context.Context, _ string, n int, user string) { e.left, e.leftUser = n, user }})
	p := fritzbox.New(fritzbox.Options{Dial: e.box.Dial, Now: e.box.Clock, Wait: wait, Confirmer: e.s.Confirmer, Keeper: e.s})
	e.numbers = numbers.New(numbers.Options{Store: e.st, Secrets: e.sec, Settings: settings{}, Now: e.box.Clock, Log: log, Providers: []telephony.Provider{p}})
	e.calls = calls.New(calls.Options{Store: e.st, Secrets: e.sec, Phone: e.sip, Dir: e.t.TempDir(), Now: e.box.Clock, Log: log})
	e.s.Join(p, e.numbers, e.calls)
	e.numbers.OnDropSIP(e.calls.DeleteTrunk)
	e.numbers.OnDropBox(e.s.Drop)
	e.t.Cleanup(func() { cancel(); e.s.jobs.Wait() })
}

func (e *env) create() homebox.NumbersBox {
	e.t.Helper()
	b, err := e.s.Create(e.t.Context(), homebox.NumbersBoxInput{Keep: true, Address: "http://192.168.178.1/", User: fritzboxtest.User, Password: fritzboxtest.Password})
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

func (e *env) phone(id, number, full string) homebox.NumbersBox {
	e.t.Helper()
	if _, err := e.s.MakePhone(e.t.Context(), id, homebox.NumbersBoxPhoneInput{Number: number, Full: full}); err != nil {
		e.t.Fatal(err)
	}
	e.s.jobs.Wait()
	return e.get(id)
}

func (e *env) get(id string) homebox.NumbersBox {
	e.t.Helper()
	b, err := e.s.Get(e.t.Context(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

func steps(b homebox.NumbersBox) string {
	var out []string
	for _, s := range b.Steps {
		v := s.State
		if s.Fault != "" {
			v += ":" + s.Fault
		}
		out = append(out, v)
	}
	return strings.Join(out, " ")
}

func fault(t *testing.T, err error, want string) {
	t.Helper()
	if f, _ := fritzbox.FaultOf(err); err == nil || string(f) != want {
		t.Fatalf("%v, want %s", err, want)
	}
}

func (e *env) send(person bool) error {
	b, err := e.st.Q.TelLineList(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	ctx := e.t.Context()
	if person {
		ctx = telephony.WithPerson(ctx)
	}
	for _, l := range b {
		if l.Number == fritzboxtest.Number {
			_, err = e.numbers.Send(ctx, numbers.Viewer{Owner: true}, numbers.SmsSendInput{Line: l.ID, To: "+37060000001", Text: "hi"})
			return err
		}
	}
	return errors.New("no line")
}

func TestFromAPasswordToAnSMSWithoutAPress(t *testing.T) {
	e := open(t)
	b := e.create()
	if steps(b) != "done open done done open open" || len(b.Numbers) != 2 || b.Name != "FRITZ!Box" || b.Address != fritzboxtest.Host || !b.Confirm.On || b.Certificate != e.box.Certificate() {
		t.Fatalf("%s %+v", steps(b), b)
	}
	if e.box.Started() != 0 {
		t.Fatal("a confirmation was started")
	}
	if err := e.send(true); !errors.Is(err, numbers.ErrSend) || e.box.Started() != 0 {
		t.Fatal("without a telephone", err, e.box.Started())
	}
	b = e.phone(b.ID, fritzboxtest.Number, "")
	if steps(b) != "done open done done done done" || b.Numbers[0].Phone != "ready" || b.Numbers[0].Trunk == "" || b.Numbers[1].Phone != "none" || b.Confirm.HeldUntil != 0 {
		t.Fatalf("%s %+v", steps(b), b)
	}
	e.press.Store(false)
	for _, person := range []bool{true, false} {
		if err := e.send(person); err != nil {
			t.Fatal(person, err)
		}
	}
	b = e.phone(b.ID, fritzboxtest.Landline, "")
	if steps(b) != "done open done done done done" || b.Numbers[1].Phone != "ready" || len(e.box.Sent()) != 2 || e.box.Failed() != 0 {
		t.Fatalf("the second telephone is confirmed by the first: %s %d", steps(b), e.box.Failed())
	}
	if p := e.box.Phones(); p[0].Name == p[1].Name {
		t.Fatal(p[0].Name)
	}
	shown, _ := json.Marshal(b)
	for _, secret := range []string{fritzboxtest.Password, e.box.Phones()[0].Password, e.box.Phones()[1].Password} {
		if strings.Contains(e.log.String(), secret) || bytes.Contains(shown, []byte(secret)) {
			t.Fatal("a password is shown or logged")
		}
	}
	if _, err := e.s.Create(t.Context(), homebox.NumbersBoxInput{Keep: true, Address: "fritz.box", User: fritzboxtest.User, Password: fritzboxtest.Password}); !errors.Is(err, homebox.ErrExists) {
		t.Fatal("the same box under another name", err)
	}
	left, err := e.numbers.Disconnect(t.Context(), b.ID, false)
	if err != nil || left != 0 || len(e.box.Phones()) != 0 || e.box.Failed() != 0 || e.left != 0 {
		t.Fatal(left, err, e.box.Phones(), e.box.Failed())
	}
	if n, _ := e.st.Q.TelAccountCount(t.Context()); n != 0 || len(e.sip.Registrations()) != 0 {
		t.Fatal(n)
	}
}

func TestNothingIsStoredWhenTheBoxRefuses(t *testing.T) {
	e := open(t)
	in := homebox.NumbersBoxInput{Keep: true, Address: "192.168.178.1", User: fritzboxtest.User, Password: "wrong"}
	_, err := e.s.Create(t.Context(), in)
	fault(t, err, "auth")
	in.Address = "192.0.2.1"
	_, err = e.s.Create(t.Context(), in)
	fault(t, err, "address")
	if n, _ := e.st.Q.TelAccountCount(t.Context()); n != 0 {
		t.Fatal(n)
	}
}

func TestAJobWaitsWithoutItsPageAndCanBeStopped(t *testing.T) {
	e := open(t)
	b := e.create()
	e.press.Store(false)
	e.hold = make(chan struct{})
	page, closed := context.WithCancel(t.Context())
	if _, err := e.s.MakePhone(page, b.ID, homebox.NumbersBoxPhoneInput{Number: fritzboxtest.Number}); err != nil {
		t.Fatal(err)
	}
	closed()
	for e.get(b.ID).Confirm.PressBy == 0 {
		time.Sleep(time.Millisecond)
	}
	if b = e.get(b.ID); b.Steps[4].State != "waiting" || b.Steps[4].Until == 0 || b.Numbers[0].Phone != "making" {
		t.Fatalf("%+v", b)
	}
	if _, err := e.s.MakePhone(t.Context(), b.ID, homebox.NumbersBoxPhoneInput{Number: fritzboxtest.Number}); !errors.Is(err, homebox.ErrBusy) {
		t.Fatal(err)
	}
	b, err := e.s.StopPhone(t.Context(), b.ID)
	if err != nil || b.Steps[4].State != "failed" || b.Confirm.PressBy != 0 || e.box.Failed() != 1 || !e.box.Idle() {
		t.Fatal(steps(b), err, e.box.Failed())
	}
	e.hold = nil
	if b = e.phone(b.ID, fritzboxtest.Number, ""); b.Steps[4].Fault != "confirm-expired" || b.Confirm.HeldUntil == 0 || e.box.Failed() != 2 {
		t.Fatal(steps(b), b.Confirm, e.box.Failed())
	}
	e.stop()
	e.start()
	e.press.Store(true)
	if b = e.phone(b.ID, fritzboxtest.Number, ""); b.Steps[4].Fault != "confirm-held" || e.box.Started() != 2 {
		t.Fatal("after a restart", steps(b), e.box.Started())
	}
	_ = e.box.Wait(t.Context(), time.Hour)
	if b = e.phone(b.ID, fritzboxtest.Number, ""); steps(b) != "done open done done done done" || len(e.box.Phones()) != 1 {
		t.Fatal(steps(b))
	}
}

func TestTheNextServerTakesUpATelephone(t *testing.T) {
	e := open(t)
	b := e.create()
	c, err := e.s.find(t.Context(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	row, password, err := e.s.prepare(t.Context(), c, c.numbers()[0], b.Numbers[0].Line)
	if err != nil {
		t.Fatal(err)
	}
	e.box.AddPhone(fritzboxtest.Phone{Index: 0, User: row.Username, Password: password, Name: "Popcan"})
	e.stop()
	e.start()
	e.s.look(t.Context())
	if b = e.get(b.ID); steps(b) != "done open done done done done" || e.box.Started() != 0 {
		t.Fatal(steps(b), e.box.Started())
	}
	if _, err := e.sec.Value(t.Context(), row.SecretID, ""); err == nil {
		t.Fatal("the password is stored twice")
	}
}

func TestATelephoneOfBeforeGoesOverToUDP(t *testing.T) {
	e := open(t)
	b := e.create()
	b = e.phone(b.ID, b.Numbers[0].Number, "")
	if _, err := e.st.DB.ExecContext(t.Context(), `UPDATE call_trunks SET transport = 'tcp'`); err != nil {
		t.Fatal(err)
	}
	e.stop()
	e.start()
	e.s.followAll(t.Context())
	if tr, err := e.calls.SipTrunk(t.Context(), b.Numbers[0].Trunk); err != nil || tr.Transport != "udp" || tr.Username == "" || tr.State != "registered" {
		t.Fatal(tr, err)
	}
}

func TestATelephoneChangedByHandStaysSo(t *testing.T) {
	e := open(t)
	b := e.create()
	b = e.phone(b.ID, b.Numbers[0].Number, "")
	id := b.Numbers[0].Trunk
	for _, in := range []calls.SipTrunkInput{
		{Name: "Desk", Host: "192.0.2.9", Port: 5060, Transport: "tcp", Username: "desk"},
		{Name: "Desk", Host: b.Address, Port: 5070, Transport: "tcp", Username: "desk"},
		{Name: "Desk", Host: b.Address, Port: 5060, Transport: "tcp", Username: "desk", AuthUser: "other"},
	} {
		if _, err := e.calls.UpdateTrunk(t.Context(), id, in); err != nil {
			t.Fatal(err)
		}
		e.s.followAll(t.Context())
		if in.Host == b.Address && in.Port == 5060 {
			in.Transport = "udp"
		}
		tr, err := e.calls.SipTrunk(t.Context(), id)
		if err != nil || tr.Name != in.Name || tr.Host != in.Host || tr.Port != in.Port || tr.Transport != in.Transport || tr.Username != in.Username || tr.AuthUser != in.AuthUser {
			t.Fatal(tr, err)
		}
	}
}

func TestATelephoneRemovedOnTheBoxIsMadeAgain(t *testing.T) {
	e := open(t)
	b := e.phone(e.create().ID, fritzboxtest.Number, "")
	was := b.Numbers[0]
	c, _ := e.s.find(t.Context(), b.ID)
	cred, _ := e.s.cred(t.Context(), c)
	if err := e.s.box.Box(cred).DropPhone(making(t.Context(), b.ID, byAny), e.box.Phones()[0].User); err != nil {
		t.Fatal(err)
	}
	e.s.look(t.Context())
	if b = e.get(b.ID); steps(b) != "done open done done failed:phone-gone failed:sip" || b.Numbers[0].Phone != "none" {
		t.Fatal(steps(b))
	}
	started := e.box.Started()
	if err := e.send(true); !errors.Is(err, numbers.ErrSend) || e.box.Started() != started {
		t.Fatal(err)
	}
	if b = e.phone(b.ID, fritzboxtest.Number, ""); steps(b) != "done open done done done done" || b.Numbers[0] != was {
		t.Fatal(steps(b), b.Numbers[0])
	}
}

func TestAnotherPasswordAndAnotherCertificate(t *testing.T) {
	e := open(t)
	b := e.phone(e.create().ID, fritzboxtest.Number, "")
	_, err := e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Keep: true, Password: "wrong"})
	fault(t, err, "auth")
	_ = e.box.Wait(t.Context(), time.Minute)
	if b, err = e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Keep: true, Name: "Hall", Password: fritzboxtest.Password}); err != nil || b.Name != "Hall" || steps(b) != "done open done done done done" {
		t.Fatal(steps(b), err)
	}
	if _, err := e.st.DB.ExecContext(t.Context(), `UPDATE tel_boxes SET certificate = ?`, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if b, err = e.s.Refresh(t.Context(), b.ID); err != nil || b.Steps[0].Fault != "certificate" || b.Offered != e.box.Certificate() {
		t.Fatal(steps(b), b.Offered, err)
	}
	if _, err := e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Certificate: strings.Repeat("b", 64)}); !errors.Is(err, homebox.ErrInvalid) {
		t.Fatal(err)
	}
	if b, err = e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Certificate: b.Offered}); err != nil || b.Offered != "" || steps(b) != "done open done done done done" {
		t.Fatal(steps(b), err)
	}
	if b, err = e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Address: "fritz.box"}); err != nil || b.Address != "fritz.box" {
		t.Fatal(b.Address, err)
	}
	if tr, err := e.calls.SipTrunk(t.Context(), b.Numbers[0].Trunk); err != nil || tr.Host != "fritz.box" || tr.State != "registered" {
		t.Fatal(tr, err)
	}
}

func TestTheWaysToConfirm(t *testing.T) {
	e := open(t)
	b := e.create()
	_, err := e.s.SetConfirm(t.Context(), b.ID, homebox.NumbersBoxConfirmInput{Way: "code"})
	fault(t, err, "secret")
	secret := base32.StdEncoding.EncodeToString(e.box.TOTP)
	if b, err = e.s.SetConfirm(t.Context(), b.ID, homebox.NumbersBoxConfirmInput{Way: "code", Secret: secret}); err != nil || !b.Confirm.HasCode || b.Confirm.Way != "code" {
		t.Fatal(b.Confirm, err)
	}
	before := e.box.Clock()
	for range 2 {
		if err := e.send(false); err != nil {
			t.Fatal(err)
		}
	}
	if e.box.Clock().Sub(before) < 25*time.Second {
		t.Fatal("the same code was used twice")
	}
	if b, err = e.s.SetConfirm(t.Context(), b.ID, homebox.NumbersBoxConfirmInput{Way: "press"}); err != nil || !b.Confirm.HasCode {
		t.Fatal(err)
	}
	started := e.box.Started()
	if err := e.send(false); !errors.Is(err, numbers.ErrSend) {
		t.Fatal(err)
	}
	if e.box.Started() != started {
		t.Fatal("a press nobody gives was asked for")
	}
	if err := e.send(true); err != nil || len(e.box.Sent()) != 3 {
		t.Fatal(err)
	}
	if b = e.get(b.ID); b.Confirm.PressBy != 0 {
		t.Fatal(b.Confirm)
	}
}

func TestATelephoneThatStaysIsTold(t *testing.T) {
	e := open(t)
	b := e.phone(e.create().ID, fritzboxtest.Number, "")
	e.phone(b.ID, fritzboxtest.Landline, "")
	e.sip.off.Store(true)
	started := e.box.Started()
	left, err := e.numbers.Disconnect(t.Context(), b.ID, true)
	if err != nil || left != 2 || e.left != 2 || e.box.Started() != started {
		t.Fatal(left, e.left, err)
	}
	if n, _ := e.st.Q.TelAccountCount(t.Context()); n != 0 {
		t.Fatal(n)
	}
}

func TestANumberWithoutItsCountry(t *testing.T) {
	e := open(t)
	e.box.Set(func(f *fritzboxtest.Faults) { f.NoCountry = true })
	b := e.create()
	_, err := e.s.MakePhone(t.Context(), b.ID, homebox.NumbersBoxPhoneInput{Number: fritzboxtest.Landline})
	fault(t, err, "number")
	b = e.phone(b.ID, fritzboxtest.Landline, "+370 37 000000")
	if b.Numbers[1].Full != "+37037000000" || b.Numbers[1].Phone != "ready" {
		t.Fatalf("%+v", b.Numbers)
	}
	if b, err = e.s.Refresh(t.Context(), b.ID); err != nil || b.Numbers[1].Full != "+37037000000" || b.Numbers[1].Line == "" {
		t.Fatalf("%+v %v", b.Numbers, err)
	}
}

func TestABoxThatIgnoresTheTelephoneIsConfirmedAnotherWay(t *testing.T) {
	e := open(t)
	b := e.phone(e.create().ID, fritzboxtest.Number, "")
	if _, err := e.s.SetConfirm(t.Context(), b.ID, homebox.NumbersBoxConfirmInput{Way: "phone", Secret: base32.StdEncoding.EncodeToString(e.box.TOTP)}); err != nil {
		t.Fatal(err)
	}
	e.sip.deaf.Store(true)
	e.press.Store(false)
	if err := e.send(false); !errors.Is(err, numbers.ErrSend) {
		t.Fatal(err)
	}
	if err := e.send(false); err != nil || e.box.Failed() != 0 {
		t.Fatal("the code was not used", err)
	}
	e.press.Store(true)
	if b = e.phone(b.ID, fritzboxtest.Landline, ""); steps(b) != "done open done done done done" {
		t.Fatal("the press was not used", steps(b))
	}
}

func TestTLSIsDecidedOnceAndNeverGivenUp(t *testing.T) {
	e := open(t)
	b := e.create()
	if b.Plain || e.box.Plain() != 0 {
		t.Fatal("read without TLS")
	}
	e.box.Set(func(f *fritzboxtest.Faults) { f.NoTLS = true })
	e.stop()
	e.start()
	got, err := e.s.Refresh(t.Context(), b.ID)
	if err != nil || got.Plain || got.Steps[0].Fault != "away" {
		t.Fatal(steps(got), err)
	}
	_, err = e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Keep: true, Address: "fritz.box", Password: fritzboxtest.Password})
	fault(t, err, "away")
	e.numbers.PollAll(t.Context())
	if e.box.Plain() != 0 {
		t.Fatal("a closed port led to a connection without TLS")
	}
}

func TestABoxWithoutTLSMayGetIt(t *testing.T) {
	e := open(t)
	e.box.Set(func(f *fritzboxtest.Faults) { f.NoTLS = true })
	b := e.create()
	if !b.Plain || e.box.Plain() == 0 {
		t.Fatal(b.Plain)
	}
	e.box.Set(func(f *fritzboxtest.Faults) { f.NoTLS = false })
	b, err := e.s.Refresh(t.Context(), b.ID)
	if err != nil || !b.Plain {
		t.Fatal(b.Plain, err)
	}
	b, err = e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Keep: true, Password: fritzboxtest.Password})
	if err != nil || b.Plain || b.Steps[0].State != "done" {
		t.Fatal(b.Plain, steps(b), err)
	}
	before := e.box.Plain()
	e.numbers.PollAll(t.Context())
	if e.box.Plain() != before {
		t.Fatal("still read without TLS")
	}
}

// TestABoxThatIsSlowToKnowItsNewTelephone: a real one took twelve seconds.
func TestABoxThatIsSlowToKnowItsNewTelephone(t *testing.T) {
	e := open(t)
	id := e.create().ID
	e.sip.off.Store(true)
	if b := e.phone(id, fritzboxtest.Number, ""); steps(b) != "done open done done done running" {
		t.Fatal(steps(b))
	}
	e.sip.off.Store(false)
	if b := e.get(id); steps(b) != "done open done done done done" {
		t.Fatal(steps(b))
	}
	e.sip.off.Store(true)
	if err := e.box.Wait(t.Context(), firstSigns); err != nil {
		t.Fatal(err)
	}
	if b := e.get(id); steps(b) != "done open done done done failed:sip" {
		t.Fatal(steps(b))
	}
}
