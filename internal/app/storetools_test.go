package app

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const (
	newsApp  = "com.example.news"
	newsCert = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func storeEnv(t *testing.T) *signInEnv {
	t.Helper()
	e := servicesEnv(t)
	e.dev.Update(func(s *deviceapitest.State) {
		s.Features = append(s.Features, deviceapi.FeatureStore)
		s.Store.Mode = deviceapi.StoreAnonymous
		for _, p := range []string{newsApp, "com.example.paid", "com.android.vending"} {
			s.Store.Apps = append(s.Store.Apps, deviceapitest.StoreOffer(p, "Daily News", 7, newsCert))
		}
		s.Store.Apps[1]["free"], s.Store.Apps[1]["price"] = false, "4.99 EUR"
	})
	if err := e.a.Fleet.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.until("the phone has the store", func() bool {
		d, err := e.a.Fleet.Get(t.Context())
		return err == nil && d.Ready && slices.Contains(d.Features, deviceapi.FeatureStore)
	})
	e.dev = e.a.fakePhone.Device(fleet.PhoneID)
	e.agree(`{"service":"microg","on":true,"version":1},{"service":"store","on":true,"version":1}`)
	e.until("Google Play answers", func() bool { return e.a.storeReady(t.Context()) == "" })
	return e
}

func (e *signInEnv) fullToken(scopes ...string) string {
	e.t.Helper()
	_, tok, err := e.a.Auth.CreateAPIToken(e.t.Context(), "Laptop", scopes)
	if err != nil {
		e.t.Fatal(err)
	}
	return tok
}

func (e *signInEnv) asked() []deviceapitest.StoreInstall { return e.dev.State().Store.Installs }

func TestAnAgentInstallsFromTheStoreInSightOfTheOwner(t *testing.T) {
	e := storeEnv(t)
	ctx := t.Context()
	s := e.mcp(e.fullToken("*"))
	res, found := e.call(s, "store_search", map[string]any{"query": "news", "source": "play"})
	apps, _ := found["apps"].([]any)
	if res.IsError || len(apps) == 0 || apps[0].(map[string]any)["package"] != newsApp {
		t.Fatalf("%v", found)
	}
	args := map[string]any{"source": "play", "id": newsApp}
	if res, d := e.call(s, "store_details", args); res.IsError || d["state"] != "new" || d["installable"] != true {
		t.Fatalf("%v", d)
	}
	if res, j := e.call(s, "store_install", args); res.IsError || j["status"] != "done" {
		t.Fatalf("%v", j)
	}
	in := e.asked()
	if len(in) != 1 || in[0].Grant == nil || *in[0].Grant || !slices.Equal(in[0].Users, []int{0}) {
		t.Fatalf("the app got permissions or went elsewhere: %+v", in)
	}
	items, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(items, func(it inbox.InboxItem) bool {
		return strings.Contains(it.Title, "Daily News") && strings.Contains(it.Body, newsApp) && strings.Contains(it.Body, "Google Play") && strings.Contains(it.Body, "no permissions")
	}) {
		t.Fatalf("the owner was not told: %+v", items)
	}
	log, _, err := e.a.History.List(ctx, newsApp, "", 20)
	if err != nil || !slices.ContainsFunc(log, func(h apphistory.AppEvent) bool {
		return h.Action == apphistory.Installed && h.Kind == apphistory.KindClient
	}) {
		t.Fatalf("%+v %v", log, err)
	}
	if res, j := e.call(s, "store_install", args); res.IsError || j["status"] != "done" || len(e.asked()) != 1 {
		t.Fatalf("installed twice: %v", j)
	}

	e.dev.Update(func(s *deviceapitest.State) { s.Store.Apps[0]["versionCode"] = int64(8) })
	e.a.Play.Reset()
	if res, j := e.call(s, "store_install", args); res.IsError || j["status"] != "done" {
		t.Fatalf("%v", j)
	}
	if in = e.asked(); len(in) != 2 && in[len(in)-1].VersionCode != 8 || in[len(in)-1].Grant == nil || *in[len(in)-1].Grant {
		t.Fatalf("an update gave what the owner did not: %+v", in)
	}
}

func TestWhatNoAgentInstalls(t *testing.T) {
	e := storeEnv(t)
	ctx := t.Context()
	full := e.mcp(e.fullToken("*"))
	refused := func(what string, args map[string]any) {
		t.Helper()
		if res, v := e.call(full, "store_install", args); !res.IsError {
			t.Errorf("%s: %v", what, v)
		}
		if n := len(e.asked()); n != 0 {
			t.Errorf("%s reached the phone", what)
		}
	}
	refused("a paid app", map[string]any{"source": "play", "id": "com.example.paid"})
	refused("the Play stand-in", map[string]any{"source": "play", "id": "com.android.vending"})
	refused("an address", map[string]any{"source": "https://evil.example.com", "id": newsApp})
	if err := e.a.Apps.Set(ctx, newsApp, apppolicy.Rules{asks.Open: asks.Never}); err != nil {
		t.Fatal(err)
	}
	refused("an app of the rule never", map[string]any{"source": "play", "id": newsApp})
	if err := e.a.Apps.Set(ctx, newsApp, apppolicy.Rules{}); err != nil {
		t.Fatal(err)
	}

	reader := e.mcp(e.fullToken("mcp.use", "devices.read"))
	if names := toolNames(t, reader); slices.Contains(names, "store_install") || !slices.Contains(names, "store_search") {
		t.Errorf("a reader sees %v", names)
	}
	_, out := e.call(reader, "store_updates", map[string]any{"install": []string{newsApp}})
	if !strings.Contains(out["text"].(string), "devices.write") {
		t.Errorf("a reader starts updates: %v", out)
	}
	_, lite := e.lite("Phone helper", "*")
	if names := toolNames(t, e.mcp(lite)); slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "store_") }) {
		t.Errorf("a lite token sees %v", names)
	}
	for _, c := range []toolbox.Caller{{Lite: true}, {Kind: "agent", Client: "Phone helper"}} {
		if _, err := (agentStore{e.a}).Install(ctx, c, "play", newsApp); !errors.Is(err, agenttools.ErrDenied) {
			t.Errorf("%+v: %v", c, err)
		}
	}

	for i := range agentInstalls {
		id := fmt.Sprintf("job_%d", i)
		if _, err := e.a.Store.Q.AppJobAdd(ctx, db.AppJobAddParams{ID: id, App: "com.example." + id, Kind: "install", Source: "play", Permissions: "[]", Signers: "[]", Users: "[]", Held: 1, KindBy: "agent", CreatedAt: time.Now().Unix()}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.a.Store.Q.AppJobCancel(ctx, db.AppJobCancelParams{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	refused("one more app than a day allows", map[string]any{"source": "play", "id": newsApp})
	if code, b := e.ask(e.owner, http.MethodPost, "/api/v1/apps/store/play/install", `{"id":"`+newsApp+`"}`); code != http.StatusOK {
		t.Fatalf("the limit of agents holds the owner: %d %s", code, b)
	}
	e.until("the owner's install", func() bool { return len(e.asked()) == 1 })
}

func TestNobodyButTheOwnerChoosesHowTheStoreAsksGoogle(t *testing.T) {
	e := storeEnv(t)
	tok := e.fullToken("*")
	for _, c := range [][3]string{
		{"GET", "/api/v1/device/store-access", ""},
		{"POST", "/api/v1/device/store-access", `{"mode":"anonymous"}`},
		{"POST", "/api/v1/device/store-access", `{"mode":"microg","account":"owner@gmail.com"}`},
		{"DELETE", "/api/v1/device/store-access/sign-in", ""},
	} {
		if code, b := e.ask(tok, c[0], c[1], c[2]); code != http.StatusForbidden && code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: %d %s", c[0], c[1], code, b)
		}
	}
	if code, b := e.ask(e.owner, http.MethodGet, "/api/v1/device/store-access", ""); code != http.StatusOK || !strings.Contains(b, `"mode":"anonymous"`) {
		t.Fatal(code, b)
	}
}
