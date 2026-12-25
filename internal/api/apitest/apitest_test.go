package apitest

import (
	"net/http"
	"testing"
)

func TestEnv(t *testing.T) {
	t.Parallel()
	e := New(t)
	e.Start()
	if code, _ := e.Do(http.MethodGet, "/api/openapi.json", ""); code != http.StatusOK {
		t.Fatalf("spec: %d", code)
	}
	if e.Owner() == "" {
		t.Fatal("no session")
	}
}

func TestEveryOwnerHasHisOwnServer(t *testing.T) {
	t.Parallel()
	a, b := New(t), New(t)
	a.Start()
	b.Start()
	token := a.Owner()
	if code, _ := a.Do(http.MethodGet, "/api/openapi.json", ""); code != http.StatusOK {
		t.Fatalf("spec: %d", code)
	}
	if p, err := a.Auth.Authenticate(t.Context(), token); err != nil || p.Kind != "owner" {
		t.Fatalf("the owner's session: %+v %v", p, err)
	}
	if _, err := b.Auth.Authenticate(t.Context(), token); err == nil {
		t.Fatal("a server without an owner took his session")
	}
	b.Owner()
	if err := a.Auth.ChangePassword(t.Context(), "", "", Password, "another long password"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Auth.Login(t.Context(), "visitor", "another long password", ""); err == nil {
		t.Fatal("one owner's password opens another server")
	}
}
