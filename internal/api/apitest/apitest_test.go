package apitest

import (
	"net/http"
	"testing"
)

func TestEnv(t *testing.T) {
	e := New(t)
	e.Start()
	if code, _ := e.Do(http.MethodGet, "/api/openapi.json", ""); code != http.StatusOK {
		t.Fatalf("spec: %d", code)
	}
	if e.Owner() == "" {
		t.Fatal("no session")
	}
}
