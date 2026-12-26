package session_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/session"
	"github.com/popcan-app/popcan/internal/store"
)

func ageSessions(t *testing.T, st *store.Store) {
	t.Helper()
	if _, err := st.DB.ExecContext(t.Context(), `UPDATE sessions SET created_at = created_at - ?`, int64(time.Hour/time.Second)); err != nil {
		t.Fatal(err)
	}
}

func TestNewWaysInNeedARecentSignIn(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	e.Owner()
	asks := map[string]string{
		"/api/v1/session/passkeys/begin": `{"name":"laptop"}`,
		"/api/v1/tokens":                 `{"name":"cli","scopes":["devices.read"]}`,
	}
	for path, body := range asks {
		if c, b := e.Do(http.MethodPost, path, body); c == http.StatusPreconditionRequired {
			t.Errorf("%s after a sign-in: %d %s", path, c, b)
		}
	}
	ageSessions(t, e.Store)
	for path, body := range asks {
		if c, b := e.Do(http.MethodPost, path, body); c != http.StatusPreconditionRequired {
			t.Errorf("%s an hour later: %d %s", path, c, b)
		}
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/session/passkeys/finish", `{"ceremony":"none","response":{}}`); c == http.StatusPreconditionRequired {
		t.Error("a ceremony that was begun in time cannot be finished")
	}
}

func TestAPasswordChangeEndsTheOtherSessions(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	own := e.Owner()
	other, err := e.Auth.Login(t.Context(), "visitor", apitest.Password, "")
	if err != nil {
		t.Fatal(err)
	}
	change := func(current string) int {
		c, _ := e.Do(http.MethodPut, "/api/v1/session/password", `{"current":"`+current+`","next":"another long password"}`)
		return c
	}
	if c := change("not the password"); c != http.StatusUnauthorized {
		t.Fatalf("a wrong password: %d", c)
	}
	if _, err := e.Auth.Authenticate(t.Context(), other); err != nil {
		t.Fatalf("a refused change ended a session: %v", err)
	}
	if c := change(apitest.Password); c >= 300 {
		t.Fatalf("change: %d", c)
	}
	if _, err := e.Auth.Authenticate(t.Context(), other); err == nil {
		t.Error("the other session still works")
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/session", ""); c != http.StatusOK || !strings.Contains(b, `"signedIn":true`) || e.Token != own {
		t.Errorf("the owner's own session: %d %s", c, b)
	}
}
