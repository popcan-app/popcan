package serverapps_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
)

const mine = "https://mine.example"

func (a *arranged) anew() {
	a.t.Helper()
	did[int64](a.t)(a.st.Q.ServerAppSignInAnew(a.t.Context(), db.ServerAppSignInAnewParams{App: "demo", Now: a.clock().Unix()}))
}

func (a *arranged) keepsMine() {
	a.t.Helper()
	a.is(serverapps.OneSignInOwn, "")
	a.isOpenOff()
	if a.l.is("issuer") != mine || a.l.is("secret") != "of mine" {
		a.t.Error("the sign-in of the owner is gone", a.l.set)
	}
}

func TestASignInThatIsFilledInButOffStays(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.l.change(func() { a.l.set = map[string]any{"openid": false, "issuer": mine, "secret": "of mine"} })
	a.arrange(true)
	a.keepsMine()
	a.arrange(false)
	a.keepsMine()

	a.l.change(func() { a.l.set["openid"] = true })
	a.anew()
	a.arrange(false)
	a.keepsMine()

	a.l.change(func() { a.l.set["openid"] = false })
	a.anew()
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "")
	a.isOpen(true)
}

func TestTheChoiceToSetItUpAgainOutlivesAFailure(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"GET /settings", "PATCH /settings"} {
		a := arranges(t, oneSignIn)
		a.l.change(func() { a.l.set = map[string]any{"openid": false, "issuer": mine, "secret": "of mine"} })
		a.arrange(true)
		a.keepsMine()
		a.anew()
		a.l.change(func() { a.l.fails[what] = true })
		for range 2 {
			a.refused(serverapps.StepSettings)
			a.is(serverapps.OneSignInFails, serverapps.CodeOneRefused)
		}
		a.l.change(func() { delete(a.l.fails, what) })
		a.arrange(false)
		a.is(serverapps.OneSignInOn, "")
		a.isOpen(true)
	}
}

func TestASignInFilledInAfterAFailureStays(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.l.change(func() { a.l.fails["PATCH /settings"] = true })
	a.refused(serverapps.StepSettings)
	a.l.change(func() {
		delete(a.l.fails, "PATCH /settings")
		a.l.set = map[string]any{"openid": false, "issuer": mine, "secret": "of mine"}
	})
	a.arrange(false)
	a.is(serverapps.OneSignInOwn, "")
	if a.l.is("issuer") != mine {
		t.Error("the sign-in of the owner is gone", a.l.set)
	}
}

func TestACopyThatCameBackIsAskedBeforeItIsSetUpAgain(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.l.change(func() { a.l.set = map[string]any{"openid": false, "issuer": mine, "secret": "of mine"} })
	a.arrange(true)
	a.anew()
	if err := a.m.ArrangementRestored(t.Context(), "demo", a.clock().Unix()); err != nil {
		t.Fatal(err)
	}
	a.arrange(false)
	a.keepsMine()
}

func TestAFailureBeforeTheDoorIsShutLeavesItOpen(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	if a.now().Open {
		t.Error("open before the first time")
	}
	a.arrange(true)
	if err := a.st.Q.PersonAppPut(t.Context(), db.PersonAppPutParams{Person: a.somebody("ben"), App: "demo"}); err != nil {
		t.Fatal(err)
	}
	a.address = "https://demo.example.com"
	for _, x := range []struct {
		what string
		open bool
	}{{"GET /settings", true}, {"PATCH /settings", false}} {
		a.l.change(func() { a.l.fails[x.what] = true })
		a.refused(serverapps.StepSettings)
		a.l.change(func() { delete(a.l.fails, x.what) })
		a.is(serverapps.OneSignInFails, serverapps.CodeOneRefused)
		a.isOpen(x.open)
		if s := a.now(); s.Open != x.open || !s.Members {
			t.Errorf("%s: %+v", x.what, s)
		}
		_, err := a.m.OpenByRound(t.Context(), "demo", serverapps.Visit{Person: "ben", Session: "s", Address: demoAt})
		if (err == nil) != x.open {
			t.Errorf("%s: a member: %v", x.what, err)
		}
	}
	a.arrange(false)
	if s := a.now(); s.State != serverapps.OneSignInOn || !s.Open {
		t.Errorf("%+v", s)
	}
}
