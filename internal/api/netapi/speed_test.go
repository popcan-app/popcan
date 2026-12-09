package netapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestExitSpeed(t *testing.T) {
	e, _ := setup(t, true)
	_, ex := importExit(t, e, "Home", key)
	if c, b := e.Do(http.MethodPost, "/api/v1/network/exits/"+ex.ID+"/speed", ""); c != 503 || !strings.Contains(b, "exit-unavailable") {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/exits/wg-missing/speed", ""); c != 404 {
		t.Fatal(c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/exits/Not%20an%20id/speed", ""); c != 404 {
		t.Fatal(c)
	}
	_, tok, err := e.Auth.CreateAPIToken(context.Background(), "reader", []string{"network.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/exits/"+ex.ID+"/speed", ""); c != 403 {
		t.Fatal("read scope ran a speed test", c)
	}
}

func TestExitSpeedWithoutPool(t *testing.T) {
	e, _ := setup(t, false)
	_, ex := importExit(t, e, "Home", key)
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/exits/"+ex.ID+"/speed", ""); c != 503 {
		t.Fatal(c)
	}
}
