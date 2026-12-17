package googleaccounts

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
)

type phone struct {
	srv *deviceapitest.Server
	c   *deviceapi.Client
}

func (p *phone) Get(context.Context) (fleet.Device, error) {
	return fleet.Device{Connected: true, Ready: true, Features: p.srv.State().Features}, nil
}
func (p *phone) Do(_ context.Context, f func(*deviceapi.Client) error) error { return f(p.c) }
func (p *phone) Apart(ctx context.Context, f func(*deviceapi.Client) error) error {
	return p.Do(ctx, f)
}
func (p *phone) Touch() {}

type env struct {
	*testing.T
	p     *phone
	s     *Service
	now   time.Time
	allow error
}

func setup(t *testing.T) *env {
	t.Helper()
	st := deviceapitest.Default()
	st.Features = append(st.Features, deviceapi.FeatureServices, deviceapi.FeatureGoogleAccounts)
	st.Services.MicroG = true
	st.Services.Accounts = []string{"ann@example.com", "bob@example.com"}
	srv := deviceapitest.New(st)
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	e := &env{T: t, p: &phone{srv, c}, now: time.Unix(1_800_000_000, 0)}
	e.s = e.fresh()
	return e
}

func (e *env) fresh() *Service {
	return New(Options{Phone: e.p, Now: func() time.Time { return e.now }, Allowed: func(context.Context) error { return e.allow }})
}

func (e *env) displays() []int {
	var out []int
	for _, d := range e.p.srv.State().Displays {
		if d.ID != 0 {
			out = append(out, d.ID)
		}
	}
	return out
}

func (e *env) start() SignIn {
	e.Helper()
	in, err := e.s.Start(e.Context())
	if err != nil {
		e.Fatal(err)
	}
	return in
}

func TestSignIn(t *testing.T) {
	e := setup(t)
	in := e.start()
	if in.Display == 0 || !e.s.Private(in.Display) || !e.s.Open() || e.s.Private(0) || e.s.Private(in.Display+1) {
		t.Fatalf("%+v", in)
	}
	if again := e.start(); again != in || len(e.displays()) != 1 {
		t.Fatal("a second sign-in beside the first")
	}
	e.s.Check(t.Context())
	if e.s.Current() == nil {
		t.Fatal("closed while the owner types")
	}
	e.s.End(t.Context())
	if len(e.displays()) != 0 || e.s.Open() || e.s.Private(in.Display) {
		t.Fatal("left behind")
	}
}

func TestASignInDoesNotStay(t *testing.T) {
	for name, f := range map[string]func(e *env){
		"time is over":     func(e *env) { e.now = e.now.Add(signInFor) },
		"switched off":     func(e *env) { e.allow = agreements.ErrOff },
		"a new agreement":  func(e *env) { e.allow = agreements.ErrPending },
		"the server stops": func(e *env) { _ = e.s.Close() },
		"a new server":     func(e *env) { e.s = e.fresh() },
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			e.T = t
			e.start()
			f(e)
			e.s.Check(t.Context())
			if len(e.displays()) != 0 || e.s.Open() {
				t.Fatal("still open")
			}
		})
	}
}

func TestADisplayThatDoesNotCloseStaysPrivate(t *testing.T) {
	e := setup(t)
	in := e.start()
	real := e.p.srv.Handler("display.remove")
	e.p.srv.Handle("display.remove", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "timeout"} })
	e.s.End(t.Context())
	if !e.s.Private(in.Display) || !e.s.Open() {
		t.Fatal("open to others while it is on the phone")
	}
	e.p.srv.Handle("display.remove", real)
	e.s.Check(t.Context())
	if e.s.Open() || len(e.displays()) != 0 {
		t.Fatal("not tried again")
	}
}

func TestARestartedPhoneGivesTheNumberToAnother(t *testing.T) {
	e := setup(t)
	in := e.start()
	e.s.Event(deviceapi.Event{Name: deviceapi.EventServicesChanged})
	if !e.s.Private(in.Display) {
		t.Fatal("any event opens it")
	}
	e.s.Event(deviceapi.Event{Name: deviceapi.EventDeviceReady})
	if e.s.Private(in.Display) || e.s.Open() {
		t.Fatal("keeps a display of the phone before")
	}
}

func TestAFailedStartLeavesNothing(t *testing.T) {
	e := setup(t)
	e.p.srv.Update(func(s *deviceapitest.State) { s.Services.Push = "off" })
	if _, err := e.s.Start(t.Context()); deviceapi.Code(err) != "rejected" {
		t.Fatal(err)
	}
	if len(e.displays()) != 0 || e.s.Open() {
		t.Fatal("left a display")
	}
	e.allow = agreements.ErrPending
	if _, err := e.s.Start(t.Context()); !errors.Is(err, agreements.ErrPending) {
		t.Fatal(err)
	}
	if _, err := e.s.List(t.Context()); !errors.Is(err, agreements.ErrPending) {
		t.Fatal(err)
	}
	if _, err := e.s.Remove(t.Context(), "ann@example.com"); !errors.Is(err, agreements.ErrPending) {
		t.Fatal(err)
	}
}

func TestOnlyTheOwnerReachesTheAccounts(t *testing.T) {
	e := setup(t)
	a := apitest.New(t)
	Register(a.API, e.s)
	a.Start()
	owner := a.Owner()
	_, tok, err := a.Auth.CreateAPIToken(t.Context(), "Client", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/device/google-accounts"
	calls := []struct{ method, path, body string }{
		{http.MethodGet, path, ""},
		{http.MethodPost, path + "/remove", `{"email":"ann@example.com"}`},
		{http.MethodPost, path + "/sign-in", ""},
		{http.MethodDelete, path + "/sign-in", ""},
	}
	a.Token = tok
	for _, c := range calls {
		if code, b := a.Do(c.method, c.path, c.body); code != 403 || strings.Contains(b, "example.com") {
			t.Fatal(c, code, b)
		}
	}
	if len(e.p.srv.State().Services.Accounts) != 2 || slices.Contains(e.p.srv.Calls(), "accounts.google.list") {
		t.Fatal("a token reached the phone")
	}
	a.Token = owner
	for _, c := range calls {
		if code, b := a.Do(c.method, c.path, c.body); code != 200 && code != 204 {
			t.Fatal(c, code, b)
		}
	}
	if got := e.p.srv.State().Services.Accounts; !slices.Equal(got, []string{"bob@example.com"}) {
		t.Fatal(got)
	}
	if code, b := a.Do(http.MethodPost, path+"/remove", `{"email":"nobody@example.com"}`); code != 404 || strings.Contains(b, "nobody") {
		t.Fatal(code, b)
	}
	e.allow = agreements.ErrOff
	if code, _ := a.Do(http.MethodGet, path, ""); code != 409 {
		t.Fatal(code)
	}
}

func TestTheDisplayClosesWhateverIsInFront(t *testing.T) {
	e := setup(t)
	in := e.start()
	e.p.srv.Update(func(s *deviceapitest.State) {
		s.Tasks = append([]deviceapi.Task{{TaskID: 1, Display: in.Display, Package: "com.example.browser"}}, s.Tasks...)
	})
	e.s.End(t.Context())
	if len(e.displays()) != 0 {
		t.Fatal("the sign-in stays on the phone, open to everyone")
	}
}

func TestAnAppsOwnGoogleWindowIsNotClosed(t *testing.T) {
	e := setup(t)
	d, err := e.p.c.CreateDisplay(t.Context(), deviceapi.DisplaySpec{})
	if err != nil {
		t.Fatal(err)
	}
	e.p.srv.Update(func(s *deviceapitest.State) {
		s.Tasks = append(s.Tasks, deviceapi.Task{TaskID: 1, Display: d.ID, Package: deviceapi.PackageGoogleServices})
	})
	e.s.Check(t.Context())
	if !slices.Contains(e.displays(), d.ID) {
		t.Fatal("closed the display an agent works on")
	}
}

func TestTheDisplayIsPrivateWhileItIsMade(t *testing.T) {
	e := setup(t)
	old, err := e.p.c.CreateDisplay(t.Context(), deviceapi.DisplaySpec{})
	if err != nil {
		t.Fatal(err)
	}
	real := e.p.srv.Handler("display.create")
	seen := false
	e.p.srv.Handle("display.create", func(c *deviceapitest.Call) (any, error) {
		d, err := real(c)
		if x, ok := d.(deviceapi.Display); ok {
			seen = e.s.Private(x.ID) && e.s.Open() && !e.s.Private(old.ID) && !e.s.Private(0)
		}
		return d, err
	})
	e.start()
	if !seen {
		t.Fatal("somebody who guesses the number sees the sign-in")
	}
}

func TestANewAccountClosesTheSignIn(t *testing.T) {
	e := setup(t)
	e.start()
	e.s.Check(t.Context())
	if !e.s.Open() {
		t.Fatal("closed without an account")
	}
	e.p.srv.Update(func(s *deviceapitest.State) { s.Services.Accounts = append(s.Services.Accounts, "cat@example.com") })
	e.s.Check(t.Context())
	if e.s.Open() || len(e.displays()) != 0 {
		t.Fatal("stays open when nobody looks at the panel")
	}
}
