package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

func servicesEnv(t *testing.T) *signInEnv {
	t.Helper()
	e := newSignInEnv(t)
	e.dev.Update(func(s *deviceapitest.State) {
		for _, p := range deviceapi.BundledPackages {
			s.Packages = append(s.Packages, deviceapi.Package{Package: p, System: true, Enabled: true})
			s.Apps = append(s.Apps, deviceapi.App{Package: p, Label: p, Activity: ".Main", System: true})
		}
		s.Features = append(s.Features, deviceapi.FeatureServices, deviceapi.FeatureGoogleAccounts)
	})
	if err := e.a.Fleet.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.until("the phone has the services", func() bool {
		d, err := e.a.Fleet.Get(t.Context())
		return err == nil && d.Ready && slices.Contains(d.Features, deviceapi.FeatureServices)
	})
	e.dev = e.a.fakePhone.Device(fleet.PhoneID)
	return e
}

func (e *signInEnv) ask(token, method, path, body string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequestWithContext(e.t.Context(), method, e.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b := make([]byte, 64<<10)
	n, _ := res.Body.Read(b)
	return res.StatusCode, string(b[:n])
}

func (e *signInEnv) agree(choices string) {
	e.t.Helper()
	if c, b := e.ask(e.owner, http.MethodPost, "/api/v1/agreements", `{"choices":[`+choices+`]}`); c != 200 {
		e.t.Fatal(c, b)
	}
	e.a.Services.Scan(e.t.Context())
}

func TestNobodyButTheOwnerTurnsTheServicesOn(t *testing.T) {
	e := servicesEnv(t)
	ctx := t.Context()
	for _, tool := range e.a.Agents.Box.List(toolbox.Caller{Kind: "agent", Can: func(string) bool { return true }}) {
		for _, w := range []string{"agreement", "google", "microg", "services"} {
			if strings.Contains(tool.Name, w) {
				t.Errorf("a tool of agents is called %s", tool.Name)
			}
		}
	}
	_, tok, err := e.a.Auth.CreateAPIToken(ctx, "Everything", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{
		{"POST", "/api/v1/agreements", `{"choices":[{"service":"microg","on":true,"version":1}]}`},
		{"POST", "/api/v1/device/google-accounts/sign-in", ""},
		{"POST", "/api/v1/device/apps/com.google.android.gms/launch", `{"display":0}`},
		{"POST", "/api/v1/device/apps/app.popcan.store/launch", `{"display":0}`},
		{"POST", "/api/v1/device/apps/com.google.android.gms/clear-data", ""},
	} {
		if code, b := e.ask(tok, c[0], c[1], c[2]); code != 403 {
			t.Errorf("%s %s: %d %s", c[0], c[1], code, b)
		}
	}
	w, _ := e.a.Works.Begin(work.KindChat, "agent:builtin", "chat", 0)
	wctx := work.With(ctx, w)
	dev := e.a.Agents.Devices.(agentDevices)
	for _, pkg := range []string{"com.google.android.gms", "com.android.vending", "app.popcan.store", "com.google.android.gms@10"} {
		base, _, _ := strings.Cut(pkg, "@")
		for name, err := range map[string]error{
			"launch": dev.LaunchApp(wctx, 0, base, 0),
			"open":   dev.Open(wctx, 0, agenttools.Open{Package: base}),
			"stop":   dev.StopApp(wctx, base, 0),
			"freeze": dev.FreezeApp(wctx, base, 0, true),
		} {
			if !errors.Is(err, agenttools.ErrDenied) {
				t.Errorf("%s %s: %v", name, pkg, err)
			}
		}
	}
	if _, err := dev.Shell(wctx, agenttools.Command{ID: "pm.clear", Args: []string{"com.google.android.gms"}}); !errors.Is(err, agenttools.ErrDenied) {
		t.Error("pm clear:", err)
	}
	if _, err := (liveData{dev}).Databases(wctx, "com.google.android.gms", 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Error("tokens of microG:", err)
	}
	if err := e.a.Agreements.Allowed(ctx, agreements.Store); !errors.Is(err, agreements.ErrPending) {
		t.Fatal(err)
	}
	if st := e.dev.State().Services; st.MicroG || st.Store {
		t.Fatal("switched on")
	}
	if code, b := e.ask(e.owner, http.MethodGet, "/api/v1/apps/store", ""); code != 200 || !strings.Contains(b, `"reason":"`+string(catalogue.ReasonOff)+`"`) {
		t.Fatal(code, b)
	}
	e.agree(`{"service":"microg","on":true,"version":1},{"service":"store","on":true,"version":1}`)
	if st := e.dev.State().Services; !st.MicroG || !st.Store {
		t.Fatalf("%+v", st)
	}
	if err := dev.LaunchApp(wctx, 0, "app.popcan.store", 0); err != nil {
		t.Fatal("an agreed store:", err)
	}
	if err := dev.LaunchApp(wctx, 0, "com.google.android.gms", 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatal("microG is the owner's alone:", err)
	}
}

type pagesOf struct {
	agenttools.WebContent
	list []agenttools.WebPage
}

func (p pagesOf) Pages(context.Context, *int) ([]agenttools.WebPage, error) {
	return slices.Clone(p.list), nil
}

func (p pagesOf) Page(context.Context, int, agenttools.PageOptions) (agenttools.Page, error) {
	return agenttools.Page{}, nil
}

func (p pagesOf) Navigate(context.Context, int, string, string) (agenttools.Navigation, error) {
	return agenttools.Navigation{}, nil
}

func TestTheOwnersGoogleSignInIsTheirsAlone(t *testing.T) {
	e := servicesEnv(t)
	ctx := t.Context()
	e.agree(`{"service":"microg","on":true,"version":1},{"service":"store","on":false}`)
	in, err := e.a.GoogleAccounts.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.Itoa(in.Display)
	_, tok, _ := e.a.Auth.CreateAPIToken(ctx, "Everything", []string{"*"})
	calls := [][3]string{
		{"GET", "/api/v1/device/displays/" + id + "/screenshot", ""},
		{"GET", "/api/v1/device/displays/" + id + "/stream", ""},
		{"GET", "/api/v1/device/displays/" + id + "/video", ""},
		{"POST", "/api/v1/device/displays/" + id + "/tap", `{"x":1,"y":1}`},
		{"DELETE", "/api/v1/device/displays/" + id, ""},
		{"GET", "/api/v1/device/ui", ""},
		{"GET", "/api/v1/device/ui?display=" + id, ""},
		{"POST", "/api/v1/device/ui/find", `{"selector":{"class":"android.widget.EditText"}}`},
		{"POST", "/api/v1/device/ui/act", `{"class":"android.widget.EditText","action":"setText","value":"x"}`},
		{"POST", "/api/v1/device/text", `{"text":"x"}`},
		{"POST", "/api/v1/device/apps/com.example.notes/launch", `{"display":` + id + `}`},
	}
	for _, c := range calls {
		if code, b := e.ask(tok, c[0], c[1], c[2]); code != 409 || !strings.Contains(b, "signing in") {
			t.Errorf("%s %s: %d %s", c[0], c[1], code, b)
		}
	}
	if code, _ := e.ask(e.owner, "POST", "/api/v1/device/displays/"+id+"/tap", `{"x":1,"y":1}`); code >= 300 {
		t.Error("the owner cannot type:", code)
	}

	e.a.syncSlots(ctx)
	w, _ := e.a.Works.Begin(work.KindRun, "owner:", "run", 0)
	wctx := work.With(ctx, w)
	dev := e.a.Agents.Devices.(agentDevices)
	_, shot := dev.Screenshot(wctx, in.Display)
	_, tree := dev.UITree(wctx, in.Display)
	_, page := e.a.Agents.WebContent.Page(wctx, in.Display, agenttools.PageOptions{})
	_, pages := e.a.Agents.WebContent.Pages(wctx, &in.Display)
	for name, err := range map[string]error{
		"screenshot": shot, "tree": tree, "page": page, "pages": pages,
		"tap":    dev.Tap(wctx, in.Display, 1, 1),
		"launch": dev.LaunchApp(wctx, in.Display, "com.example.shop", 0),
		"text":   dev.Text(wctx, 0, "x"),
	} {
		if !errors.Is(err, agenttools.ErrUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if st, err := dev.Status(wctx); err != nil || slices.ContainsFunc(st.Displays, func(d agenttools.Display) bool { return d.ID == in.Display }) {
		t.Errorf("%+v %v", st.Displays, err)
	}
	if _, err := dev.Screenshot(wctx, 0); err != nil {
		t.Error("other work stops:", err)
	}
	main := 0
	inner := pagesOf{WebContent: agenttools.WebContentOr(nil), list: []agenttools.WebPage{
		{ID: "webview_devtools_remote_7/S1", Package: "com.google.android.gms", Display: &in.Display, URL: "https://accounts.google.com/"},
		{ID: "webview_devtools_remote_7/S2", URL: "https://accounts.google.com/"},
		{ID: "chrome_devtools_remote/A1", Display: &main, URL: "https://shop.example.com/"},
	}}
	web := leasedWeb{inner: inner, dev: dev}
	ps, err := web.Pages(wctx, nil)
	if err != nil || len(ps) != 1 || ps[0].ID != "chrome_devtools_remote/A1" {
		t.Errorf("pages: %+v %v", ps, err)
	}
	for _, id := range []string{"webview_devtools_remote_7/S1", "webview_devtools_remote_7/S2", "webview_devtools_remote_7/S3"} {
		if _, err := web.Page(wctx, 0, agenttools.PageOptions{Page: id, Format: "forms"}); !errors.Is(err, agenttools.ErrUnavailable) {
			t.Errorf("page %s by its id: %v", id, err)
		}
		if _, err := web.Navigate(wctx, 0, id, "https://shop.example.com/"); !errors.Is(err, agenttools.ErrUnavailable) {
			t.Errorf("navigate %s by its id: %v", id, err)
		}
	}
	if _, err := web.Page(wctx, 0, agenttools.PageOptions{Page: "chrome_devtools_remote/A1"}); err != nil {
		t.Error("another page:", err)
	}
	e.a.GoogleAccounts.End(ctx)
	if code, b := e.ask(tok, "GET", "/api/v1/device/ui", ""); code != 200 {
		t.Error("after it:", code, b)
	}
	if err := dev.Text(wctx, 0, "x"); err != nil {
		t.Error(err)
	}
}

func TestTheServicesComeBackWhenThePhoneLosesThem(t *testing.T) {
	e := servicesEnv(t)
	e.a.syncSlots(t.Context())
	e.agree(`{"service":"microg","on":true,"version":1},{"service":"store","on":false}`)
	e.dev.Update(func(s *deviceapitest.State) { s.Services.MicroG = false })
	e.until("the bridge tells the keeper", func() bool {
		e.dev.Emit(deviceapi.EventServicesChanged, deviceapi.ServicesState{})
		return e.dev.State().Services.MicroG
	})
}
