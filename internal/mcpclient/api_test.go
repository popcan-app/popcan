package mcpclient_test

import (
	"net/http"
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
