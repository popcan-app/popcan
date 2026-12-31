package setup

import (
	"errors"
	"sync"
	"testing"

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
