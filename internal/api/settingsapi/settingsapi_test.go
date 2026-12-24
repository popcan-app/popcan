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
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/link.news", `{"value":"maybe"}`); c != 422 {
		t.Fatalf("invalid: %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/link.news", `{"value":"false"}`); c != 204 {
		t.Fatalf("put: %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/settings/link.news", ""); c != 204 {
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
		{http.MethodPut, "approvals.auto", "false", 204},
		{http.MethodPut, "approvals.auto", "true", 204},
		{http.MethodPut, "approvals.pays", "true", 428},
		{http.MethodPut, "approvals.pays", "false", 204},
		{http.MethodDelete, "approvals.pays", "", 204},
		{http.MethodPut, "approvals.payLimit", "100", 428},
		{http.MethodDelete, "approvals.payLimit", "", 428},
		{http.MethodDelete, "approvals.payDayLimit", "", 428},
		{http.MethodPut, "approvals.payCurrency", "USD", 428},
		{http.MethodPut, "npm.registry", "https://mirror.example", 428},
		{http.MethodPut, "npm.registry", "https://registry.npmjs.org", 204},
		{http.MethodPut, "npm.enabled", "true", 404},
		{http.MethodPut, "devices.image", "example/phone:1", 428},
		{http.MethodDelete, "devices.image", "", 428},
		{http.MethodPut, "docker.socket", "/run/other.sock", 428},
		{http.MethodPut, "sandbox.image", "example/box:1", 428},
	} {
		if c, b := e.Do(tc.method, "/api/v1/settings/"+tc.key, `{"value":"`+tc.value+`"}`); c != tc.want {
			t.Errorf("%s %s %q: %d %s", tc.method, tc.key, tc.value, c, b)
		}
	}
	if st.Bool(context.Background(), "approvals.pays") || st.Int(context.Background(), "approvals.payLimit") != 0 {
		t.Fatal("changed without a recent sign-in")
	}
	recent = true
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/approvals.pays", `{"value":"true"}`); c != 204 {
		t.Fatal(c)
	}
	_, tok, _ := e.Auth.CreateAPIToken(context.Background(), "admin", []string{"settings.write", "settings.read"})
	e.Token = tok
	for _, key := range []string{"agent.consent", "agent.deviceControl", "test.secret", "agent.rules", "agent.blockRisky", "approvals.auto", "approvals.pays", "approvals.payLimit", "approvals.payDayLimit", "approvals.payCurrency", "sandbox.enabled", "npm.registry", "devices.image", "docker.socket", "stash.revealMinutes", "server.origin"} {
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
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/link.news", `{"value":"false"}`); c != 204 {
		t.Fatalf("token put: %d", c)
	}
}
