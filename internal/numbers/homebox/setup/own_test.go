package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox/fritzboxtest"
)

const allDone = "done done done done done done"

var ownUser = regexp.MustCompile(`^popcan_[a-z2-7]{8}$`)

func (e *env) connect() homebox.NumbersBox {
	e.t.Helper()
	b, err := e.s.Create(e.t.Context(), homebox.NumbersBoxInput{Address: fritzboxtest.Host, Password: fritzboxtest.Password})
	if err != nil {
		e.t.Fatal(err)
	}
	if !b.Own {
		e.t.Fatalf("%+v", b)
	}
	e.s.jobs.Wait()
	return e.get(b.ID)
}

func (e *env) renew(id string) homebox.NumbersBox {
	e.t.Helper()
	if _, err := e.s.Update(e.t.Context(), id, homebox.NumbersBoxChange{Password: fritzboxtest.Password}); err != nil {
		e.t.Fatal(err)
	}
	e.s.jobs.Wait()
	return e.get(id)
}

func (e *env) ours() []fritzboxtest.Person {
	return slices.DeleteFunc(e.box.People(), func(p fritzboxtest.Person) bool { return !ownUser.MatchString(p.Name) })
}

// silent looks for the password of the administrator and those of Popcan where they must not be.
func (e *env) silent(b homebox.NumbersBox) {
	e.t.Helper()
	shown, _ := json.Marshal(b)
	file := filepath.Join(e.t.TempDir(), "copy.db")
	if _, err := e.st.DB.ExecContext(e.t.Context(), `VACUUM INTO ?`, file); err != nil {
		e.t.Fatal(err)
	}
	stored, err := os.ReadFile(file)
	if err != nil {
		e.t.Fatal(err)
	}
	words := []string{fritzboxtest.Password}
	for _, p := range e.ours() {
		words = append(words, p.Password, string(p.Secret))
	}
	for _, w := range words {
		if w != "" && (strings.Contains(e.log.String(), w) || bytes.Contains(shown, []byte(w)) || bytes.Contains(stored, []byte(w))) {
			e.t.Fatal("a secret is logged, answered or stored in the open")
		}
	}
	for i := range 40 {
		if v, err := e.sec.Value(e.t.Context(), fmt.Sprintf("sec%d", i), ""); err == nil && v == fritzboxtest.Password {
			e.t.Fatal("the password of the administrator is in Stash")
		}
	}
}

func TestOnePressAndNoneAfterwards(t *testing.T) {
	e := open(t)
	e.identity = "example-id"
	b := e.connect()
	mine := e.ours()
	if steps(b) != allDone || !b.Own || b.User != fritzbox.UserName("example-id") || b.Confirm.Way != "code" || !b.Confirm.HasCode || b.Numbers[0].Phone != "ready" {
		t.Fatalf("%s %+v", steps(b), b)
	}
	if e.box.Presses() != 1 || len(mine) != 1 || mine[0].Admin != 3 || !mine[0].Ready {
		t.Fatal(e.box.Presses(), len(mine))
	}
	if e.box.Phones()[0].Domestic {
		t.Fatal("the telephone may not call numbers with a country")
	}
	e.press.Store(false)
	for range 2 {
		if err := e.send(false); err != nil {
			t.Fatal(err)
		}
	}
	_ = e.box.Wait(t.Context(), 2*time.Hour)
	if err := e.send(false); err != nil {
		t.Fatal(err)
	}
	if b = e.phone(b.ID, fritzboxtest.Landline, ""); steps(b) != allDone || b.Numbers[1].Phone != "ready" || e.box.Failed() != 0 || e.box.Presses() != 1 {
		t.Fatal(steps(b), e.box.Failed(), e.box.Presses())
	}
	e.silent(b)
	left, err := e.numbers.Disconnect(t.Context(), b.ID, false)
	if err != nil || left != 0 || e.leftUser != "" || len(e.box.Phones()) != 0 || len(e.ours()) != 0 || len(e.box.People()) != 1 || e.sec.Len() != 0 {
		t.Fatal(left, err, e.leftUser, len(e.box.Phones()), len(e.ours()), e.sec.Len())
	}
}

func TestABoxThatBeginsTheConfirmationItself(t *testing.T) {
	e := open(t)
	e.box.Set(func(f *fritzboxtest.Faults) { f.Begins = true })
	b := e.connect()
	if steps(b) != allDone || e.box.Presses() != 1 || e.box.Failed() != 0 {
		t.Fatal(steps(b), e.box.Presses(), e.box.Failed())
	}
}

func TestATelephonyThatWantsItsOwnPress(t *testing.T) {
	e := open(t)
	e.box.Set(func(f *fritzboxtest.Faults) { f.Apart = true })
	b := e.connect()
	if steps(b) != allDone || e.box.Presses() != 2 || b.Confirm.Way != "code" {
		t.Fatal(steps(b), e.box.Presses())
	}
	e.press.Store(false)
	if b = e.phone(b.ID, fritzboxtest.Landline, ""); steps(b) != allDone || e.box.Presses() != 2 || e.box.Failed() != 0 {
		t.Fatal(steps(b), e.box.Presses(), e.box.Failed())
	}
	if left, err := e.numbers.Disconnect(t.Context(), b.ID, false); err != nil || left != 0 || len(e.ours()) != 0 || len(e.box.Phones()) != 0 {
		t.Fatal(left, err)
	}
}

func TestAUserThatIsThereIsUsedAgain(t *testing.T) {
	e := open(t)
	e.identity = "example-id"
	e.box.AddPerson(fritzboxtest.Person{Name: fritzbox.UserName("example-id"), Password: "old"})
	was := e.ours()[0]
	b := e.connect()
	now := e.ours()
	if steps(b) != allDone || len(now) != 1 || now[0].UID != was.UID || now[0].Password == "old" || !now[0].Enabled || now[0].Admin != 3 {
		t.Fatal(steps(b), len(now))
	}
	e.identity = "another"
	before := now[0].Password
	if b = e.renew(b.ID); steps(b) != allDone || len(e.ours()) != 1 || e.ours()[0].Password == before || b.User != was.Name {
		t.Fatal(steps(b), b.User)
	}
}

func TestARefusedAdministratorIsAskedOnce(t *testing.T) {
	e := open(t)
	for range 3 {
		_, err := e.s.Create(t.Context(), homebox.NumbersBoxInput{Address: fritzboxtest.Host, Password: "wrong"})
		fault(t, err, "auth")
	}
	if n, _ := e.st.Q.TelAccountCount(t.Context()); n != 0 || e.box.SignIns() != 1 || e.sec.Len() != 0 {
		t.Fatal(n, e.box.SignIns())
	}
}

func TestWhoTheAdministratorIs(t *testing.T) {
	e := open(t)
	e.box.AddPerson(fritzboxtest.Person{Name: "guest", Password: fritzboxtest.Password, Phone: 3, Enabled: true})
	in := homebox.NumbersBoxInput{Address: fritzboxtest.Host, Password: fritzboxtest.Password}
	_, err := e.s.Create(t.Context(), in)
	fault(t, err, "user-name")
	in.User = "guest"
	_, err = e.s.Create(t.Context(), in)
	fault(t, err, "rights")
	e.box.Set(func(f *fritzboxtest.Faults) { f.Hidden = true })
	in.User = ""
	_, err = e.s.Create(t.Context(), in)
	fault(t, err, "user-name")
	in.User = fritzboxtest.User
	b, err := e.s.Create(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	e.s.jobs.Wait()
	if b = e.get(b.ID); steps(b) != allDone {
		t.Fatal(steps(b))
	}
}

func TestNobodyPressed(t *testing.T) {
	e := open(t)
	e.press.Store(false)
	b := e.connect()
	if steps(b) != "done failed:confirm-expired done done open open" || e.box.Failed() != 1 || !e.box.Idle() || len(e.ours()) != 0 || e.sec.Len() != 0 {
		t.Fatal(steps(b), e.box.Failed(), e.sec.Len())
	}
	e.numbers.PollAll(t.Context())
	if err := e.send(true); !errors.Is(err, numbers.ErrSend) || e.box.Started() != 1 {
		t.Fatal(err)
	}
	e.stop()
	e.start()
	if b = e.get(b.ID); b.Steps[1].Fault != "owner" {
		t.Fatal(steps(b))
	}
	_, err := e.s.MakePhone(t.Context(), b.ID, homebox.NumbersBoxPhoneInput{Number: fritzboxtest.Number})
	fault(t, err, "owner")
	e.press.Store(true)
	if b = e.renew(b.ID); steps(b) != allDone || e.box.Presses() != 1 {
		t.Fatal(steps(b), e.box.Presses())
	}
}

func TestTheOwnerStopsTheSetup(t *testing.T) {
	e := open(t)
	e.press.Store(false)
	e.hold = make(chan struct{})
	b, err := e.s.Create(t.Context(), homebox.NumbersBoxInput{Address: fritzboxtest.Host, Password: fritzboxtest.Password})
	if err != nil {
		t.Fatal(err)
	}
	for e.get(b.ID).Confirm.PressBy == 0 {
		time.Sleep(time.Millisecond)
	}
	if b = e.get(b.ID); b.Steps[1].State != "waiting" || b.Steps[1].Until == 0 || b.Steps[4].State != "open" {
		t.Fatal(steps(b))
	}
	if _, err := e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Password: fritzboxtest.Password}); !errors.Is(err, homebox.ErrBusy) {
		t.Fatal(err)
	}
	if b, err = e.s.StopPhone(t.Context(), b.ID); err != nil || b.Steps[1].Fault != "confirm-expired" || !e.box.Idle() || e.box.Failed() != 1 {
		t.Fatal(steps(b), err)
	}
}

func TestAServerThatStopsInAnyStepGoesOn(t *testing.T) {
	for cut := range 4 {
		t.Run(strconv.Itoa(cut), func(t *testing.T) {
			e := open(t)
			e.box.Set(func(f *fritzboxtest.Faults) { f.Apart, f.CodesBySelf = true, true })
			e.hold = make(chan struct{})
			b, err := e.s.Create(t.Context(), homebox.NumbersBoxInput{Address: fritzboxtest.Host, Password: fritzboxtest.Password})
			if err != nil {
				t.Fatal(err)
			}
			for range cut {
				select {
				case e.hold <- struct{}{}:
				case <-time.After(5 * time.Second):
					t.Fatal("the setup does not wait")
				}
			}
			if cut < 3 {
				for e.box.Started() <= cut || e.get(b.ID).Confirm.PressBy == 0 {
					time.Sleep(time.Millisecond)
				}
				e.stop()
			}
			e.s.jobs.Wait()
			presses := e.box.Presses()
			if presses != cut {
				t.Fatal(presses)
			}
			e.stop()
			e.hold = nil
			e.start()
			if b = e.renew(b.ID); steps(b) != allDone || len(e.ours()) != 1 || len(e.box.Phones()) != 1 || b.Confirm.Way != "code" || e.box.Failed() > 1 {
				t.Fatal(steps(b), len(e.ours()), len(e.box.Phones()), b.Confirm, e.box.Failed())
			}
			e.press.Store(false)
			_ = e.box.Wait(t.Context(), time.Minute)
			if err := e.send(false); err != nil {
				t.Fatal(err)
			}
			e.silent(b)
		})
	}
}

func TestWhatABoxDoesNotAllow(t *testing.T) {
	for want, set := range map[string]func(*fritzboxtest.Faults){
		"refused":    func(f *fritzboxtest.Faults) { f.UsersRefused = true },
		"users-full": func(f *fritzboxtest.Faults) { f.UsersFull = true },
		"old":        func(f *fritzboxtest.Faults) { f.NoUsers = true },
	} {
		t.Run(want, func(t *testing.T) {
			e := open(t)
			e.box.Set(set)
			b := e.connect()
			if b.Steps[1].Fault != want || e.sec.Len() != 0 || e.box.Failed() != 0 {
				t.Fatal(steps(b))
			}
			b, err := e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Keep: true, User: fritzboxtest.User, Password: fritzboxtest.Password})
			if err != nil || steps(b) != "done open done done open open" || b.Own || b.User != fritzboxtest.User {
				t.Fatal(steps(b), err)
			}
			if b = e.phone(b.ID, fritzboxtest.Number, ""); b.Steps[4].State != "done" {
				t.Fatal(steps(b))
			}
			if err := e.send(false); err != nil {
				t.Fatal(err)
			}
		})
	}
	for want, set := range map[string]func(*fritzboxtest.Faults){
		"codes": func(f *fritzboxtest.Faults) { f.NoCodes = true },
		"clock": func(f *fritzboxtest.Faults) { f.WrongClock = true },
	} {
		t.Run(want, func(t *testing.T) {
			e := open(t)
			e.box.Set(set)
			b := e.connect()
			if steps(b) != allDone || b.Confirm.NoCode != want || b.Confirm.Way != "phone" || b.Confirm.HasCode || e.box.Presses() != 1 {
				t.Fatal(steps(b), b.Confirm, e.box.Presses())
			}
			e.press.Store(false)
			if err := e.send(false); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestABoxFromBeforeIsChangedOver(t *testing.T) {
	e := open(t)
	b := e.phone(e.create().ID, fritzboxtest.Number, "")
	trunk, was := b.Numbers[0].Trunk, e.box.Phones()[0]
	kept := e.sec.Len()
	if b = e.renew(b.ID); steps(b) != allDone || !b.Own || b.Confirm.Way != "code" || b.Numbers[0].Trunk != trunk || len(e.box.Phones()) != 1 || e.box.Phones()[0] != was || e.sec.Len() != kept+1 {
		t.Fatal(steps(b), b.Confirm, len(e.box.Phones()), e.sec.Len(), kept)
	}
	e.press.Store(false)
	if err := e.send(false); err != nil {
		t.Fatal(err)
	}
	e.silent(b)
	b, err := e.s.Update(t.Context(), b.ID, homebox.NumbersBoxChange{Keep: true, User: fritzboxtest.User, Password: fritzboxtest.Password})
	if err != nil || b.Own || b.Confirm.HasCode || len(e.ours()) != 0 || e.sec.Len() != kept {
		t.Fatal(err, b.Confirm, len(e.ours()), e.sec.Len())
	}
}

func TestAChangeOverThatFailsLeavesTheOldSignIn(t *testing.T) {
	e := open(t)
	b := e.phone(e.create().ID, fritzboxtest.Number, "")
	e.press.Store(false)
	if b = e.renew(b.ID); b.Steps[1].Fault != "confirm-expired" || b.Own || b.User != fritzboxtest.User {
		t.Fatal(steps(b))
	}
	if err := e.send(false); err != nil {
		t.Fatal(err)
	}
}

func TestAUserThatStaysIsTold(t *testing.T) {
	e := open(t)
	b := e.connect()
	e.box.Set(func(f *fritzboxtest.Faults) { f.Stays = true })
	left, err := e.numbers.Disconnect(t.Context(), b.ID, false)
	if err != nil || left != 0 || e.leftUser != b.User || len(e.box.Phones()) != 0 {
		t.Fatal(left, err, e.leftUser)
	}
}

func TestARefusedCodeIsNotFollowedByAnother(t *testing.T) {
	e := open(t)
	b := e.connect()
	e.press.Store(false)
	_ = e.box.Wait(t.Context(), 2*time.Hour)
	c, err := e.s.find(t.Context(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.sec.Put(t.Context(), c.box.CodeSecret, codeSecret(c, "JBSWY3DPEHPK3PXP")); err != nil {
		t.Fatal(err)
	}
	if err := e.send(false); !errors.Is(err, numbers.ErrSend) || e.box.Failed() != 1 {
		t.Fatal(err, e.box.Failed())
	}
	if err := e.send(false); err != nil {
		t.Fatal("the telephone did not take over", err)
	}
	e.sip.off.Store(true)
	started := e.box.Started()
	if err := e.send(false); !errors.Is(err, numbers.ErrSend) || e.box.Started() != started {
		t.Fatal(err)
	}
}

func TestNobodyIsAskedAgainForCallsAbroad(t *testing.T) {
	e := open(t)
	c, err := e.s.find(t.Context(), e.create().ID)
	if err != nil {
		t.Fatal(err)
	}
	cred, err := e.s.cred(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	e.box.AddPhone(fritzboxtest.Phone{User: "popcan-1", Name: "Popcan", Domestic: true})
	e.press.Store(false)
	b := e.s.box.Box(cred)
	e.s.abroad(t.Context(), c, b, b, "popcan-1")
	if e.box.Started() != 1 || e.box.Failed() != 1 || !e.box.Idle() {
		t.Fatal(e.box.Started(), e.box.Failed())
	}
}
