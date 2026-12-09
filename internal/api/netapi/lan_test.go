package netapi_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestLANSetting(t *testing.T) {
	e, _ := setup(t, false)
	if c, b := e.Do(http.MethodGet, "/api/v1/network/lan", ""); c != 200 || !strings.Contains(b, `"mode":"auto"`) || !strings.Contains(b, `"applied":[]`) {
		t.Fatal(c, b)
	}
	for _, body := range []string{
		`{"killSwitch":true,"vpnDns":true,"reconnect":10,"lan":"custom"}`,
		`{"killSwitch":true,"vpnDns":true,"reconnect":10,"lan":"custom","lanSubnets":["0.0.0.0/0"]}`,
		`{"killSwitch":true,"vpnDns":true,"reconnect":10,"lan":"custom","lanSubnets":["127.0.0.0/8"]}`,
		`{"killSwitch":true,"vpnDns":true,"reconnect":10,"lan":"all"}`,
	} {
		if c, _ := e.Do(http.MethodPut, "/api/v1/network/safety", body); c != 422 {
			t.Fatal(body, c)
		}
	}
	c, b := e.Do(http.MethodPut, "/api/v1/network/safety", `{"killSwitch":true,"vpnDns":true,"reconnect":10,"lan":"custom","lanSubnets":["192.168.1.9/24","10.20.0.0/16"]}`)
	if c != 200 || !strings.Contains(b, `"lanSubnets":["10.20.0.0/16","192.168.1.0/24"]`) {
		t.Fatal(c, b)
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/network/lan", ""); !strings.Contains(b, `"mode":"custom"`) || !strings.Contains(b, `"applied":["10.20.0.0/16","192.168.1.0/24"]`) {
		t.Fatal(b)
	}
	if _, b := e.Do(http.MethodPut, "/api/v1/network/safety", `{"killSwitch":true,"vpnDns":true,"reconnect":10}`); !strings.Contains(b, `"lan":"auto"`) {
		t.Fatal(b)
	}
}
