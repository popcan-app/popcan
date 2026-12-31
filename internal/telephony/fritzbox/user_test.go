package fritzbox_test

import (
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox/fritzboxtest"
	"github.com/popcan-app/popcan/internal/totp"
)

const ownPassword = "Example0Password1Example"

func TestTheNameOfTheUserLasts(t *testing.T) {
	a, b := fritzbox.UserName("a"), fritzbox.UserName("b")
	if a == b || a != fritzbox.UserName("a") || !regexp.MustCompile(`^popcan_[a-z2-7]{8}$`).MatchString(a) {
		t.Fatal(a, b)
	}
}

func TestAUserWithCodes(t *testing.T) {
	b, h, p := start(t)
	h.way = fritzbox.WayPress
	name := fritzbox.UserName("a")
	admin := p.Once(b.Cred())
	uid, err := admin.SetUser(t.Context(), name, ownPassword)
	if err != nil {
		t.Fatal(err)
	}
	secret, used, err := admin.MakeCodes(t.Context(), uid)
	if err != nil || used.IsZero() || b.Presses() != 1 {
		t.Fatal(err, b.Presses())
	}
	if key, err := totp.ParseSecret(secret); err != nil || !slices.Equal(key, b.People()[1].Secret) {
		t.Fatal(err)
	}
	if again, err := admin.SetUser(t.Context(), name, ownPassword); err != nil || again != uid || len(b.People()) != 2 {
		t.Fatal(again, err)
	}
	if err := admin.DropUser(t.Context(), name); err != nil || len(b.People()) != 1 {
		t.Fatal(err)
	}
	if err := admin.DropUser(t.Context(), name); err != nil {
		t.Fatal("one that is gone", err)
	}
	if err := admin.DropUser(t.Context(), fritzboxtest.User); err == nil {
		t.Fatal("a user of the owner may be removed")
	}
	if _, err := admin.SetUser(t.Context(), fritzboxtest.User, ownPassword); err == nil {
		t.Fatal("a user of the owner gets another password")
	}
}

func TestAUserIsNotMadeWithoutAPress(t *testing.T) {
	b, h, p := start(t)
	h.way, h.lazy = fritzbox.WayPress, true
	_, err := p.Once(b.Cred()).SetUser(t.Context(), fritzbox.UserName("a"), ownPassword)
	want(t, err, fritzbox.FaultConfirmExpired, telephony.ErrRejected)
	if len(b.People()) != 1 || b.Failed() != 1 || !b.Idle() {
		t.Fatal(b.Failed())
	}
	h.nobody = true
	_, err = p.Once(b.Cred()).SetUser(t.Context(), fritzbox.UserName("a"), ownPassword)
	want(t, err, fritzbox.FaultConfirmNobody, telephony.ErrRejected)
	h.nobody = false
	b.Begin()
	_, err = p.Once(b.Cred()).SetUser(t.Context(), fritzbox.UserName("a"), ownPassword)
	want(t, err, fritzbox.FaultConfirmBusy, telephony.ErrRejected)
	if b.Failed() != 1 {
		t.Fatal(b.Failed())
	}
}

func TestARefusalIsRememberedWithoutThePassword(t *testing.T) {
	b, _, p := start(t)
	bad := b.Cred()
	bad.Secret = "wrong"
	for range 3 {
		box := p.Once(bad)
		_, err := box.Rights(t.Context())
		want(t, err, fritzbox.FaultAuth, telephony.ErrAuth)
		p.Done(t.Context(), box)
	}
	if b.SignIns() != 1 {
		t.Fatal(b.SignIns())
	}
	_ = b.Wait(t.Context(), 11*time.Minute)
	box := p.Once(bad)
	if _, err := box.Rights(t.Context()); err == nil || b.SignIns() != 2 {
		t.Fatal(b.SignIns())
	}
}

func TestTheUsersOfASignIn(t *testing.T) {
	b, _, p := start(t)
	at := telephony.Credentials{Host: fritzboxtest.Host, Key: b.Certificate()}
	if n, err := p.Once(at).Names(t.Context()); err != nil || !slices.Equal(n, []string{fritzboxtest.User}) || b.SignIns() != 0 {
		t.Fatal(n, err)
	}
	b.Set(func(f *fritzboxtest.Faults) { f.Hidden = true })
	if n, err := p.Once(at).Names(t.Context()); err != nil || len(n) != 0 {
		t.Fatal(n, err)
	}
}
