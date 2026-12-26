package session_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/session"
	"github.com/popcan-app/popcan/internal/auth"
)

func TestDeadLinksAndRefusalsHaveCodes(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	old, err := e.Auth.NewSetupToken(t.Context(), auth.PurposeSetup, -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	check := func(token, purpose string) (int, string) {
		return e.Do(http.MethodPost, "/api/v1/session/setup/check", `{"token":"`+token+`","purpose":"`+purpose+`"}`)
	}
	if c, b := check(old, "setup"); c != http.StatusBadRequest || !strings.Contains(b, `"code":"link-expired"`) {
		t.Errorf("expired: %d %s", c, b)
	}
	if c, b := check("pcu_guess", "setup"); c != http.StatusBadRequest || strings.Contains(b, `"code"`) {
		t.Errorf("a guess: %d %s", c, b)
	}
	e.Owner()
	if c, b := check("pcu_guess", "setup"); c != http.StatusBadRequest || !strings.Contains(b, `"code":"link-used"`) {
		t.Errorf("a setup link after the setup: %d %s", c, b)
	}
	if c, b := check("pcu_guess", "recover"); c != http.StatusBadRequest || strings.Contains(b, `"code"`) {
		t.Errorf("a guessed recovery link: %d %s", c, b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/session/recover/code", `{"code":"aaaa-aaaa-aaaa"}`); c != http.StatusUnauthorized || !strings.Contains(b, `"code":"code-refused"`) {
		t.Errorf("code: %d %s", c, b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/session/passkey/finish", `{"ceremony":"gone","response":{}}`); c != http.StatusBadRequest || !strings.Contains(b, `"code":"passkey-expired"`) {
		t.Errorf("passkey: %d %s", c, b)
	}
	codes, err := e.Auth.NewRecoveryCodes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/session/recover/code", `{"code":"`+codes[0]+`"}`); c != http.StatusOK || !strings.Contains(b, `"expires":`) {
		t.Errorf("a good code: %d %s", c, b)
	}
	limited := 0
	for range 40 {
		c, b := e.Do(http.MethodPost, "/api/v1/session/password", `{"password":"wrong password here"}`)
		if c == http.StatusTooManyRequests {
			limited++
			if !strings.Contains(b, `"code":"limited"`) || !strings.Contains(b, `"retryAfter":`) {
				t.Fatalf("limited without a time: %s", b)
			}
		}
	}
	if limited == 0 {
		t.Error("never limited")
	}
}
