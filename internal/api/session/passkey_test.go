package session_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/session"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestTheOwnerNamesAPasskey(t *testing.T) {
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	e.Owner()
	const at = "/api/v1/session/passkeys/key-1"
	if err := e.Store.Q.CreatePasskey(t.Context(), db.CreatePasskeyParams{ID: "key-1", Name: "Passkey", Credential: "{}", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if c, b := e.Do(http.MethodPatch, at, `{"name":" Work\nlaptop "}`); c != http.StatusNoContent {
		t.Fatalf("%d %s", c, b)
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/session/passkeys", ""); !strings.Contains(b, `"Work laptop"`) {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodPatch, at, `{"name":"  "}`); c != http.StatusUnprocessableEntity {
		t.Fatalf("no name: %d", c)
	}
	if c, _ := e.Do(http.MethodPatch, "/api/v1/session/passkeys/other", `{"name":"x"}`); c != http.StatusNotFound {
		t.Fatalf("no passkey: %d", c)
	}
	_, e.Token, _ = e.Auth.CreateAPIToken(t.Context(), "agent", []string{"*"})
	if c, _ := e.Do(http.MethodPatch, at, `{"name":"mine"}`); c != http.StatusForbidden {
		t.Fatalf("a token: %d", c)
	}
}

func TestTheStateSaysSinceWhenThePasswordIs(t *testing.T) {
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	e.Owner()
	if _, b := e.Do(http.MethodGet, "/api/v1/session", ""); !strings.Contains(b, `"passwordAt":`) {
		t.Fatal(b)
	}
	_, e.Token, _ = e.Auth.CreateAPIToken(t.Context(), "agent", []string{"*"})
	if _, b := e.Do(http.MethodGet, "/api/v1/session", ""); strings.Contains(b, "passwordAt") {
		t.Fatalf("a token is told: %s", b)
	}
}
