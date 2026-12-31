package setup

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox/fritzboxtest"
)

func TestTheUserOfAnotherPopcanIsNoAdministrator(t *testing.T) {
	e := open(t)
	other := fritzboxtest.Person{Name: fritzbox.UserName("another server"), Password: "other-password", Admin: 3, Phone: 3, Enabled: true}
	e.box.AddPerson(other)
	b := e.connect()
	if steps(b) != allDone || len(e.ours()) != 2 {
		t.Fatal(steps(b), len(e.ours()))
	}
	for _, p := range e.ours() {
		if p.Name == other.Name && p.Password != other.Password {
			t.Fatal("the other user was changed")
		}
	}
}

func TestTwoSetupsAtOnce(t *testing.T) {
	e := open(t)
	errs := make([]error, 4)
	var g sync.WaitGroup
	for i := range errs {
		g.Go(func() {
			_, errs[i] = e.s.Create(t.Context(), homebox.NumbersBoxInput{Address: fritzboxtest.Host, Password: fritzboxtest.Password})
		})
	}
	g.Wait()
	e.s.jobs.Wait()
	good := 0
	for _, err := range errs {
		if err == nil {
			good++
		} else if !errors.Is(err, homebox.ErrExists) {
			t.Fatal(err)
		}
	}
	boxes, _ := e.st.Q.TelBoxes(t.Context())
	if n := len(boxes); good != 1 || n != 1 || len(e.ours()) != 1 || e.box.Presses() != 1 {
		t.Fatal(good, n, len(e.ours()))
	}
}

func TestPopcanNeverLocksTheBox(t *testing.T) {
	e := open(t)
	e.press.Store(false)
	b := e.connect()
	for range 4 {
		b = e.renew(b.ID)
	}
	if b.Steps[1].Fault != "confirm-held" || e.box.Failed() != 2 || !e.box.Idle() {
		t.Fatal(steps(b), e.box.Failed())
	}
	if _, err := e.numbers.Disconnect(t.Context(), b.ID, false); err != nil {
		t.Fatal(err)
	}
	if b = e.connect(); b.Steps[1].Fault != "confirm-held" || e.box.Failed() != 2 {
		t.Fatal(steps(b), e.box.Failed())
	}
	e.silent(b)
}

func (e *env) sendsByCode(id string) {
	e.t.Helper()
	e.press.Store(false)
	e.sip.off.Store(true)
	_ = e.box.Wait(e.t.Context(), 2*time.Hour)
	if err := e.send(false); err != nil {
		e.t.Fatal("the codes do not confirm", err, e.get(id).Confirm)
	}
}

func TestAUserDeletedOnTheBoxGetsNewCodes(t *testing.T) {
	e := open(t)
	b := e.connect()
	e.box.RemovePerson(b.User)
	_ = e.box.Wait(t.Context(), time.Minute)
	b = e.renew(b.ID)
	if len(e.ours()) != 1 || !e.ours()[0].Ready {
		t.Fatal(steps(b), len(e.ours()))
	}
	e.sendsByCode(b.ID)
}

func TestDeadCodesAreMadeAnewAlsoLater(t *testing.T) {
	e := open(t)
	b := e.connect()
	_ = e.box.Wait(t.Context(), 2*time.Hour)
	c, err := e.s.find(t.Context(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.sec.Put(t.Context(), c.box.CodeSecret, codeSecret(c, "JBSWY3DPEHPK3PXP")); err != nil {
		t.Fatal(err)
	}
	e.press.Store(false)
	if err := e.send(false); err == nil {
		t.Fatal("a wrong code was taken")
	}
	_ = e.box.Wait(t.Context(), 2*time.Hour)
	e.press.Store(true)
	b = e.renew(b.ID)
	e.sendsByCode(b.ID)
}

func TestAStopWhileTheBoxMakesTheUserLosesNothing(t *testing.T) {
	e := open(t)
	e.box.Set(func(f *fritzboxtest.Faults) {
		f.Made = func() {
			e.s.mu.Lock()
			defer e.s.mu.Unlock()
			for _, st := range e.s.state {
				st.job.cancel()
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
	b := e.connect()
	if len(e.ours()) != 1 {
		t.Fatal(steps(b))
	}
	if _, err := e.numbers.Disconnect(t.Context(), b.ID, false); err != nil || len(e.ours()) != 0 && e.leftUser == "" {
		t.Fatal("a user stays and nobody hears of it", err)
	}
}

func TestAUserWhosePasswordWasNotKeptIsTold(t *testing.T) {
	e := open(t)
	e.press.Store(false)
	b := e.connect()
	e.box.AddPerson(fritzboxtest.Person{Name: b.User, Password: "nobody-knows", Admin: 3, Phone: 3, Enabled: true})
	if _, err := e.numbers.Disconnect(t.Context(), b.ID, false); err != nil || e.leftUser != b.User {
		t.Fatal(err, e.leftUser)
	}
}

func TestAUserThatIsGoneIsNotSaidToStay(t *testing.T) {
	e := open(t)
	b := e.connect()
	e.box.RemovePerson(b.User)
	if _, err := e.numbers.Disconnect(t.Context(), b.ID, false); err != nil || e.leftUser != "" || e.left != 1 {
		t.Fatal(err, e.leftUser, e.left)
	}
}

func TestACodeSecretTypedDuringTheSetup(t *testing.T) {
	e := open(t)
	e.hold = make(chan struct{})
	b, err := e.s.Create(t.Context(), homebox.NumbersBoxInput{Address: fritzboxtest.Host, Password: fritzboxtest.Password})
	if err != nil {
		t.Fatal(err)
	}
	for e.get(b.ID).Confirm.PressBy == 0 {
		time.Sleep(time.Millisecond)
	}
	if _, err := e.s.SetConfirm(t.Context(), b.ID, homebox.NumbersBoxConfirmInput{Way: "code", Secret: "JBSWY3DPEHPK3PXP"}); !errors.Is(err, homebox.ErrBusy) {
		t.Fatal(err)
	}
	close(e.hold)
	e.s.jobs.Wait()
	if b = e.get(b.ID); steps(b) != allDone {
		t.Fatal(steps(b))
	}
}
