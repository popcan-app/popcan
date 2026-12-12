package extras

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
)

func TestAPIOwnerOnlyAndConsent(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	p := fake.New(func() time.Time { return time.Unix(1_700_000_000, 0) })
	m := fleet.New(fleet.Options{Provider: p, Queries: e.Store.Q})
	rec := &recorder{}
	s := New(Options{Fleet: m, Repos: appupdates.New(e.Store.Q, nil, time.Now, func(context.Context) (map[string][]deviceapi.Package, error) { return nil, nil }), Queries: e.Store.Q, Audit: rec})
	s.cancel()
	t.Cleanup(func() {
		_ = s.Close()
		_ = m.Close()
		_ = p.Close()
	})
	Register(e.API, s)
	e.Start()
	e.Owner()
	owner := e.Token
	d, err := m.Create(t.Context(), fleet.CreateInput{Name: "Pixel", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"devices.read", "devices.write"})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/devices/" + d.ID + "/extras"
	cases := []struct {
		name, token, method, path, body string
		want                            int
	}{
		{"token reads", token, http.MethodGet, base, "", http.StatusOK},
		{"catalog", token, http.MethodGet, "/api/v1/extras", "", http.StatusOK},
		{"token install", token, http.MethodPost, base + "/microg", `{"action":"install","consent":1}`, http.StatusForbidden},
		{"token remove", token, http.MethodDelete, base + "/aurora", "", http.StatusForbidden},
		{"no consent", owner, http.MethodPost, base + "/microg", `{"action":"install","consent":0}`, http.StatusBadRequest},
		{"stale consent", owner, http.MethodPost, base + "/microg", `{"action":"update","consent":2}`, http.StatusBadRequest},
		{"unknown extra", owner, http.MethodPost, base + "/playstore", `{"action":"install","consent":1}`, http.StatusUnprocessableEntity},
		{"unknown device", owner, http.MethodPost, "/api/v1/devices/nosuch/extras/aurora", `{"action":"install","consent":1}`, http.StatusNotFound},
		{"owner install", owner, http.MethodPost, base + "/aurora", `{"action":"install","consent":1}`, http.StatusAccepted},
		{"owner remove", owner, http.MethodDelete, base + "/microg", "", http.StatusAccepted},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e.Token = c.token
			code, body := e.Do(c.method, c.path, c.body)
			if code != c.want {
				t.Fatalf("%d %s", code, body)
			}
		})
	}
	e.Token = owner
	code, body := e.Do(http.MethodGet, base, "")
	var o Overview
	if code != http.StatusOK || json.Unmarshal([]byte(body), &o) != nil || len(o.Extras) != 2 || o.Warnings[MicroG] != 1 {
		t.Fatal(code, body)
	}
	for _, st := range o.Extras {
		if st.State != StatePending {
			t.Fatalf("a stopped device keeps the request: %+v", st)
		}
	}
	if len(rec.rows) != 1 || rec.rows[0] != "owner extras-consent.aurora.v1 "+d.ID {
		t.Fatal(rec.rows)
	}
}
