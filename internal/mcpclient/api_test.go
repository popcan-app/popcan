package mcpclient_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/secrets/memory"
)

func TestOnlyTheOwnerSeesServerAddresses(t *testing.T) {
	e := apitest.New(t)
	mcpclient.Register(e.API, mcpclient.New(e.Store.Q, memory.New(), "test", nil))
	e.Start()
	e.Owner()
	if code, body := e.Do(http.MethodGet, "/api/v1/agent/mcp-servers", ""); code != http.StatusOK {
		t.Fatalf("owner: %d %s", code, body)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "reader", []string{"settings.read", "settings.write"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if code, _ := e.Do(http.MethodGet, "/api/v1/agent/mcp-servers", ""); code != http.StatusForbidden {
		t.Fatalf("a settings.read token read the servers: %d", code)
	}
}

func TestSignInOverTheAPI(t *testing.T) {
	e := apitest.New(t)
	keys := memory.New()
	mcpclient.Register(e.API, mcpclient.New(e.Store.Q, keys, "test", nil))
	e.Start()
	e.Owner()
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	const path = "/api/v1/agent/mcp-servers"
	code, body := e.Do(http.MethodPost, path, `{"name":"notes","url":"`+down.URL+`/mcp","auth":"oauth","private":true,"reach":"chat","clientId":"typed","clientSecret":"typed-secret"}`)
	var s mcpclient.ExternalServer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &s) != nil || s.SignIn == nil || s.SignIn.State != "new" || strings.Contains(body, "typed-secret") {
		t.Fatalf("add: %d %s", code, body)
	}
	if code, body = e.Do(http.MethodPost, path+"/"+s.ID+"/sign-in", "{}"); code != http.StatusBadGateway || !strings.Contains(body, `"code":"reach"`) {
		t.Fatalf("sign-in at a server that is down: %d %s", code, body)
	}
	if code, body = e.Do(http.MethodPost, path+"/sign-in/finish", `{"state":"guess","code":"x"}`); code != http.StatusConflict || !strings.Contains(body, `"code":"state"`) {
		t.Fatalf("finish with a guessed state: %d %s", code, body)
	}
	if code, _ = e.Do(http.MethodGet, mcpclient.DocumentPath, ""); code != http.StatusNotFound {
		t.Fatalf("the client document is served to everybody: %d", code)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	session := e.Token
	e.Token = tok
	for _, r := range [][3]string{
		{http.MethodPost, path + "/" + s.ID + "/sign-in", "{}"},
		{http.MethodPost, path + "/sign-in/finish", `{"state":"guess","code":"x"}`},
		{http.MethodPut, path + "/" + s.ID + "/client", `{"clientId":"mine"}`},
	} {
		if code, body := e.Do(r[0], r[1], r[2]); code != http.StatusForbidden {
			t.Errorf("a token with every scope: %s %s: %d %s", r[0], r[1], code, body)
		}
	}
	e.Token = session
	if code, body = e.Do(http.MethodDelete, path+"/"+s.ID, ""); code != http.StatusOK || keys.Len() != 0 {
		t.Fatalf("delete: %d %s, %d secrets", code, body, keys.Len())
	}
}
