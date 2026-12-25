package settingsapi_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/settingsapi"
	"github.com/popcan-app/popcan/internal/settings"
)

func TestSettingsAPI(t *testing.T) {
	e := apitest.New(t)
	st := settings.New(e.Store.Q, time.Now, append(slices.Clone(settings.Builtin), settings.Def{Key: "test.secret", Kind: settings.String, Secret: true, Owner: true}))
	recent := true
	settingsapi.Register(e.API, st, func(context.Context) error {
		if !recent {
			return huma.NewError(http.StatusPreconditionRequired, "sign in again to continue")
		}
		return nil
	})
	e.Start()
	e.Owner()
	if err := st.Set(context.Background(), "test.secret", "sk-test-not-real"); err != nil {
		t.Fatal(err)
	}
	c, b := e.Do(http.MethodGet, "/api/v1/settings", "")
	if c != 200 || strings.Contains(b, "sk-test-not-real") {
		t.Fatalf("secret leaked or %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/nope", `{"value":"1"}`); c != 404 {
		t.Fatalf("unknown: %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/panel.shortcuts", `{"value":"maybe"}`); c != 422 {
		t.Fatalf("invalid: %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/panel.shortcuts", `{"value":"false"}`); c != 204 {
		t.Fatalf("put: %d", c)
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/settings", ""); strings.Count(b, `"changed":`) != 2 {
		t.Fatal("the settings do not say when they were set, or say it of a default")
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/settings/panel.shortcuts", ""); c != 204 {
		t.Fatalf("reset: %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/agent.consent", `{"value":"true"}`); c != 204 {
		t.Fatalf("owner consent: %d", c)
	}
	recent = false
	for _, tc := range []struct {
		method, key, value string
		want               int
	}{
		{http.MethodPut, "agents.work", "false", 204},
		{http.MethodPut, "agents.work", "true", 204},
		{http.MethodPut, "agents.spend", "limit", 428},
		{http.MethodPut, "agents.spend", "never", 204},
		{http.MethodDelete, "agents.spend", "", 204},
		{http.MethodPut, "agents.payLimit", "100", 428},
		{http.MethodDelete, "agents.payLimit", "", 428},
		{http.MethodDelete, "agents.payDayLimit", "", 428},
		{http.MethodPut, "agents.payCurrency", "USD", 428},
		{http.MethodPut, "npm.registry", "https://mirror.example", 428},
		{http.MethodPut, "npm.registry", "https://registry.npmjs.org", 204},
		{http.MethodPut, "npm.enabled", "true", 404},
		{http.MethodPut, "devices.image", "example/phone:1", 428},
		{http.MethodDelete, "devices.image", "", 428},
		{http.MethodPut, "docker.socket", "/run/other.sock", 428},
	} {
		if c, b := e.Do(tc.method, "/api/v1/settings/"+tc.key, `{"value":"`+tc.value+`"}`); c != tc.want {
			t.Errorf("%s %s %q: %d %s", tc.method, tc.key, tc.value, c, b)
		}
	}
	if st.Get(context.Background(), "agents.spend") != "ask" || st.Int(context.Background(), "agents.payLimit") != 20 {
		t.Fatal("changed without a recent sign-in")
	}
	recent = true
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/agents.spend", `{"value":"limit"}`); c != 204 {
		t.Fatal(c)
	}
	_, tok, _ := e.Auth.CreateAPIToken(context.Background(), "admin", []string{"settings.write", "settings.read"})
	e.Token = tok
	for _, key := range []string{"agent.consent", "agents.work", "agents.phone", "test.secret", "agent.rules", "agents.read", "agents.signIn", "agents.send", "agents.spend", "agents.delete", "agents.payLimit", "agents.payDayLimit", "agents.payCurrency", "npm.registry", "devices.image", "docker.socket", "stash.revealMinutes", "server.origin"} {
		if c, _ := e.Do(http.MethodPut, "/api/v1/settings/"+key, `{"value":"false"}`); c != 403 {
			t.Fatalf("token changed %s: %d", key, c)
		}
		if c, _ := e.Do(http.MethodDelete, "/api/v1/settings/"+key, ""); c != 403 {
			t.Fatalf("token reset %s: %d", key, c)
		}
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/limits.parallel", `{"value":"5"}`); c != 403 {
		t.Fatalf("token changed the jobs at once: %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/settings/limits.parallel", ""); c != 403 {
		t.Fatalf("token reset the jobs at once: %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/panel.shortcuts", `{"value":"false"}`); c != 204 {
		t.Fatalf("token put: %d", c)
	}
}
