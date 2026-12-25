package app

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAResetWaitsForTheTunnel(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	at := "http://192.0.2.10:8080"
	owner := d.setUp(at, nil).Cookies()[0]
	if err := d.a.Store.Q.TunnelAdd(t.Context(), db.TunnelAddParams{Account: "a", Zone: "z", ZoneName: "example.com", Name: "n", Panel: "panel.example.com", TokenSecret: "s"}); err != nil {
		t.Fatal(err)
	}
	reset := func() (int, string) {
		res := d.ask(http.MethodPost, at+"/api/v1/system/reset", `{"confirm":"reset"}`, map[string]string{"X-Popcan": "1"}, owner)
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := reset(); code != http.StatusConflict || !strings.Contains(body, `"code":"tunnel"`) || !d.a.tunnel.On(t.Context()) {
		t.Fatalf("%d %s", code, body)
	}
	if err := d.a.Store.Q.TunnelDrop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if code, body := reset(); code >= 300 {
		t.Fatalf("%d %s", code, body)
	}
}
