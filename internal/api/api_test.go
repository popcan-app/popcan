package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
)

type out struct {
	Body struct {
		OK bool `json:"ok"`
	}
}

func ok(context.Context, *struct{}) (*out, error) {
	o := &out{}
	o.Body.OK = true
	return o, nil
}

func TestMiddleware(t *testing.T) {
	e := apitest.New(t)
	api.Register(e.API, api.Public(huma.Operation{OperationID: "pub", Method: http.MethodGet, Path: "/api/pub"}), ok)
	api.Register(e.API, huma.Operation{OperationID: "priv", Method: http.MethodPost, Path: "/api/priv"}, ok)
	api.Register(e.API, api.Scoped(huma.Operation{OperationID: "scoped", Method: http.MethodGet, Path: "/api/scoped"}, "devices.read"), ok)
	e.Start()

	if c, _ := e.Do(http.MethodGet, "/api/pub", ""); c != http.StatusOK {
		t.Fatalf("public: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/priv", ""); c != http.StatusUnauthorized {
		t.Fatalf("anonymous private: %d", c)
	}
	e.Token = "pcs_forged"
	if c, _ := e.Do(http.MethodPost, "/api/priv", ""); c != http.StatusUnauthorized {
		t.Fatalf("forged session: %d", c)
	}
	sess := e.Owner()
	if c, _ := e.Do(http.MethodPost, "/api/priv", ""); c != http.StatusOK {
		t.Fatalf("owner bearer: %d", c)
	}

	req, _ := http.NewRequest(http.MethodPost, e.Server.URL+"/api/priv", nil)
	req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: sess})
	res, _ := e.Server.Client().Do(req)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie without csrf: %d", res.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPost, e.Server.URL+"/api/priv", nil)
	req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: sess})
	req.Header.Set(api.CSRFHeader, "1")
	res, _ = e.Server.Client().Do(req)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("cookie with csrf: %d", res.StatusCode)
	}

	_, ro, err := e.Auth.CreateAPIToken(context.Background(), "ro", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	_, other, _ := e.Auth.CreateAPIToken(context.Background(), "other", []string{"settings.read"})
	e.Token = ro
	if c, _ := e.Do(http.MethodGet, "/api/scoped", ""); c != http.StatusOK {
		t.Fatalf("scoped token: %d", c)
	}
	e.Token = other
	if c, body := e.Do(http.MethodGet, "/api/scoped", ""); c != http.StatusForbidden || !strings.Contains(body, "scope") {
		t.Fatalf("wrong scope: %d %s", c, body)
	}
}

func TestRP(t *testing.T) {
	tests := []struct {
		host, id, origin string
		secure           bool
	}{
		{"panel.example:8080", "panel.example", "http://panel.example:8080", false},
		{"panel.example", "panel.example", "https://panel.example", true},
		{"[::1]:8080", "::1", "http://[::1]:8080", false},
	}
	for _, tt := range tests {
		rp := api.Request{Host: tt.host, Secure: tt.secure}.RP()
		if rp.ID != tt.id || rp.Origin != tt.origin {
			t.Errorf("%s: %+v", tt.host, rp)
		}
	}
}

func TestPrefixSchemas(t *testing.T) {
	e := apitest.New(t)
	e.API.PrefixSchemas("github.com/popcan-app/popcan/internal/api_test", "Pre")
	api.Register(e.API, huma.Operation{OperationID: "named", Method: http.MethodGet, Path: "/api/named"}, func(context.Context, *struct{}) (*struct{ Body []out }, error) { return nil, nil })
	if _, ok := e.API.API.OpenAPI().Components.Schemas.Map()["PreOut"]; !ok {
		t.Fatalf("schemas: %v", e.API.API.OpenAPI().Components.Schemas.Map())
	}
}
