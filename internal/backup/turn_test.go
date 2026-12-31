package backup

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestOneWaitsForShortWorkNobodyCanSee(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New(nil, nil, t.TempDir(), time.Now)
		if !s.shortTurn() || s.shortTurn() {
			t.Fatal("the turn is not taken once")
		}
		got := make(chan error)
		ask := func() { err := s.turn(t.Context()); got <- err }
		go ask()
		synctest.Wait()
		s.end()
		if s.shortTurn() {
			t.Fatal("short work went before who waits")
		}
		if err := <-got; err != nil {
			t.Fatal(err)
		}
		if err := s.turn(t.Context()); !errors.Is(err, ErrBusy) {
			t.Fatal("work somebody asked for was waited for:", err)
		}
		s.end()

		if !s.shortTurn() {
			t.Fatal("nobody waits any more")
		}
		go ask()
		synctest.Wait()
		s.named()
		if err := <-got; !errors.Is(err, ErrBusy) {
			t.Fatal("the work has a name now:", err)
		}
		s.end()

		s.shortTurn()
		began := time.Now()
		go ask()
		if err := <-got; !errors.Is(err, ErrBusy) || time.Since(began) != shortWork {
			t.Fatal(err, time.Since(began))
		}
	})
}

func TestATurnThatIsKeptIsForItsKeeperAlone(t *testing.T) {
	s := New(nil, nil, t.TempDir(), time.Now)
	mine, leave := s.keepTurn(t.Context())
	other, no := s.keepTurn(t.Context())
	no()
	for range 2 {
		if err := s.turn(other); !errors.Is(err, ErrBusy) || s.shortTurn() {
			t.Fatal("other work got between:", err)
		}
		if err := s.turn(mine); err != nil {
			t.Fatal(err)
		}
		s.end()
	}
	leave()
	if err := s.turn(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, leave = s.keepTurn(t.Context()); s.shortTurn() {
		t.Fatal("the turn was taken from who has it")
	}
	leave()
	s.end()
	if !s.shortTurn() {
		t.Fatal("the turn is kept for nobody")
	}
}
