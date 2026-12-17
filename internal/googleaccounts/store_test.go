package googleaccounts

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

type storeEnv struct {
	*env
	off    error
	chosen int
}

func setupStore(t *testing.T) *storeEnv {
	t.Helper()
	st := deviceapitest.Default()
	st.Features = append(st.Features, deviceapi.FeatureServices, deviceapi.FeatureGoogleAccounts, deviceapi.FeatureStore)
	st.Services.MicroG, st.Services.Store = true, true
	st.Services.Accounts = []string{"ann@example.com", "bob@example.com"}
	srv := deviceapitest.New(st)
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	e := &storeEnv{env: &env{T: t, p: &phone{srv, c}, now: time.Unix(1_800_000_000, 0)}}
	e.s = New(Options{
		Phone: e.p, Now: func() time.Time { return e.now }, Allowed: func(context.Context) error { return e.allow }, Store: func(context.Context) error { return e.off }, Chosen: func() { e.chosen++ },
	})
	return e
}

func (e *storeEnv) choose(mode, account string) StoreAccess {
	e.Helper()
	a, err := e.s.Choose(e.Context(), mode, account)
	if err != nil {
		e.Fatal(err)
	}
	return a
}

func (e *storeEnv) access() StoreAccess {
	e.Helper()
	a, err := e.s.Access(e.Context())
	if err != nil {
		e.Fatal(err)
	}
	return a
}

func (e *storeEnv) act(action string) {
	e.p.srv.Update(func(s *deviceapitest.State) { s.Store.Action = action })
}

func TestWaysIntoTheStoreThatNeedNobody(t *testing.T) {
	e := setupStore(t)
	if a := e.access(); a.Mode != "none" || len(a.Accounts) != 2 {
		t.Fatalf("%+v", a)
	}
	if a := e.choose("anonymous", ""); a.Mode != "anonymous" || a.SignIn != nil || len(e.displays()) != 0 || e.chosen != 1 {
		t.Fatalf("%+v", a)
	}
	if a := e.choose("microg", ""); a.Mode != "anonymous" || a.Failed != "account_required" || len(e.displays()) != 0 {
		t.Fatalf("%+v", a)
	}
	if a := e.choose("microg", "bob@example.com"); a.Mode != "microg" || a.Account != "bob@example.com" || a.Failed != "" || len(e.displays()) != 0 {
		t.Fatalf("%+v", a)
	}
	if a := e.choose("none", ""); a.Mode != "none" {
		t.Fatalf("%+v", a)
	}
}

func TestTheStoresOwnSignIn(t *testing.T) {
	e := setupStore(t)
	e.act(deviceapi.StoreSignIn)
	a := e.choose("manual", "")
	if a.SignIn == nil || !e.s.Private(a.SignIn.Display) || !e.s.Open() || a.Mode != "none" {
		t.Fatalf("%+v", a)
	}
	for _, x := range e.p.srv.State().Tasks {
		if strings.HasPrefix(x.Top, deviceapi.PackageStore) && x.Display != a.SignIn.Display {
			t.Fatal("the page is on another display")
		}
	}
	if a = e.access(); a.SignIn == nil {
		t.Fatal("closed while the owner types")
	}
	e.p.srv.Update(func(s *deviceapitest.State) {
		s.Store.Mode, s.Store.Account, s.Store.SignIn = "manual", "ann@example.com", deviceapi.SignInDone
	})
	e.s.Check(t.Context())
	if a = e.access(); a.SignIn != nil || a.Mode != "manual" || a.Failed != "" || len(e.displays()) != 0 || e.chosen != 1 {
		t.Fatalf("%+v", a)
	}

	a = e.choose("manual", "")
	e.p.srv.Update(func(s *deviceapitest.State) {
		s.Store.SignIn, s.Store.Error = deviceapi.SignInFailed, "sign_in_failed"
	})
	if a = e.access(); a.SignIn != nil || a.Failed != "sign_in_failed" || len(e.displays()) != 0 {
		t.Fatalf("%+v", a)
	}
}

func TestMicroGAsksTheOwnerFirst(t *testing.T) {
	e := setupStore(t)
	e.act(deviceapi.StoreConsent)
	a := e.choose("microg", "ann@example.com")
	if a.SignIn == nil || !e.s.Private(a.SignIn.Display) {
		t.Fatalf("%+v", a)
	}
	e.now = e.now.Add(5 * time.Second)
	if a = e.access(); a.SignIn == nil {
		t.Fatal("closed before the owner answered")
	}
	gone := func(s *deviceapitest.State) {
		s.Tasks = slices.DeleteFunc(s.Tasks, func(t deviceapi.Task) bool { return t.Package == deviceapi.PackageGoogleServices })
	}
	e.p.srv.Update(func(s *deviceapitest.State) { gone(s); s.Store.Action = "" })
	if a = e.access(); a.Mode != "microg" || a.SignIn != nil || a.Account != "ann@example.com" || len(e.displays()) != 0 {
		t.Fatalf("%+v", a)
	}

	e.act(deviceapi.StoreConsent)
	e.choose("microg", "bob@example.com")
	for range maxAgain + 1 {
		e.p.srv.Update(gone)
		e.now = e.now.Add(5 * time.Second)
		a = e.access()
	}
	if a.SignIn != nil || a.Failed != "consent_required" || a.Account != "ann@example.com" || len(e.displays()) != 0 {
		t.Fatalf("%+v", a)
	}
}

func TestTheStoresPageDoesNotStay(t *testing.T) {
	for name, f := range map[string]func(e *storeEnv){
		"time is over":        func(e *storeEnv) { e.now = e.now.Add(signInFor) },
		"the store goes off":  func(e *storeEnv) { e.off = errors.New("off") },
		"another way":         func(e *storeEnv) { e.act(""); e.choose("anonymous", "") },
		"a Google sign-in":    func(e *storeEnv) { e.start(); e.s.End(e.Context()) },
		"the server stops":    func(e *storeEnv) { _ = e.s.Close() },
		"the owner closes it": func(e *storeEnv) { e.s.End(e.Context()) },
	} {
		t.Run(name, func(t *testing.T) {
			e := setupStore(t)
			e.T = t
			e.act(deviceapi.StoreSignIn)
			e.choose("manual", "")
			f(e)
			e.s.Check(t.Context())
			if len(e.displays()) != 0 || e.s.Open() {
				t.Fatal("still open")
			}
		})
	}
}

func TestGoogleGoingOffLeavesTheStoresOwnSignIn(t *testing.T) {
	e := setupStore(t)
	e.act(deviceapi.StoreSignIn)
	e.choose("manual", "")
	e.allow = errors.New("off")
	e.s.Check(t.Context())
	if e.s.Current() == nil {
		t.Fatal("the store does not need microG for it")
	}
	if _, err := e.s.Choose(t.Context(), "microg", ""); err == nil {
		t.Fatal("microG used while it is off")
	}
}

func TestOnlyTheOwnerChoosesTheStoresAccess(t *testing.T) {
	e := setupStore(t)
	a := apitest.New(t)
	Register(a.API, e.s)
	a.Start()
	owner := a.Owner()
	_, tok, err := a.Auth.CreateAPIToken(t.Context(), "Client", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/device/store-access"
	calls := []struct{ method, path, body string }{{http.MethodGet, path, ""}, {http.MethodPost, path, `{"mode":"anonymous"}`}, {http.MethodPost, path, `{"mode":"manual"}`}, {http.MethodDelete, path + "/sign-in", ""}}
	a.Token = tok
	for _, c := range calls {
		if code, b := a.Do(c.method, c.path, c.body); code != 403 || strings.Contains(b, "example.com") {
			t.Fatal(c, code, b)
		}
	}
	if slices.ContainsFunc(e.p.srv.Calls(), func(m string) bool { return strings.HasPrefix(m, "store.") }) {
		t.Fatal("a token reached the store")
	}
	a.Token = owner
	for _, c := range calls {
		if code, b := a.Do(c.method, c.path, c.body); code != 200 && code != 204 {
			t.Fatal(c, code, b)
		}
	}
	e.off = errors.New("off")
	if code, _ := a.Do(http.MethodPost, path, `{"mode":"anonymous"}`); code != 409 {
		t.Fatal(code)
	}
}
