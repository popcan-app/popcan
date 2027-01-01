package oidc_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	coreos "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	home = "http://192.168.1.20:8101"
	back = "/auth/openid/callback"
)

var testKey = sync.OnceValue(func() []byte {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil
	}
	b, _ := x509.MarshalPKCS8PrivateKey(k)
	return b
})

// office is the provider with false people and apps around it.
type office struct {
	t      *testing.T
	p      *oidc.Provider
	q      *db.Queries
	mu     sync.Mutex
	later  time.Duration
	places map[string]oidc.Place
	out    map[string]error
	join   []bool
	broken error
}

func (o *office) now() time.Time {
	o.mu.Lock()
	defer o.mu.Unlock()
	return time.Now().Add(o.later)
}

func (o *office) wait(d time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.later += d
}

func (o *office) set(app string, change func(*oidc.Place)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	p := o.places[app]
	change(&p)
	o.places[app] = p
}

func (o *office) shut(app, person string, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.out[app+"/"+person] = err
}

func (o *office) SignInOf(_ context.Context, app string) (oidc.Place, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	p, ok := o.places[app]
	if !ok {
		return p, oidc.ErrOff
	}
	return p, o.broken
}

func (o *office) May(_ context.Context, app string, w oidc.Who) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.out[app+"/"+w.Person]
}

func (o *office) Claims(_ context.Context, app string, w oidc.Who, joining bool) (oidc.Claims, error) {
	o.mu.Lock()
	o.join = append(o.join, joining)
	o.mu.Unlock()
	if w.Person == "stranger" && !joining {
		return oidc.Claims{}, oidc.ErrNotJoined
	}
	sub, uid, mail := o.p.Derived(app, w)
	return oidc.Claims{Sub: sub, Name: "Name of " + w.Person, Login: "login-" + w.Person, UID: uid, Mail: mail}, nil
}

func build(t *testing.T) *office {
	t.Helper()
	o := bare(t)
	if n, err := o.q.OIDCKeyPut(t.Context(), db.OIDCKeyPutParams{Key: testKey(), Salt: []byte(strings.Repeat("s", 32)), Owner: "the-owner", MadeAt: 1}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	return o
}

func bare(t *testing.T) *office {
	t.Helper()
	o := &office{t: t, q: apitest.New(t).Store.Q, places: map[string]oidc.Place{}, out: map[string]error{}}
	for app, at := range map[string]string{"shelf": home, "photos": "https://photos.example.com"} {
		o.places[app] = oidc.Place{Address: at, Form: "/login?autoLaunch=0", Back: []string{back, "/index?do=back"}, On: true}
	}
	o.open()
	return o
}

func (o *office) open() {
	o.p = oidc.New(oidc.Options{Q: o.q, People: o, Apps: o, Now: o.now, Log: store.NopLogger()})
	o.t.Cleanup(func() { _ = o.p.Close() })
}

// at is a client in the container of an app.
func (o *office) at(app string) *http.Client {
	tr := &http.Transport{DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		if addr != net.JoinHostPort(spec.PopcanHost, "9001") {
			return nil, errors.New("no network but the one to Popcan")
		}
		mine, theirs := net.Pipe()
		o.p.Take(ctx, app, spec.WaySignIn, theirs)
		return mine, nil
	}}
	o.t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 20 * time.Second}
}

// foreign is an app with a client of somebody else's making.
type foreign struct {
	o    *office
	app  string
	ctx  context.Context
	idp  *coreos.Provider
	conf oauth2.Config
}

func (o *office) foreign(app, address string) *foreign {
	o.t.Helper()
	ctx := coreos.ClientContext(o.t.Context(), o.at(app))
	idp, err := coreos.NewProvider(ctx, oidc.Issuer)
	if err != nil {
		o.t.Fatal(err)
	}
	id, secret := o.p.Client(app)
	return &foreign{o, app, ctx, idp, oauth2.Config{ClientID: id, ClientSecret: secret, Endpoint: idp.Endpoint(), RedirectURL: address + back, Scopes: []string{"openid", "profile", "email"}}}
}

func (o *office) answer(app string, w oidc.Who, from oidc.From, asked string) (url.Values, error) {
	o.t.Helper()
	u, err := url.Parse(asked)
	if err != nil {
		o.t.Fatal(err)
	}
	to, err := o.p.Answer(o.t.Context(), app, w, oidc.Asked{Query: u.Query(), At: home, From: from})
	if err != nil {
		return nil, err
	}
	got, err := url.Parse(to)
	if err != nil {
		o.t.Fatal(err)
	}
	return got.Query(), nil
}

func (f *foreign) code(w oidc.Who, from oidc.From, more ...oauth2.AuthCodeOption) string {
	f.o.t.Helper()
	got, err := f.o.answer(f.app, w, from, f.conf.AuthCodeURL("the state", more...))
	if err != nil || got.Get("state") != "the state" || got.Get("code") == "" {
		f.o.t.Fatal(got, err)
	}
	return got.Get("code")
}

func (f *foreign) subject(w oidc.Who, from oidc.From) string {
	f.o.t.Helper()
	tok, err := f.conf.Exchange(f.ctx, f.code(w, from))
	if err != nil {
		f.o.t.Fatal(err)
	}
	info, err := f.idp.UserInfo(f.ctx, oauth2.StaticTokenSource(tok))
	if err != nil {
		f.o.t.Fatal(err)
	}
	return info.Subject
}

func refusedWith(err error, code string) bool {
	x, ok := errors.AsType[*oauth2.RetrieveError](err)
	return ok && x.ErrorCode == code
}

var (
	owner = oidc.Who{Session: "s0"}
	anna  = oidc.Who{Person: "anna", Session: "s1"}
)

func TestAForeignClientSignsSomebodyIn(t *testing.T) {
	t.Parallel()
	o := build(t)
	for _, style := range []oauth2.AuthStyle{oauth2.AuthStyleInHeader, oauth2.AuthStyleInParams} {
		f := o.foreign("shelf", home)
		f.conf.Endpoint.AuthStyle = style
		if f.conf.Endpoint.AuthURL != home+"/.popcan/signin" {
			t.Fatal(f.conf.Endpoint)
		}
		verifier := oauth2.GenerateVerifier()
		code := f.code(anna, oidc.Opening, oauth2.S256ChallengeOption(verifier), coreos.Nonce("the nonce"))
		tok, err := f.conf.Exchange(f.ctx, code, oauth2.VerifierOption(verifier))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := tok.Extra("id_token").(string)
		id, err := f.idp.Verifier(&coreos.Config{ClientID: "shelf"}).Verify(f.ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := id.VerifyAccessToken(tok.AccessToken); err != nil || id.Nonce != "the nonce" {
			t.Error(err, id.Nonce)
		}
		if life := time.Until(id.Expiry); life > 5*time.Minute || life < 4*time.Minute {
			t.Error(life)
		}
		info, err := f.idp.UserInfo(f.ctx, oauth2.StaticTokenSource(tok))
		if err != nil {
			t.Fatal(err)
		}
		sub, uid, mail := o.p.Derived("shelf", anna)
		var first, second map[string]any
		if id.Claims(&first) != nil || info.Claims(&second) != nil {
			t.Fatal("no claims")
		}
		for name, want := range map[string]any{"sub": sub, "uid": uid, "email": mail, "email_verified": true, "name": "Name of anna", "preferred_username": "login-anna"} {
			if first[name] != want || second[name] != want {
				t.Errorf("%s: %v and %v, not %v", name, first[name], second[name], want)
			}
		}
		if first["updated_at"] == nil || first["updated_at"] != second["updated_at"] || first["auth_time"] == nil || first["groups"] != nil {
			t.Error(first, second)
		}
		if _, err := f.idp.Verifier(&coreos.Config{ClientID: "photos"}).Verify(f.ctx, raw); err == nil {
			t.Error("the token of one app is one of another")
		}
	}
}

func TestOneWithoutANonceOrPKCEIsTaken(t *testing.T) {
	t.Parallel()
	o := build(t)
	f := o.foreign("shelf", home)
	tok, err := f.conf.Exchange(f.ctx, f.code(owner, oidc.Browser))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if id, err := f.idp.Verifier(&coreos.Config{ClientID: "shelf"}).Verify(f.ctx, raw); err != nil || id.Nonce != "" {
		t.Fatal(err)
	}
}

func TestWhatATokenIsRefusedFor(t *testing.T) {
	t.Parallel()
	o := build(t)
	f := o.foreign("shelf", home)
	verifier := oauth2.GenerateVerifier()
	good := oauth2.VerifierOption(verifier)
	ask := func() string { return f.code(owner, oidc.Opening, oauth2.S256ChallengeOption(verifier)) }

	code := ask()
	if _, err := f.conf.Exchange(f.ctx, code, oauth2.VerifierOption(oauth2.GenerateVerifier())); !refusedWith(err, "invalid_grant") {
		t.Error("a wrong verifier", err)
	}
	if _, err := f.conf.Exchange(f.ctx, code); !refusedWith(err, "invalid_grant") {
		t.Error("no verifier", err)
	}
	if _, err := f.conf.Exchange(f.ctx, f.code(owner, oidc.Opening), good); !refusedWith(err, "invalid_grant") {
		t.Error("a verifier for a question without a challenge", err)
	}
	wrong := f.conf
	wrong.ClientSecret = strings.Repeat("0", 64)
	if _, err := wrong.Exchange(f.ctx, code, good); !refusedWith(err, "invalid_client") {
		t.Error("a wrong secret", err)
	}
	wrong = f.conf
	wrong.RedirectURL = "https://photos.example.com" + back
	if _, err := wrong.Exchange(f.ctx, code, good); !refusedWith(err, "invalid_grant") {
		t.Error("another way back", err)
	}
	photos := o.foreign("photos", home)
	if _, err := photos.conf.Exchange(photos.ctx, code, good); !refusedWith(err, "invalid_grant") {
		t.Error("the code of another app", err)
	}
	if _, err := f.conf.Exchange(photos.ctx, code, good); !refusedWith(err, "invalid_client") {
		t.Error("the name and secret of another app", err)
	}
	tok, err := f.conf.Exchange(f.ctx, code, good)
	if err != nil {
		t.Fatal("a try that failed spent the code", err)
	}
	if _, err := photos.idp.UserInfo(photos.ctx, oauth2.StaticTokenSource(tok)); err == nil || !strings.HasPrefix(err.Error(), "401") {
		t.Error("the token of one app at the socket of another", err)
	}
	if _, err := f.conf.Exchange(f.ctx, code, good); !refusedWith(err, "invalid_grant") {
		t.Error("a code twice", err)
	}
	if _, err := f.idp.UserInfo(f.ctx, oauth2.StaticTokenSource(tok)); err == nil {
		t.Error("what a code gave lives on after somebody used it again")
	}
	late := ask()
	o.wait(time.Minute)
	if _, err := f.conf.Exchange(f.ctx, late, good); !refusedWith(err, "invalid_grant") {
		t.Error("a late code", err)
	}
	tok, err = f.conf.Exchange(f.ctx, ask(), good)
	if err != nil {
		t.Fatal(err)
	}
	o.wait(10 * time.Minute)
	if _, err := f.idp.UserInfo(f.ctx, oauth2.StaticTokenSource(tok)); err == nil {
		t.Error("a late token")
	}
}

func TestACodeIsSpentOnce(t *testing.T) {
	t.Parallel()
	o := build(t)
	f := o.foreign("shelf", home)
	code := f.code(owner, oidc.Opening)
	good := make(chan bool, 8)
	for range cap(good) {
		go func() {
			_, err := f.conf.Exchange(f.ctx, code)
			good <- err == nil
		}()
	}
	n := 0
	for range cap(good) {
		if <-good {
			n++
		}
	}
	if n != 1 {
		t.Error(n)
	}
}

func TestARightThatIsGone(t *testing.T) {
	t.Parallel()
	o := build(t)
	f := o.foreign("shelf", home)
	code, first := f.code(anna, oidc.Opening), f.code(anna, oidc.Opening)
	tok, err := f.conf.Exchange(f.ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	o.shut("shelf", "anna", errors.New("the database is busy"))
	if _, err := f.conf.Exchange(f.ctx, code); !refusedWith(err, "temporarily_unavailable") {
		t.Error(err)
	}
	o.shut("shelf", "anna", oidc.ErrClosed)
	if _, err := f.conf.Exchange(f.ctx, code); !refusedWith(err, "invalid_grant") {
		t.Error(err)
	}
	if _, err := f.idp.UserInfo(f.ctx, oauth2.StaticTokenSource(tok)); err == nil || !strings.HasPrefix(err.Error(), "401") {
		t.Error(err)
	}
	if _, err := o.answer("shelf", anna, oidc.Browser, f.conf.AuthCodeURL("")); !errors.Is(err, oidc.ErrClosed) {
		t.Error(err)
	}
	if f.subject(owner, oidc.Opening) == "" {
		t.Error("the right of one person is that of another")
	}
	o.shut("shelf", "anna", nil)
	if _, err := o.answer("shelf", oidc.Who{Person: "stranger", Session: "s2"}, oidc.Browser, f.conf.AuthCodeURL("")); !errors.Is(err, oidc.ErrNotJoined) {
		t.Error(err)
	}
}

func TestABrowserWithoutASessionIsNobody(t *testing.T) {
	t.Parallel()
	o := build(t)
	f := o.foreign("shelf", home)
	for _, w := range []oidc.Who{{}, {Person: "anna"}} {
		if _, err := o.answer("shelf", w, oidc.Browser, f.conf.AuthCodeURL("")); !errors.Is(err, oidc.ErrClosed) {
			t.Errorf("%+v: %v", w, err)
		}
	}
	if f.subject(oidc.Who{}, oidc.Opening) == "" {
		t.Error("Popcan itself gets no answer")
	}
}

func TestTheWayBackIsOneOfTheApp(t *testing.T) {
	t.Parallel()
	o := build(t)
	id, _ := o.p.Client("photos")
	ask := func(to, at string) (string, error) {
		q := url.Values{"response_type": {"code"}, "client_id": {id}, "scope": {"openid"}, "redirect_uri": {to}, "state": {"a&b=c"}}
		return o.p.Answer(t.Context(), "photos", owner, oidc.Asked{Query: q, At: at, From: oidc.Opening})
	}
	for to, want := range map[string]string{
		"https://photos.example.com" + back:        "https://photos.example.com" + back + "?",
		"https://Photos.example.com:443" + back:    "https://photos.example.com" + back + "?",
		home + back:                                home + back + "?",
		"https://photos.example.com/index?do=back": "https://photos.example.com/index?do=back&",
	} {
		if got, err := ask(to, home); err != nil || !strings.HasPrefix(got, want+"code=") || !strings.HasSuffix(got, "&state=a%26b%3Dc") {
			t.Error(to, got, err)
		}
	}
	for _, to := range []string{
		"", back, "http://192.168.1.21:8101" + back, "http://192.168.1.20:8102" + back, "https://192.168.1.20:8101" + back, "http://192.168.1.20" + back,
		"http://photos.example.com" + back, "https://photos.example.com.evil.example" + back, "https://photos.example.com@evil.example" + back,
		"https://evil.example\\@photos.example.com" + back, "https://evil.example#@photos.example.com" + back, "https://photos.example.com" + back + "/", "https://photos.example.com" + back + "?a=b",
		"https://photos.example.com/x/.." + back, "https://photos.example.com/%61uth/openid/callback", "https://photos.example.com" + back + "#x", "//photos.example.com" + back,
		"javascript://photos.example.com" + back, "https://photos.example.com" + back + "\r\nX: y", "https://photos.example.com\t" + back, "https:photos.example.com" + back,
	} {
		if got, err := ask(to, home); !errors.Is(err, oidc.ErrBack) {
			t.Error(to, got, err)
		}
	}
	if _, err := ask(home+back, ""); !errors.Is(err, oidc.ErrBack) {
		t.Error("nobody is at this address", err)
	}
	o.set("photos", func(p *oidc.Place) { p.Address = "" })
	if _, err := ask(home+back, home); err != nil {
		t.Error("where the browser is, is enough", err)
	}
	if _, err := ask(back, ""); !errors.Is(err, oidc.ErrBack) {
		t.Error(err)
	}
}

func TestWhatIsNoQuestion(t *testing.T) {
	t.Parallel()
	o := build(t)
	sum := oauth2.S256ChallengeFromVerifier(oauth2.GenerateVerifier())
	for what, change := range map[string]func(url.Values){
		"implicit":         func(q url.Values) { q.Set("response_type", "id_token") },
		"both":             func(q url.Values) { q.Set("response_type", "code token") },
		"another client":   func(q url.Values) { q.Set("client_id", "photos") },
		"two clients":      func(q url.Values) { q.Add("client_id", "photos") },
		"two ways back":    func(q url.Values) { q.Add("redirect_uri", "https://evil.example") },
		"no openid":        func(q url.Values) { q.Set("scope", "profile") },
		"plain":            func(q url.Values) { q.Set("code_challenge", sum); q.Set("code_challenge_method", "plain") },
		"plain by silence": func(q url.Values) { q.Set("code_challenge", sum) },
		"no challenge":     func(q url.Values) { q.Set("code_challenge_method", "S256") },
		"a short one":      func(q url.Values) { q.Set("code_challenge", "abc"); q.Set("code_challenge_method", "S256") },
		"a fragment":       func(q url.Values) { q.Set("response_mode", "fragment") },
		"a request":        func(q url.Values) { q.Set("request_uri", "https://evil.example") },
		"a long state":     func(q url.Values) { q.Set("state", strings.Repeat("x", 5000)) },
	} {
		q := url.Values{"response_type": {"code"}, "client_id": {"shelf"}, "scope": {"openid"}, "redirect_uri": {home + back}}
		change(q)
		if to, err := o.p.Answer(t.Context(), "shelf", owner, oidc.Asked{Query: q, At: home}); !errors.Is(err, oidc.ErrAsk) || to != "" {
			t.Error(what, to, err)
		}
	}
}

func TestWhileItIsOffOnlyTheArrangementIsAnswered(t *testing.T) {
	t.Parallel()
	o := build(t)
	f := o.foreign("shelf", home)
	before := f.code(owner, oidc.Opening)
	o.set("shelf", func(p *oidc.Place) { p.On = false })
	for _, from := range []oidc.From{oidc.Browser, oidc.Opening} {
		_, err := o.answer("shelf", owner, from, f.conf.AuthCodeURL(""))
		if x, ok := errors.AsType[*oidc.Refused](err); !errors.Is(err, oidc.ErrOff) || !ok || x.Form != "/login?autoLaunch=0" {
			t.Error(from, err)
		}
	}
	if _, err := f.conf.Exchange(f.ctx, before); !refusedWith(err, "invalid_grant") {
		t.Error("a code from before", err)
	}
	stranger := oidc.Who{Person: "stranger"}
	if want, _, _ := o.p.Derived("shelf", stranger); f.subject(stranger, oidc.Arrangement) != want || !o.join[len(o.join)-1] {
		t.Error("the arrangement is not answered", o.join)
	}
	if _, err := o.answer("mail", owner, oidc.Arrangement, f.conf.AuthCodeURL("")); !errors.Is(err, oidc.ErrOff) {
		t.Error("an app without such a sign-in", err)
	}
}

func TestEnd(t *testing.T) {
	t.Parallel()
	o := build(t)
	f, photos := o.foreign("shelf", home), o.foreign("photos", home)
	code, other := f.code(owner, oidc.Opening), photos.code(owner, oidc.Opening)
	tok, err := f.conf.Exchange(f.ctx, f.code(owner, oidc.Opening))
	if err != nil {
		t.Fatal(err)
	}
	o.p.End("shelf")
	if _, err := f.conf.Exchange(f.ctx, code); !refusedWith(err, "invalid_grant") {
		t.Error(err)
	}
	if _, err := f.idp.UserInfo(f.ctx, oauth2.StaticTokenSource(tok)); err == nil {
		t.Error("a token outlives the end")
	}
	if _, err := photos.conf.Exchange(photos.ctx, other); err != nil {
		t.Error("the end of one app is that of another", err)
	}
	if f.subject(owner, oidc.Opening) == "" {
		t.Error("nothing after the end")
	}
}

func TestTheCircle(t *testing.T) {
	t.Parallel()
	o := build(t)
	f := o.foreign("shelf", home)
	ask := func(w oidc.Who, from oidc.From) error {
		got, err := o.answer("shelf", w, from, f.conf.AuthCodeURL(""))
		if err == nil {
			_, err = f.conf.Exchange(f.ctx, got.Get("code"))
		}
		return err
	}
	circle := func(err error) bool {
		x, ok := errors.AsType[*oidc.Refused](err)
		return errors.Is(err, oidc.ErrCircle) && ok && x.Form != ""
	}
	for n, want := range []bool{false, false, true, false, false, true} {
		if err := ask(anna, oidc.Browser); circle(err) != want || !want && err != nil {
			t.Fatal(n, err)
		}
	}
	if err := errors.Join(ask(anna, oidc.Browser), ask(owner, oidc.Browser), ask(oidc.Who{Person: "anna", Session: "another"}, oidc.Browser)); err != nil {
		t.Error("another person or browser counts", err)
	}
	for range 5 {
		if err := errors.Join(ask(anna, oidc.Opening), ask(anna, oidc.Arrangement)); err != nil {
			t.Fatal("an opening from the panel counts", err)
		}
	}
	if err := ask(anna, oidc.Browser); err != nil {
		t.Error(err)
	}
	o.wait(time.Minute)
	if err := errors.Join(ask(anna, oidc.Browser), ask(anna, oidc.Browser)); err != nil {
		t.Error("a minute later", err)
	}
	o.wait(time.Minute)
	f.code(anna, oidc.Browser)
	f.code(anna, oidc.Browser)
	o.wait(time.Minute)
	f.code(anna, oidc.Browser)
	o.wait(5 * time.Second)
	if _, err := o.answer("shelf", anna, oidc.Browser, f.conf.AuthCodeURL("")); !circle(err) {
		t.Error("the app never came for the last code", err)
	}
	f.code(anna, oidc.Browser)
}

func TestNobodyFillsTheMemory(t *testing.T) {
	t.Parallel()
	o := build(t)
	f := o.foreign("shelf", home)
	first, other := f.code(owner, oidc.Opening), f.code(anna, oidc.Opening)
	for range 16 {
		o.wait(time.Millisecond)
		f.code(owner, oidc.Opening)
	}
	if _, err := f.conf.Exchange(f.ctx, first); !refusedWith(err, "invalid_grant") {
		t.Error(err)
	}
	if _, err := f.conf.Exchange(f.ctx, other); err != nil {
		t.Error("one person pushed out another", err)
	}
}

func TestDerived(t *testing.T) {
	t.Parallel()
	o := build(t)
	seen := map[string]string{}
	for _, app := range []string{"shelf", "photos"} {
		if id, secret := o.p.Client(app); id != app || len(secret) != 64 {
			t.Error(id, len(secret))
		} else if seen[secret] != "" {
			t.Error("two apps have one secret")
		} else {
			seen[secret] = app
		}
		for _, w := range []oidc.Who{owner, anna, {Person: "ben"}} {
			sub, uid, mail := o.p.Derived(app, w)
			if len(sub) != 32 || len(uid) != 18 || !strings.HasPrefix(uid, "p-") || len(mail) != 16+len("@people.example.com") || !strings.HasSuffix(mail, "@people.example.com") {
				t.Error(sub, uid, mail)
			}
			for _, x := range []string{sub, uid, mail, sub[:16], uid[2:], mail[:16]} {
				if of := app + "/" + w.Person; seen[x] != "" && seen[x] != of {
					t.Errorf("%s has what %s has", of, seen[x])
				} else {
					seen[x] = of
				}
			}
			if s, _, _ := o.p.Derived(app, oidc.Who{Person: w.Person, Session: "another"}); s != sub {
				t.Error("another session is another person")
			}
		}
	}
}

func TestTheKeyIsMadeOnceAndStays(t *testing.T) {
	t.Parallel()
	o := bare(t)
	list := func() string {
		res, err := o.at("shelf").Get(oidc.Issuer + "/keys")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != http.StatusOK || strings.Contains(string(b), `"d"`) {
			t.Fatal(res.StatusCode, err)
		}
		return string(b)
	}
	first := list()
	sub, _, _ := o.p.Derived("shelf", owner)
	_, secret := o.p.Client("shelf")
	o.open()
	again, _, _ := o.p.Derived("shelf", owner)
	if _, same := o.p.Client("shelf"); list() != first || sub == "" || again != sub || same != secret {
		t.Error("a restart changed it")
	}
}

func TestWithoutItsKeyNothingIsAnswered(t *testing.T) {
	t.Parallel()
	o := bare(t)
	if _, err := o.q.OIDCKeyPut(t.Context(), db.OIDCKeyPutParams{Key: []byte("x"), Salt: []byte("y"), Owner: "z"}); err != nil {
		t.Fatal(err)
	}
	id, secret := o.p.Client("shelf")
	sub, uid, mail := o.p.Derived("shelf", owner)
	if id+secret+sub+uid+mail != "" {
		t.Error("values without a key")
	}
	q := url.Values{"response_type": {"code"}, "client_id": {"shelf"}, "scope": {"openid"}, "redirect_uri": {home + back}}
	if to, err := o.p.Answer(t.Context(), "shelf", owner, oidc.Asked{Query: q, At: home}); err == nil || to != "" {
		t.Error("answered")
	}
}

func TestTheDocumentFollowsTheAddress(t *testing.T) {
	t.Parallel()
	o := build(t)
	get := func() (int, map[string]any) {
		res, err := o.at("shelf").Get(oidc.Issuer + "/.well-known/openid-configuration")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got := map[string]any{}
		if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, got
	}
	for _, at := range []string{home, "https://shelf.example.com"} {
		o.set("shelf", func(p *oidc.Place) { p.Address = at })
		if status, got := get(); status != http.StatusOK || got["issuer"] != oidc.Issuer || got["authorization_endpoint"] != at+"/.popcan/signin" || got["end_session_endpoint"] != at+"/.popcan/out" {
			t.Error(status, got)
		}
	}
	o.set("shelf", func(p *oidc.Place) { p.Address = "" })
	if status, _ := get(); status != http.StatusServiceUnavailable {
		t.Error(status)
	}
	o.mu.Lock()
	delete(o.places, "shelf")
	o.mu.Unlock()
	if status, _ := get(); status != http.StatusNotFound {
		t.Error(status)
	}
}

func TestRequestsOfAHostileApp(t *testing.T) {
	t.Parallel()
	o := build(t)
	c := o.at("shelf")
	f := o.foreign("shelf", home)
	id, secret := o.p.Client("shelf")
	send := func(kind, body string, head ...string) int {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, oidc.Issuer+"/token", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", kind)
		if len(head) == 2 {
			r.SetBasicAuth(head[0], head[1])
		}
		res, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Error("kept", body)
		}
		return res.StatusCode
	}
	const form = "application/x-www-form-urlencoded"
	code := f.code(owner, oidc.Opening)
	all := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {home + back}}.Encode()
	for what, x := range map[string]struct {
		got, want int
	}{
		"json":              {send("application/json", `{"grant_type":"authorization_code"}`, id, secret), 400},
		"too long":          {send(form, "a="+strings.Repeat("x", 20<<10), id, secret), 400},
		"no secret":         {send(form, all), 401},
		"two codes":         {send(form, all+"&code=x", id, secret), 400},
		"two secrets":       {send(form, all+"&client_secret=x", id, secret), 401},
		"another name":      {send(form, all+"&client_id=photos", id, secret), 401},
		"a refresh":         {send(form, "grant_type=refresh_token", id, secret), 400},
		"a made up code":    {send(form, "grant_type=authorization_code&code=x&redirect_uri="+url.QueryEscape(home+back), id, secret), 400},
		"and the right one": {send(form, all+"&client_id=shelf", id, secret), 200},
	} {
		if x.got != x.want {
			t.Error(what, x.got)
		}
	}
	for _, path := range []string{"/", "/authorize", "/token", "/.popcan/signin"} {
		res, err := c.Get(oidc.Issuer + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNotFound && res.StatusCode != http.StatusMethodNotAllowed {
			t.Error(path, res.StatusCode)
		}
	}
}

func closedAtOnce(t *testing.T, c net.Conn) bool {
	t.Helper()
	if err := c.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		return errors.Is(err, io.ErrClosedPipe)
	}
	_, err := c.Read(make([]byte, 1))
	return errors.Is(err, io.EOF)
}

func TestConnections(t *testing.T) {
	t.Parallel()
	o := build(t)
	take := func(app, service string) net.Conn {
		mine, theirs := net.Pipe()
		t.Cleanup(func() { _ = mine.Close() })
		o.p.Take(t.Context(), app, service, theirs)
		return mine
	}
	if !closedAtOnce(t, take("shelf", spec.WayStorage)) || !closedAtOnce(t, take("", spec.WaySignIn)) {
		t.Error("a connection of nobody is served")
	}
	var open []net.Conn
	for range 64 {
		open = append(open, take("shelf", spec.WaySignIn))
	}
	if closedAtOnce(t, open[0]) || !closedAtOnce(t, take("shelf", spec.WaySignIn)) {
		t.Error("one app has as many as it likes")
	}
	if closedAtOnce(t, take("photos", spec.WaySignIn)) {
		t.Error("one app takes the places of another")
	}
	if err := o.p.Close(); err != nil {
		t.Fatal(err)
	}
	if !closedAtOnce(t, take("photos", spec.WaySignIn)) {
		t.Error("served after the end")
	}
}

func FuzzAnswer(f *testing.F) {
	f.Add("response_type=code&client_id=shelf&scope=openid&redirect_uri="+url.QueryEscape(home+back)+"&state=x", home)
	f.Add("response_type=code&client_id=shelf&scope=openid&redirect_uri=https%3A%2F%2Fevil.example%5C%40192.168.1.20%3A8101%2Fauth%2Fopenid%2Fcallback", home)
	f.Fuzz(func(t *testing.T, query, asked string) {
		q, err := url.ParseQuery(query)
		if err != nil {
			return
		}
		for _, to := range []string{q.Get("redirect_uri"), asked} {
			if got, ok := oidc.WayBack(to, []string{home}, []string{back}); ok && got != home+back {
				t.Fatal(got)
			}
		}
		if ask, err := oidc.Read("shelf", q); err == nil && (q.Get("client_id") != "shelf" || len(slices.Concat(q["redirect_uri"])) > 1) {
			t.Fatal(ask)
		}
	})
}

func TestAKeyThatIsErasedIsUsedNoMore(t *testing.T) {
	t.Parallel()
	x := apitest.New(t)
	o := &office{t: t, q: x.Store.Q, places: map[string]oidc.Place{}, out: map[string]error{}}
	o.open()
	old, _, _ := o.p.Derived("shelf", owner)
	if _, err := x.Store.DB.ExecContext(t.Context(), "DELETE FROM oidc_keys"); err != nil {
		t.Fatal(err)
	}
	sub, _, _ := o.p.Derived("shelf", owner)
	_, secret := o.p.Client("shelf")
	o.open()
	again, _, _ := o.p.Derived("shelf", owner)
	if _, same := o.p.Client("shelf"); sub == "" || sub == old || again != sub || same != secret {
		t.Error("a restart after it cuts everybody off")
	}
}
