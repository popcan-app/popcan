package netapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/netapi"
	"github.com/popcan-app/popcan/internal/network"
)

const key = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

func TestNetworkAPI(t *testing.T) {
	e := apitest.New(t)
	n, err := network.New(context.Background(), e.Store.Q, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	netapi.Register(e.API, n)
	e.Start()
	e.Owner()
	if _, b := e.Do(http.MethodGet, "/api/v1/network/resolvers", ""); !strings.Contains(b, "quad9") {
		t.Fatal(b)
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/network/dns", ""); !strings.Contains(b, `"resolver":"default"`) {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/network/dns", `{"resolver":"custom","custom":[],"protocol":"plain","fallback":false,"blocks":{"ads":true,"malware":true,"adult":false},"allow":[],"devices":{}}`); c != 422 {
		t.Fatalf("custom without servers %d", c)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/network/dns", `{"resolver":"quad9","custom":[],"protocol":"doh","fallback":true,"blocks":{"ads":true,"malware":true,"adult":false},"allow":["ok.example.com"],"devices":{"d1":"cloudflare"}}`); c != 200 {
		t.Fatalf("dns %d %s", c, b)
	}
	conf := "[Interface]\nPrivateKey = " + key + "\nAddress = 10.64.0.2/32\n[Peer]\nPublicKey = " + key + "\nEndpoint = vpn.example.net:51820\nAllowedIPs = 0.0.0.0/0\n"
	body, _ := json.Marshal(map[string]string{"name": "Home router", "config": conf})
	c, b := e.Do(http.MethodPost, "/api/v1/network/exits", string(body))
	if c != 200 || strings.Contains(b, key) {
		t.Fatalf("import %d %s", c, b)
	}
	var ex network.Exit
	_ = json.Unmarshal([]byte(b), &ex)
	if _, b := e.Do(http.MethodGet, "/api/v1/network/exits/"+ex.ID+"/config", ""); strings.Contains(b, "PrivateKey = "+key) || !strings.Contains(b, "(hidden)") {
		t.Fatal("private key leaked")
	}
	if c, _ := e.Do(http.MethodPatch, "/api/v1/network/exits/"+ex.ID, `{"enabled":false}`); c != 200 {
		t.Fatalf("patch %d", c)
	}
	rules := `{"default":"direct","rules":[{"id":"r1","enabled":true,"conditions":[{"kind":"domain","value":"*.ads.example"}],"exit":"block"},{"id":"r2","enabled":true,"conditions":[{"kind":"app","value":"com.example.tv"}],"exit":"` + ex.ID + `"}]}`
	if c, b := e.Do(http.MethodPut, "/api/v1/network/rules", rules); c != 200 || !strings.Contains(b, `"problems":{}`) {
		t.Fatalf("rules %d %s", c, b)
	}
	if _, b := e.Do(http.MethodPost, "/api/v1/network/rules/test", `{"device":"d1","app":"com.example.tv","host":"video.example.com"}`); !strings.Contains(b, `"ruleId":"r2"`) {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/network/exits/"+ex.ID, ""); c != 204 {
		t.Fatal("remove")
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/network/rules", ""); !strings.Contains(b, `"r2":"exit"`) {
		t.Fatalf("removed exit not reported: %s", b)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/network/safety", `{"killSwitch":false,"vpnDns":true,"reconnect":30}`); c != 204 {
		t.Fatal("safety")
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/exits", `{"name":"x","config":"junk"}`); c != 422 {
		t.Fatal("junk config")
	}
}
