package reach

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestTheLastCheckIsKeptUntilTheAddressChanges(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	at := time.Unix(1_800_000_000, 0)
	address := "https://panel.example.com"
	made := func() *Service {
		s := New(func(_ context.Context, kind string) string {
			if kind == Pages {
				return ""
			}
			return address
		}, func() time.Time { return at })
		s.Keep(e.Store.Q)
		return s
	}
	s := made()
	if s.Last(t.Context(), Panel) != nil {
		t.Fatal("a check nobody made")
	}
	id, _, err := s.Start(t.Context(), Panel)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Result(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	s = made()
	s.SetPlace(func(context.Context) Place { return Place{Listens: ListensServer, Host: "127.0.0.1", Port: 8080} })
	if c := s.Last(t.Context(), Panel); c == nil || c.At != at.Unix() || !slices.Equal(c.Problems, []string{Unreachable}) {
		t.Fatalf("%+v", c)
	}
	Register(e.API, s)
	e.Start()
	e.Owner()
	if c, b := e.Do(http.MethodGet, "/api/v1/address", ""); c != http.StatusOK || !strings.Contains(b, `"listens":"server"`) || !strings.Contains(b, `"own":"http://localhost:8080"`) || !strings.Contains(b, `"problems":["`+Unreachable+`"]`) || !strings.Contains(b, `"pages":{}`) {
		t.Fatalf("%d %s", c, b)
	}
	address = "https://other.example.com"
	if s.Last(t.Context(), Panel) != nil {
		t.Fatal("the check of another address")
	}
	_, e.Token, _ = e.Auth.CreateAPIToken(t.Context(), "agent", []string{"*"})
	if c, _ := e.Do(http.MethodGet, "/api/v1/address", ""); c != http.StatusForbidden {
		t.Fatalf("a token: %d", c)
	}
}

func TestTheServersOwnAddress(t *testing.T) {
	t.Parallel()
	network := Place{Listens: ListensNetwork, Port: 8080}
	for _, c := range []struct {
		name string
		p    Place
		r    api.Request
		want string
	}{
		{"unknown", Place{Listens: ListensUnknown, Port: 8080}, api.Request{Host: "192.0.2.7:8080"}, ""},
		{"no port", Place{Listens: ListensServer}, api.Request{}, ""},
		{"only the server", Place{Listens: ListensServer, Port: 9000}, api.Request{Host: "panel.example.com"}, "http://localhost:9000"},
		{"one address", Place{Listens: ListensNetwork, Host: "192.0.2.7", Port: 8080}, api.Request{Host: "panel.example.com"}, "http://192.0.2.7:8080"},
		{"every address, opened by one", network, api.Request{Host: "192.0.2.7:8080"}, "http://192.0.2.7:8080"},
		{"opened by a domain", network, api.Request{Host: "panel.example.com"}, ""},
		{"opened by the server itself", network, api.Request{Host: "127.0.0.1:8080"}, ""},
		{"opened through a proxy", network, api.Request{Host: "192.0.2.7", Secure: true}, ""},
	} {
		if got := ownURL(c.p, c.r); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAnAppAtHomeNeedsNoTLS(t *testing.T) {
	t.Parallel()
	const at = "http://192.168.1.20:8101"
	s := New(func(context.Context, string) string { return at }, time.Now)
	id, _, err := s.Start(t.Context(), OneApp+"notes")
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.Door(Apps, http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest(http.MethodGet, at+CheckPath+"?ticket="+id, nil))
	if r, err := s.Result(t.Context(), id); err != nil || !slices.Equal(r.Problems, []string{NoLive}) {
		t.Error(w.Code, r, err)
	}
}
