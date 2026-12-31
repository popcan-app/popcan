package serverapps_test

import (
	"context"
	"testing"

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
