package devicesapi

import (
	"net/http"
	"slices"
	"testing"
)

func TestAppContacts(t *testing.T) {
	e := newEnv(t)
	base := "/api/v1/devices/" + e.running() + "/apps/com.example.notes/contacts"
	var got AppContacts
	e.json(http.MethodGet, base, "", http.StatusOK, &got)
	if got.Mode != "everyone" {
		t.Fatalf("%+v", got)
	}
	for _, tc := range []struct {
		body, mode string
		contacts   []string
	}{
		{`{"mode":"none"}`, "none", nil},
		{`{"mode":"favorites"}`, "favorites", nil},
		{`{"mode":"pick","contacts":["c2","c1","c2"]}`, "pick", []string{"c1", "c2"}},
		{`{"mode":"pick","contacts":[]}`, "none", nil},
		{`{"mode":"everyone"}`, "everyone", nil},
	} {
		e.json(http.MethodPut, base, tc.body, http.StatusOK, nil)
		e.json(http.MethodGet, base, "", http.StatusOK, &got)
		if got.Mode != tc.mode || !slices.Equal(got.Contacts, append([]string{}, tc.contacts...)) {
			t.Fatalf("%s: %+v", tc.body, got)
		}
	}
	for _, bad := range []string{
		`{"mode":"some"}`,
		`{"mode":"none","contacts":["c1"]}`,
		`{"mode":"pick","contacts":["../x"]}`,
		`{"mode":"pick","contacts":["\u202ec1"]}`,
		`{"mode":"pick","contacts":[""]}`,
	} {
		if code, _ := e.Do(http.MethodPut, base, bad); code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	if code, _ := e.Do(http.MethodPut, "/api/v1/devices/"+"dnope"+"/apps/com.example.notes/contacts", `{"mode":"none"}`); code != http.StatusNotFound {
		t.Fatalf("unknown device %d", code)
	}
}
