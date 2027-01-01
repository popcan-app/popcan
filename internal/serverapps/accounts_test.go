package serverapps_test

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

const forEach = `
  signin:
    way: accounts
    form: /login
    person:
      - {path: /users, heads: {Authorization: "Bearer {token}", X-Password: "{ownerpassword}"}, body: '{"name":"{login}","full":"{name}","password":"{password}","admin":false}', status: 201}
`

// invited is somebody who may open the app.
func (r *rig) invited(id, name string) {
	r.t.Helper()
	if _, err := r.st.DB.ExecContext(r.t.Context(), "INSERT INTO people (id, name, login, webauthn_id, created_at) VALUES (?, ?, ?, ?, 1)", id, name, id, id); err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.Q.PersonAppPut(r.t.Context(), db.PersonAppPutParams{Person: id, App: "demo"}); err != nil {
		r.t.Fatal(err)
	}
}

func (a *arranged) comes(person string) (serverapps.Entry, error) {
	return a.m.Enter(a.t.Context(), "demo", serverapps.Visit{Person: person, Session: "s", Address: demoAt})
}

func (a *arranged) loginOf(person string) (db.PeopleLogin, string) {
	a.t.Helper()
	l := did[db.PeopleLogin](a.t)(a.st.Q.PersonLoginGet(a.t.Context(), db.PersonLoginGetParams{Person: person, App: "demo"}))
	return l, did[string](a.t)(a.stash.Value(a.t.Context(), l.Secret, "test"))
}

func (a *arranged) cookie(person, want string) {
	a.t.Helper()
	if e := did[serverapps.Entry](a.t)(a.comes(person)); !slices.Equal(e.Cookies, []string{"sid=" + want + "; Path=/"}) {
		a.t.Errorf("%q: %+v", person, e)
	}
}

func TestEachPersonGetsAnAccountWhenTheyComeFirst(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach+firstSettings)
	a.arrange(true)
	a.is(serverapps.OneSignInOn, "", done, done)
	a.invited("ben", `Ben","admin":true,"x":"`)
	if len(a.l.accounts) != 1 {
		t.Error("an account before anybody came")
	}
	a.cookie("ben", "pw-u2")
	a.cookie("", "pw-u1")
	a.cookie("ben", "pw-u2")
	l, password := a.loginOf("ben")
	if b := a.l.accounts[1]; len(a.l.accounts) != 2 || b.name != "ben" || b.full != `Ben","admin":true,"x":"` || b.admin || b.password != password || len(password) < 20 || l.GoodAt != a.clock().Unix() {
		t.Errorf("%+v %+v", b, l)
	}
	if n := a.l.times("POST /users"); n != 1 {
		t.Error("asked for it", n, "times")
	}
	if s := a.now(); s.Open || len(s.NotJoined) != 0 || s.Form != demoAt+"/login" {
		t.Errorf("%+v", s)
	}
	if asks := did[bool](t)(a.m.AsksPopcan(t.Context(), "demo")); asks {
		t.Error("nobody of this app needs Popcan")
	}
	if len(a.p.froms) != 0 {
		t.Error("the app was made to ask Popcan")
	}
}

func TestNobodyGetsAnAccountWithoutTheRight(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.invited("ben", "Ben")
	if _, err := a.comes("ben"); !errors.Is(err, serverapps.ErrNoSignIn) {
		t.Error("before the app is set up", err)
	}
	a.arrange(true)
	if err := a.st.Q.PersonAppsClear(t.Context(), "ben"); err != nil {
		t.Fatal(err)
	}
	before := a.stashed()
	if _, err := a.comes("ben"); !errors.Is(err, serverapps.ErrNoSignIn) {
		t.Error(err)
	}
	if n := len(did[[]db.PeopleLogin](t)(a.st.Q.PersonLoginsOfApp(t.Context(), "demo"))); n != 0 || a.l.times("POST /users") != 0 || a.stashed() != before {
		t.Error("something was made for somebody who may not come", n)
	}
}

func TestAnAccountThatWasCutOffGoesOnWithItsPassword(t *testing.T) {
	t.Parallel()
	for name, hangs := range map[string]bool{"before the app": false, "after the app": true} {
		a := arranges(t, forEach)
		a.arrange(true)
		a.invited("ben", "Ben")
		if hangs {
			a.l.change(func() { a.l.hangs = true })
		} else {
			a.l.change(func() { a.l.loads = "POST /users" })
		}
		if _, err := a.comes("ben"); err == nil {
			t.Fatal(name, "it went well")
		}
		l, password := a.loginOf("ben")
		if l.GoodAt >= 0 || len(a.now().NotJoined) != 0 {
			t.Errorf("%s: %+v", name, l)
		}
		a.l.change(func() { a.l.loads = "" })
		a.cookie("ben", "pw-u2")
		if again, same := a.loginOf("ben"); again.GoodAt <= 0 || same != password || len(a.l.accounts) != 2 {
			t.Errorf("%s: %+v, %d accounts", name, again, len(a.l.accounts))
		}
	}
}

func TestAnAccountSomebodyMadeByHandIsNobodyElses(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	a.invited("ben", "Ben")
	a.l.change(func() { a.l.add("ben", "by hand", "") })
	for i := range 3 {
		before := a.l.times("POST /login")
		if e, err := a.comes("ben"); err == nil || errors.Is(err, serverapps.ErrNoSignIn) {
			t.Fatalf("%+v %v", e, err)
		}
		if n := a.l.times("POST /login") - before; n != max(1, 2-i) {
			t.Error("signed in", n, "times: for the owner, and once to see whose it is")
		}
		if s := a.now(); !slices.Equal(s.NotJoined, []string{"Ben"}) || s.State != serverapps.OneSignInOn {
			t.Errorf("%+v", s)
		}
	}
	if b := a.l.accounts[1]; b.password != "by hand" || len(a.l.accounts) != 2 {
		t.Errorf("%+v", b)
	}
	a.l.change(func() { a.l.accounts[1].name = "ben by hand" })
	a.cookie("ben", "pw-u3")
	if s := a.now(); len(s.NotJoined) != 0 {
		t.Errorf("%+v", s)
	}
}

func TestALoginTheOwnerTypedIsUsedAsItIs(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	a.l.change(func() { a.l.add("anna", "hers", "") })
	a.member("anna", "anna", "hers")
	if err := a.st.Q.PersonAppPut(t.Context(), db.PersonAppPutParams{Person: "anna", App: "demo"}); err != nil {
		t.Fatal(err)
	}
	a.cookie("anna", "pw-u2")
	if a.l.times("POST /users") != 0 || len(a.now().NotJoined) != 0 {
		t.Error("an account was made beside the one they have")
	}
}

func TestACopyFromBeforeAnAccountMakesItAgain(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	for _, id := range []string{"ben", "eva"} {
		a.invited(id, id)
	}
	a.cookie("ben", "pw-u2")
	copied := a.clock().Unix()
	a.advance(time.Hour)
	a.cookie("eva", "pw-u3")
	_, password := a.loginOf("eva")
	a.l.change(func() { a.l.accounts = a.l.accounts[:2] })
	if err := a.m.ArrangementRestored(t.Context(), "demo", copied); err != nil {
		t.Fatal(err)
	}
	a.cookie("ben", "pw-u2")
	a.cookie("eva", "pw-u3")
	if _, again := a.loginOf("eva"); again != password || a.l.times("POST /users") != 3 {
		t.Error("another password, or asked once more for somebody who was there", a.l.times("POST /users"))
	}
}

func TestTwoOpeningsMakeOneAccount(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	a.invited("ben", "Ben")
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() { a.cookie("ben", "pw-u2") })
	}
	all.Wait()
	if n := a.l.times("POST /users"); n != 1 {
		t.Error("asked", n, "times")
	}
}

func TestAnOwnerWhoseLoginIsWrongIsAskedForIt(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	a.invited("ben", "Ben")
	a.l.change(func() { a.l.accounts[0].password = "changed in the app" })
	if _, err := a.comes("ben"); err == nil {
		t.Fatal("it went well")
	}
	a.is(serverapps.OneSignInWaits, serverapps.CodeOneAccount)
	if len(a.now().NotJoined) != 0 || a.l.times("POST /users") != 0 {
		t.Error("the person is blamed for it")
	}
	did[serverapps.ServerAppSignIn](t)(a.m.ChangeSignIn(t.Context(), "demo", "s", serverapps.ServerAppSignInChange{Login: "owner", Password: "changed in the app"}))
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "")
	a.cookie("ben", "pw-u2")
}

func TestAnAppWithAccountsMayBeOnAnotherServer(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	if _, err := a.st.DB.ExecContext(t.Context(), "UPDATE server_apps SET machine = 'm_far' WHERE id = 'demo'"); err != nil {
		t.Fatal(err)
	}
	a.arrange(true)
	a.is(serverapps.OneSignInOn, "")
}

func TestAProgramMakesAnAccountAndNeverSeesThePasswordInItsWords(t *testing.T) {
	t.Parallel()
	a := arranges(t, `
  signin:
    way: accounts
    person: [{run: {service: web, user: www-data, args: [create-user, --user, "{login}"], input: "{password}"}}]
`)
	a.arrange(true)
	a.invited("ben", "Ben")
	a.box.Programs("demo", func(c run.Command) (run.Result, error) {
		a.l.change(func() { a.l.add(c.Args[2], c.Input, "") })
		return run.Result{Out: "made with " + c.Input}, nil
	})
	a.cookie("ben", "pw-u2")
	_, password := a.loginOf("ben")
	all := a.box.Did("demo")
	if len(all) != 1 || all[0].User != "www-data" || all[0].Input != password || strings.Contains(strings.Join(all[0].Args, " "), password) {
		t.Errorf("%+v", all)
	}
}

func (r *rig) stashed() (n int) {
	for i := range 50 {
		if _, err := r.stash.Value(r.t.Context(), "sec"+strconv.Itoa(i), "test"); err == nil {
			n++
		}
	}
	return n
}

func TestAnAppThatAskedPopcanBeforeMayMoveOnceItHasAccounts(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	if err := a.st.Q.ServerAppSignInShut(t.Context(), db.ServerAppSignInShutParams{App: "demo", Now: 1, Form: "/login"}); err != nil {
		t.Fatal(err)
	}
	a.arrange(true)
	if asks := did[bool](t)(a.m.AsksPopcan(t.Context(), "demo")); asks {
		t.Error("its people have passwords")
	}
	a.isOpen(false)
}

func TestTheLogOfAnAppHasNoPasswordOfItsPeople(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	a.invited("ben", "Ben")
	a.cookie("ben", "pw-u2")
	_, password := a.loginOf("ben")
	a.box.lines = []run.Line{{Service: "web", Text: "made ben with " + password}}
	got := did[[]run.Line](t)(a.m.Logs(t.Context(), "demo", serverapps.ServerAppLogQuery{Most: 10}))
	if len(got) != 1 || strings.Contains(got[0].Text, password) || !strings.Contains(got[0].Text, "made ben") {
		t.Errorf("%+v", got)
	}
}

const inTwoSteps = `
  signin:
    way: accounts
    person:
      - {path: /users, heads: {Authorization: "Bearer {token}", X-Password: "{ownerpassword}"}, body: '{"name":"{login}","password":"{password}"}', status: 201}
      - {run: {service: web, args: [limit, "{login}"]}}
`

func TestAnAccountCountsOnlyOnceAllItsStepsAreDone(t *testing.T) {
	t.Parallel()
	a := arranges(t, inTwoSteps)
	a.arrange(true)
	a.invited("ben", "Ben")
	limited := 0
	a.box.Programs("demo", func(run.Command) (run.Result, error) { return run.Result{Exit: 1}, nil })
	for range 2 {
		if e, err := a.comes("ben"); err == nil {
			t.Fatalf("in with the rights of a new account: %+v", e)
		}
		if l, _ := a.loginOf("ben"); l.GoodAt != -1 || len(a.now().NotJoined) != 0 {
			t.Errorf("%+v", l)
		}
	}
	a.box.Programs("demo", func(run.Command) (run.Result, error) { limited++; return run.Result{}, nil })
	a.cookie("ben", "pw-u2")
	if limited != 1 || len(a.l.accounts) != 2 {
		t.Error(limited, len(a.l.accounts))
	}
	a.invited("eva", "Eva")
	a.l.change(func() { a.l.add("eva", "by hand", "") })
	if _, err := a.comes("eva"); err == nil || limited != 1 {
		t.Error("the account of somebody else was changed", err, limited)
	}
}

func TestAnAppThatRefusedTheOwnerOnceTakesNewPeopleAfterTheyGetIn(t *testing.T) {
	t.Parallel()
	a := arrangesWith(t, forEach)
	on := func() bool { return a.now().State == serverapps.OneSignInOn && !a.m.Works() }
	a.until("the first arrangement", on)
	a.invited("ben", "Ben")
	kept := a.l.accounts[0].password
	a.l.change(func() { a.l.accounts[0].password = "shut for a while" })
	if _, err := a.comes("ben"); err == nil {
		t.Fatal("it went well")
	}
	a.is(serverapps.OneSignInWaits, serverapps.CodeOneAccount)
	a.l.change(func() { a.l.accounts[0].password = kept })
	did[serverapps.Entry](t)(a.m.Enter(t.Context(), "demo", serverapps.Visit{Session: "s", Address: demoAt, Once: true}))
	a.until("another arrangement", on)
	a.cookie("ben", "pw-u2")
}

func TestAnAccountTheOwnerDeletedInTheAppIsMadeAgain(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	a.invited("ben", "Ben")
	a.cookie("ben", "pw-u2")
	was, password := a.loginOf("ben")
	a.advance(time.Hour)
	a.l.change(func() { a.l.accounts = a.l.accounts[:1] })
	a.cookie("ben", "pw-u2")
	if l, same := a.loginOf("ben"); same != password || l.GoodAt != was.GoodAt || a.l.accounts[1].password != password {
		t.Errorf("%+v", l)
	}
}

func TestWhoeverChangedTheirPasswordInTheAppKeepsTheirAccount(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	a.invited("ben", "Ben")
	a.cookie("ben", "pw-u2")
	was, _ := a.loginOf("ben")
	a.advance(time.Hour)
	a.l.change(func() { a.l.accounts[1].password = "his own" })
	before := a.l.times("POST /login")
	if e, err := a.comes("ben"); err == nil || a.l.times("POST /login") != before+2 {
		t.Errorf("%+v, signed in %d times, not once as him and once as the owner", e, a.l.times("POST /login")-before)
	}
	if l, _ := a.loginOf("ben"); l != was || len(a.l.accounts) != 2 || a.l.accounts[1].password != "his own" || len(a.now().NotJoined) != 0 {
		t.Errorf("%+v, %d accounts", l, len(a.l.accounts))
	}
}

const asksFirst = `
  signin:
    way: accounts
    person:
      - {path: "/users?name={login}", heads: {Authorization: "Bearer {token}"}, has: [found=false]}
      - {path: /users, heads: {Authorization: "Bearer {token}", X-Password: "{ownerpassword}"}, body: '{"name":"{login}","password":"{password}"}', status: 201}
`

func TestANameIsTakenWhenTheAppSaysSoBeforeItIsAsked(t *testing.T) {
	t.Parallel()
	a := arranges(t, asksFirst)
	a.arrange(true)
	a.invited("ben", "Ben")
	a.l.change(func() { a.l.add("Ben", "by hand", "") })
	if e, err := a.comes("ben"); err == nil || a.l.times("POST /users") != 0 || !slices.Equal(a.now().NotJoined, []string{"Ben"}) {
		t.Errorf("%+v %v %+v", e, err, a.now())
	}
	a.l.change(func() { a.l.accounts, a.l.hangs = a.l.accounts[:1], true })
	if _, err := a.comes("ben"); err == nil {
		t.Fatal("it went well")
	}
	a.cookie("ben", "pw-u2")
	if l, _ := a.loginOf("ben"); l.GoodAt <= 0 || a.l.times("POST /users") != 1 || len(a.now().NotJoined) != 0 {
		t.Errorf("%+v", l)
	}
	a.invited("eva", "Eva")
	a.l.change(func() { a.l.fails = map[string]bool{"GET /users": true} })
	if _, err := a.comes("eva"); err == nil || len(a.now().NotJoined) != 0 {
		t.Errorf("a fault is no answer: %v %+v", err, a.now())
	}
}

func TestAnAppThatIsTooBusySaysNothingAboutAName(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	a.invited("ben", "Ben")
	a.l.change(func() { a.l.hangs = true })
	if _, err := a.comes("ben"); err == nil {
		t.Fatal("it went well")
	}
	a.l.change(func() { a.l.shut = "ben" })
	if _, err := a.comes("ben"); err == nil || len(a.now().NotJoined) != 0 {
		t.Errorf("%v %+v", err, a.now())
	}
	a.l.change(func() { a.l.shut = "" })
	a.cookie("ben", "pw-u2")
}

func TestATakenNameStaysNamedWhileTheAppCannotBeAsked(t *testing.T) {
	t.Parallel()
	a := arranges(t, forEach)
	a.arrange(true)
	a.invited("ben", "Ben")
	a.l.change(func() { a.l.add("ben", "by hand", "") })
	if _, err := a.comes("ben"); err == nil {
		t.Fatal("it went well")
	}
	a.l.change(func() { a.l.loads = "POST /login" })
	if _, err := a.comes("ben"); err == nil || !slices.Equal(a.now().NotJoined, []string{"Ben"}) {
		t.Errorf("%v %+v", err, a.now())
	}
}
