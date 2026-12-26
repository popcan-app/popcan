package session_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/session"
	"github.com/popcan-app/popcan/internal/auth"
)

func TestATokenLastsAsLongAsItIsUsed(t *testing.T) {
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	e.Owner()
	make := func(body string) (int, session.CreatedTokenOut) {
		var o session.CreatedTokenOut
		c, b := e.Do(http.MethodPost, "/api/v1/tokens", body)
		_ = json.Unmarshal([]byte(b), &o)
		return c, o
	}
	ends := func(id string) (at int64) {
		if err := e.Store.DB.QueryRowContext(t.Context(), "SELECT expires_at FROM api_tokens WHERE id = ?", id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	const day = 24 * 60 * 60
	for body, moves := range map[string]bool{
		`{"name":"Claude","scopes":["mcp.use"],"days":30,"whileUsed":true}`: true,
		`{"name":"Script","scopes":["mcp.use"],"days":30}`:                  false,
	} {
		c, o := make(body)
		if c != http.StatusOK {
			t.Fatal(c)
		}
		if _, err := e.Store.DB.ExecContext(t.Context(), "UPDATE api_tokens SET expires_at = expires_at - ? WHERE id = ?", 29*day, o.ID); err != nil {
			t.Fatal(err)
		}
		before := ends(o.ID)
		if _, err := e.Auth.Authenticate(t.Context(), o.Token); err != nil {
			t.Fatal(err)
		}
		if got := ends(o.ID) >= before+28*day; got != moves {
			t.Errorf("%s: moved %v", body, got)
		}
		if err := e.Auth.SetMode(t.Context(), o.ID, auth.ModeDev); err != nil {
			t.Fatal(err)
		}
		_, _ = e.Store.DB.ExecContext(t.Context(), "UPDATE api_tokens SET expires_at = ? WHERE id = ?", before, o.ID)
		if _, err := e.Auth.Authenticate(t.Context(), o.Token); err != nil || ends(o.ID) != before {
			t.Errorf("a token with developer tools goes on: %v", err)
		}
	}
	if c, _ := make(`{"name":"x","scopes":["mcp.use"],"days":30,"mode":"dev","whileUsed":true}`); c != http.StatusUnprocessableEntity {
		t.Errorf("a developer token: %d", c)
	}
	var left int
	_ = e.Store.DB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM api_tokens WHERE name = 'x' AND revoked_at IS NULL").Scan(&left)
	if left != 0 {
		t.Error("the refused token works")
	}
}

func TestATokenGetsOnlyRightsThatExist(t *testing.T) {
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	e.Owner()
	for scope, want := range map[string]int{
		"*": http.StatusOK, "mail.read": http.StatusOK, "mail.*": http.StatusOK,
		"no.such.scope": http.StatusUnprocessableEntity, "mail.raed": http.StatusUnprocessableEntity, "nothing.*": http.StatusUnprocessableEntity,
		"mai*": http.StatusUnprocessableEntity, ".*": http.StatusUnprocessableEntity, "": http.StatusUnprocessableEntity, "mail": http.StatusUnprocessableEntity,
	} {
		body, _ := json.Marshal(map[string]any{"name": "Script", "scopes": []string{"mcp.use", scope}})
		if c, _ := e.Do(http.MethodPost, "/api/v1/tokens", string(body)); c != want {
			t.Errorf("%q: %d", scope, c)
		}
	}
}
