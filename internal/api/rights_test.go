package api_test

import (
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestARawRouteWithoutAScopeIsTheOwners(t *testing.T) {
	e := apitest.New(t)
	e.API.Mux.Handle("GET /api/v1/open", e.API.Raw("", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	e.Start()
	e.Owner()
	if code, body := e.Do(http.MethodGet, "/api/v1/open", ""); code != http.StatusNoContent {
		t.Fatal(code, body)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if code, body := e.Do(http.MethodGet, "/api/v1/open", ""); code != http.StatusForbidden {
		t.Fatal(code, body)
	}
}
