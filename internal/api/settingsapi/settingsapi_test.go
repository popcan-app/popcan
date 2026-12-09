package settingsapi_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/settingsapi"
	"github.com/popcan-app/popcan/internal/settings"
)

func TestSettingsAPI(t *testing.T) {
	e := apitest.New(t)
	st := settings.New(e.Store.Q, time.Now, append(slices.Clone(settings.Builtin), settings.Def{Key: "test.secret", Kind: settings.String, Secret: true, Owner: true}))
	settingsapi.Register(e.API, st)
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
	_, tok, _ := e.Auth.CreateAPIToken(context.Background(), "admin", []string{"settings.write", "settings.read"})
	e.Token = tok
	for _, key := range []string{"agent.consent", "agent.deviceControl", "test.secret", "agent.rules", "agent.askRisky", "sandbox.enabled"} {
		if c, _ := e.Do(http.MethodPut, "/api/v1/settings/"+key, `{"value":"false"}`); c != 403 {
			t.Fatalf("token changed %s: %d", key, c)
		}
		if c, _ := e.Do(http.MethodDelete, "/api/v1/settings/"+key, ""); c != 403 {
			t.Fatalf("token reset %s: %d", key, c)
		}
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/settings/link.news", `{"value":"false"}`); c != 204 {
		t.Fatalf("token put: %d", c)
	}
}
