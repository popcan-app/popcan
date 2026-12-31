package serverapps_test

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
)

func TestALoginTypedInTheMiddleOfARenewalSwitchesNothingOff(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.arrange(true)
	password := a.l.accounts[0].password
	a.address = "https://demo.example.com"
	a.p.fail = context.DeadlineExceeded
	if _, err := a.m.ArrangeFrom(t.Context(), "demo", serverapps.StepAccount, false); err == nil {
		t.Fatal("it went well")
	}
	a.l.change(func() { a.l.set["openid"] = false })
	a.p.fail = nil
	did[serverapps.ServerAppSignIn](t)(a.m.ChangeSignIn(t.Context(), "demo", "s", serverapps.ServerAppSignInChange{Login: "owner", Password: password}))
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "")
	a.isOpen(true)
}

func TestACopyFromBeforeTheSwitchIsAskedAgain(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.arrange(true)
	a.advance(time.Hour)
	copied := a.clock().Unix()
	a.advance(time.Hour)
	a.l.change(func() { a.l.set["openid"] = false })
	a.arrange(false)
	a.is(serverapps.OneSignInOwn, "")
	for _, x := range []struct {
		copied int64
		on     bool
		want   serverapps.OneSignInState
	}{
		{a.clock().Unix(), false, serverapps.OneSignInOwn},
		{copied, true, serverapps.OneSignInOn},
	} {
		if err := a.m.ArrangementRestored(t.Context(), "demo", x.copied); err != nil {
			t.Fatal(err)
		}
		a.l.change(func() { a.l.set["openid"] = x.on })
		a.arrange(false)
		a.is(x.want, "")
		a.isOpen(x.on)
	}
}
