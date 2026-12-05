package link

import (
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestNewsAndHostingTakeLocale(t *testing.T) {
	r := setupRich(t)
	e := apitest.New(t)
	Register(e.API, r.svc, Auth{})
	e.Start()
	e.Owner()
	if code, body := e.Do(http.MethodGet, "/api/v1/link/hosting?locale=pt-BR", ""); code != http.StatusOK || !strings.Contains(body, `"Zeta Nuvem"`) {
		t.Fatalf("hosting %d %s", code, body)
	}
	if code, body := e.Do(http.MethodGet, "/api/v1/link/news?locale=x&filter=all", ""); code != http.StatusOK {
		t.Fatalf("news %d %s", code, body)
	}
	if code, _ := e.Do(http.MethodGet, "/api/v1/link/news?locale="+strings.Repeat("a", 36), ""); code != http.StatusUnprocessableEntity {
		t.Fatalf("giant locale accepted: %d", code)
	}
}
