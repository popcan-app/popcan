package passkeys_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/passkeys"
	"github.com/popcan-app/popcan/internal/vault"
)

type phone struct {
	*harness
	answered chan error
}

// answerFleet tells how the phone took each answer.
type answerFleet struct {
	fakeFleet
	mu   sync.Mutex
	done chan error
}

func (f *answerFleet) Do(_ context.Context, fn func(*deviceapi.Client) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := len(f.srv.Calls())
	err := fn(f.c)
	if slices.Contains(f.srv.Calls()[n:], "passkey.respond") {
		f.done <- err
	}
	return err
}

func startPhone(t *testing.T, a *fakeAsks) phone {
	t.Helper()
	srv := deviceapitest.New(deviceapitest.State{Features: []string{"passkeys"}})
	cl, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	p := phone{harness: &harness{srv: srv, stash: newStash(t), asks: a}, answered: make(chan error, 8)}
	e := passkeys.New(passkeys.Options{
		Stash: p.stash, Fleet: &answerFleet{c: cl, srv: srv, done: p.answered}, Asks: a, Window: 5 * time.Second, Every: time.Hour,
		Profile: func(_ context.Context, user int) string {
			if user != 10 {
				t.Errorf("asked for the name of %d", user)
			}
			return "the Android profile “Work” (10)"
		},
	})
	p.stash.OnPasskeyChange(e.Kick)
	go e.Run(t.Context())
	return p
}

func (p phone) answer(t *testing.T) string {
	t.Helper()
	select {
	case err := <-p.answered:
		return deviceapi.Code(err)
	case <-time.After(5 * time.Second):
		t.Fatal("the phone got no answer")
		return ""
	}
}

func (p phone) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: " + what)
		}
	}
}

func (p phone) login(t *testing.T, name string, apps ...string) string {
	t.Helper()
	pw := "pw-secret"
	e, err := p.stash.Create(t.Context(), vault.StashInput{Kind: vault.KindLogin, Name: name, Username: "ada", Value: &pw, Sites: []string{"example.com"}, Apps: apps}, vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	return e.ID
}

func (p phone) passkey(t *testing.T, into, account string) string {
	t.Helper()
	user := 0
	if l, err := p.stash.Get(t.Context(), into); err == nil && slices.Contains(l.Apps, "com.shop.app@10") {
		user = 10
	}
	res, err := p.stash.CreatePasskey(t.Context(), deviceapi.PasskeyCreate{
		RequestID: "seed", RP: deviceapi.RelyingParty{ID: "example.com"}, User: deviceapi.PasskeyUser{ID: account, Name: "ada"},
		PubKeyCredParams: []deviceapi.CredentialParam{{Type: "public-key", Alg: -7}}, AndroidUser: user,
	}, into, vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	return res.CredentialID
}

func newPasskey(user int) map[string]any {
	m := map[string]any{
		"rp": map[string]any{"id": "example.com", "name": "Example"}, "package": "com.shop.app",
		"user": map[string]any{"id": "dXNlcg", "name": "ada"}, "pubKeyCredParams": []map[string]any{{"type": "public-key", "alg": -7}},
	}
	if user > 0 {
		m["androidUser"] = user
	}
	return m
}

func signIn(cred string, user int) map[string]any {
	m := map[string]any{"credentialId": cred, "rpId": "example.com", "clientDataHash": hashB64(), "package": "com.shop.app"}
	if user > 0 {
		m["androidUser"] = user
	}
	return m
}

func TestAPasskeyOfOneProfileStaysInIt(t *testing.T) {
	t.Parallel()
	p := startPhone(t, &fakeAsks{status: asks.StatusAllowed})
	work, every := p.login(t, "Work", "com.shop.app@10"), p.login(t, "Every", "com.shop.app")
	inWork, inEvery := p.passkey(t, work, "d29yaw"), p.passkey(t, every, "ZXZlcnk")
	both := []string{inWork, inEvery}
	slices.Sort(both)
	p.srv.Emit("fleet.reconnected", map[string]any{})
	offered := func(user int) []string {
		l := p.srv.OfferedPasskeys("example.com", user)
		slices.Sort(l)
		return l
	}
	kick := func() {
		t.Helper()
		in := vault.StashInput{Kind: vault.KindLogin, Name: "Every", Username: "ada", Sites: []string{"example.com"}, Apps: []string{"com.shop.app"}}
		if _, err := p.stash.Update(t.Context(), every, in, vault.StashActor{Kind: "you"}); err != nil {
			t.Fatal(err)
		}
	}
	kick()
	p.until(t, "the phone has both", func() bool { return slices.Equal(offered(10), both) })
	for _, user := range []int{0, 11} {
		if l := offered(user); !slices.Equal(l, []string{inEvery}) {
			t.Errorf("user %d is offered %v", user, l)
		}
	}

	p.srv.AskPasskey("passkey.get", "g1", signIn(inWork, 0))
	if code := p.answer(t); code != "" {
		t.Fatal(code)
	}
	if n, _ := p.asks.asked(); n != 0 {
		t.Error("the owner was asked about a passkey of another profile")
	}
	hash := make([]byte, 32)
	for user, want := range map[int]bool{0: false, 11: false, 10: true} {
		if _, err := p.stash.SignPasskey(t.Context(), inWork, "example.com", user, hash, vault.StashActor{Kind: "you"}); (err == nil) != want {
			t.Errorf("signed for user %d: %v", user, err)
		}
	}
	p.srv.AskPasskey("passkey.get", "g2", signIn(inWork, 10))
	if code := p.answer(t); code != "" {
		t.Fatal(code)
	}
	p.asks.mu.Lock()
	body := p.asks.body
	p.asks.mu.Unlock()
	if body != "The app com.shop.app in the Android profile “Work” (10) asked to sign in with a passkey for example.com." {
		t.Error(body)
	}

	in := vault.StashInput{Kind: vault.KindLogin, Name: "Work", Username: "ada", Sites: []string{"example.com"}}
	if _, err := p.stash.Update(t.Context(), work, in, vault.StashActor{Kind: "you"}); err != nil {
		t.Fatal(err)
	}
	p.until(t, "a login that lost its last app is offered nowhere", func() bool { return !slices.Contains(offered(0), inWork) && !slices.Contains(offered(10), inWork) })
	in.Apps = []string{"com.shop.app"}
	if _, err := p.stash.Update(t.Context(), work, in, vault.StashActor{Kind: "you"}); err != nil {
		t.Fatal(err)
	}
	p.until(t, "a login for an app in every profile is offered everywhere", func() bool { return slices.Equal(offered(0), both) })
}

func TestANewPasskeyIsNotSavedInALoginOfAnotherProfile(t *testing.T) {
	t.Parallel()
	a := &fakeAsks{status: asks.StatusAnswered, pick: "New login"}
	p := startPhone(t, a)
	p.login(t, "Work", "com.shop.app@10")
	p.login(t, "Other", "com.shop.app@11")
	p.srv.AskPasskey("passkey.create", "c1", newPasskey(10))
	if code := p.answer(t); code != "" {
		t.Fatal(code)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !slices.Equal(a.options, []string{"Work · ada", "New login", "Do not create it"}) || !strings.HasPrefix(a.body, "The app com.shop.app in the Android profile “Work” (10) asked to create") {
		t.Errorf("%q %q", a.options, a.body)
	}
}

func TestAPasskeyTheAppNeverGotIsNotKept(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		into, say bool
	}{"in a new login": {}, "in a login": {into: true}, "the phone says so first": {say: true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := &fakeAsks{status: asks.StatusAllowed}
			p := startPhone(t, a)
			var login, older string
			if c.into {
				login = p.login(t, "Shop")
				older = p.passkey(t, login, "dXNlcg")
				a.status, a.pick = asks.StatusAnswered, "Shop · ada"
			}
			asked := make(chan struct{})
			a.hold = func() {
				p.srv.EndPasskey("c1", c.say)
				close(asked)
			}
			p.srv.AskPasskey("passkey.create", "c1", newPasskey(0))
			<-asked
			if code := p.answer(t); code != "nothing_pending" {
				t.Fatalf("the phone said %q", code)
			}
			var want []string
			if older != "" {
				want = []string{older}
			}
			p.until(t, "the passkey is gone", func() bool {
				l, err := p.stash.Passkeys(t.Context())
				var got []string
				for _, k := range l {
					got = append(got, k.ID)
				}
				return err == nil && slices.Equal(got, want)
			})
			l, err := p.stash.List(t.Context(), "login", "", "", "", "", 0)
			if err != nil || c.into != (len(l.Items) == 1) {
				t.Fatalf("%+v %v", l, err)
			}
			if c.into {
				e, err := p.stash.Get(t.Context(), login)
				if err != nil || e.Passkeys != 1 || len(e.Keys) != 1 || e.Keys[0].Mark != "" {
					t.Fatalf("%+v %v", e, err)
				}
			}
		})
	}
}

func TestAnAnswerNobodyConfirmedKeepsThePasskey(t *testing.T) {
	t.Parallel()
	p := startPhone(t, &fakeAsks{status: asks.StatusAllowed})
	p.srv.Handle("passkey.respond", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "internal"} })
	p.srv.AskPasskey("passkey.create", "c1", newPasskey(0))
	if code := p.answer(t); code != "internal" {
		t.Fatal(code)
	}
	p.until(t, "the phone is offered it", func() bool { return len(p.srv.OfferedPasskeys("example.com", 0)) == 1 })
}
