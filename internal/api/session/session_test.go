package session_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/session"
)

func TestSession(t *testing.T) {
	e := apitest.New(t)
	session.Register(e.API, e.Auth)
	e.Start()
	if c, b := e.Do(http.MethodGet, "/api/v1/session", ""); c != 200 || !strings.Contains(b, `"hasOwner":false`) {
		t.Fatalf("state: %d %s", c, b)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/session/passkey/begin", ""); c != http.StatusPreconditionFailed {
		t.Fatalf("passkey without owner: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/session/setup", `{"token":"pcu_x","name":"","password":"correct horse battery"}`); c != http.StatusBadRequest {
		t.Fatalf("bad setup token: %d", c)
	}
	e.Owner()
	if c, b := e.Do(http.MethodGet, "/api/v1/session", ""); c != 200 || !strings.Contains(b, `"signedIn":true`) {
		t.Fatalf("signed in state: %d %s", c, b)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/session/password", `{"password":"wrong password here"}`); c != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", c)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/tokens", `{"name":"cli","scopes":["devices.read"]}`); c != 200 || !strings.Contains(b, `"token":"pc_`) {
		t.Fatalf("token: %d %s", c, b)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/session/passkey/begin", ""); c != http.StatusUnauthorized {
		t.Fatalf("passkey sign-in without passkeys: %d", c)
	}
}
