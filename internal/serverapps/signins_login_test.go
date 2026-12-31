package serverapps_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestNobodyGetsTheLoginOfSomebodyElse(t *testing.T) {
	t.Parallel()
	r := demo(t, func(http.ResponseWriter, *http.Request) {})
	r.installDemo(false)
	for _, id := range []string{"maria", "jo", "new"} {
		r.somebody(id)
	}
	for id, login := range map[string]string{"maria": "maria2", "new": "new"} {
		did[int64](t)(r.st.Q.PersonLastingLoginSet(t.Context(), db.PersonLastingLoginSetParams{ID: id, Login: login}))
	}
	r.member("anna", "MARIA", "typed")
	at := func(person, lasting string, joining bool) string {
		t.Helper()
		login, joined, err := r.m.LoginAt(t.Context(), "demo", person, lasting, joining)
		if err != nil {
			t.Fatal(person, err)
		}
		if joined {
			login += " joined"
		}
		return login
	}
	for _, x := range []struct {
		person, lasting, want string
		joining               bool
	}{
		{"", "", "owner joined", false},
		{"jo", "Owner", "Owner2", false},
		{"jo", "maria", "maria3", false},
		{"new", "new", "new", false},
		{"anna", "anna", "MARIA joined", true},
	} {
		if got := at(x.person, x.lasting, x.joining); got != x.want {
			t.Errorf("%q as %q: %q, not %q", x.person, x.lasting, got, x.want)
		}
	}
	if _, _, err := r.m.LoginAt(t.Context(), "demo", "anna", "anna", false); !errors.Is(err, oidc.ErrNotJoined) {
		t.Error("an account that is not joined", err)
	}
	did[int64](t)(r.st.Q.PersonLoginJoined(t.Context(), db.PersonLoginJoinedParams{Person: "anna", App: "demo", Login: "MARIA", Now: 5}))
	if got := at("anna", "anna", false); got != "MARIA joined" {
		t.Error(got)
	}
}
