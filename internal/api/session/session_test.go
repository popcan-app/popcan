package session_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/session"
)

func TestSession(t *testing.T) {
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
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

func TestOnlyTheOwnerMarksTokens(t *testing.T) {
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	e.Owner()
	_, b := e.Do(http.MethodPost, "/api/v1/tokens", `{"name":"cron","scopes":["*"],"autonomous":true}`)
	var made struct{ ID, Token string }
	if err := json.Unmarshal([]byte(b), &made); err != nil || made.ID == "" {
		t.Fatal(b)
	}
	p, err := e.Auth.Authenticate(t.Context(), made.Token)
	if err != nil || !p.Autonomous {
		t.Fatalf("%+v %v", p, err)
	}
	path := "/api/v1/tokens/" + made.ID + "/autonomous"
	own := e.Token
	e.Token = made.Token
	if c, _ := e.Do(http.MethodPut, path, `{"autonomous":false}`); c != http.StatusForbidden {
		t.Fatalf("a token changed its own mark: %d", c)
	}
	e.Token = own
	if c, b := e.Do(http.MethodPut, path, `{"autonomous":false}`); c >= 300 {
		t.Fatalf("%d %s", c, b)
	}
	if p, _ := e.Auth.Authenticate(t.Context(), made.Token); p.Autonomous {
		t.Fatal("the mark stayed")
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/tokens/tok_none/autonomous", `{"autonomous":true}`); c != http.StatusNotFound {
		t.Fatal(c)
	}
}

func TestOnlyTheOwnerVouchesForCards(t *testing.T) {
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	e.Owner()
	_, b := e.Do(http.MethodPost, "/api/v1/tokens", `{"name":"chat","scopes":["*"]}`)
	var made struct{ ID, Token string }
	if err := json.Unmarshal([]byte(b), &made); err != nil || made.ID == "" {
		t.Fatal(b)
	}
	path, own := "/api/v1/tokens/"+made.ID+"/cards", e.Token
	e.Token = made.Token
	if c, _ := e.Do(http.MethodPut, path, `{"cards":true}`); c != http.StatusForbidden {
		t.Fatalf("a token vouched for itself: %d", c)
	}
	e.Token = own
	if c, b := e.Do(http.MethodPut, path, `{"cards":true}`); c >= 300 {
		t.Fatalf("%d %s", c, b)
	}
	if p, err := e.Auth.Authenticate(t.Context(), made.Token); err != nil || !p.Cards {
		t.Fatalf("%+v %v", p, err)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/tokens/tok_none/cards", `{"cards":true}`); c != http.StatusNotFound {
		t.Fatal(c)
	}
}

func TestOnlyTheOwnerPicksTheMode(t *testing.T) {
	e := apitest.New(t)
	session.Register(e.API, e.Auth, nil, nil, nil)
	e.Start()
	e.Owner()
	own := e.Token
	_, b := e.Do(http.MethodPost, "/api/v1/tokens", `{"name":"phone","scopes":["*"]}`)
	var made struct{ ID, Token string }
	_ = json.Unmarshal([]byte(b), &made)
	if p, err := e.Auth.Authenticate(t.Context(), made.Token); err != nil || !p.Lite() {
		t.Fatalf("a new token is not lite: %+v %v", p, err)
	}
	_, dev, _ := e.Auth.CreateAPIToken(t.Context(), "dev", []string{"*"})
	mode, rights := "/api/v1/tokens/"+made.ID+"/mode", "/api/v1/tokens/"+made.ID+"/chat-rights"
	for _, tok := range []string{made.Token, dev} {
		e.Token = tok
		if c, _ := e.Do(http.MethodPut, mode, `{"mode":"dev"}`); c != http.StatusForbidden {
			t.Errorf("a token changed a mode: %d", c)
		}
		if c, _ := e.Do(http.MethodPut, rights, `{"rights":"agent"}`); c != http.StatusForbidden {
			t.Errorf("a token changed chat rights: %d", c)
		}
	}
	e.Token = own
	if c, _ := e.Do(http.MethodPut, mode, `{"mode":"root"}`); c != http.StatusUnprocessableEntity {
		t.Error(c)
	}
	if c, b := e.Do(http.MethodPut, mode, `{"mode":"dev"}`); c >= 300 {
		t.Fatalf("%d %s", c, b)
	}
	if c, b := e.Do(http.MethodPut, rights, `{"rights":"agent"}`); c >= 300 {
		t.Fatalf("%d %s", c, b)
	}
	if p, _ := e.Auth.Authenticate(t.Context(), made.Token); p.Lite() || p.ChatRights != "agent" {
		t.Fatalf("%+v", p)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/tokens/tok_none/mode", `{"mode":"dev"}`); c != http.StatusNotFound {
		t.Error(c)
	}
}
