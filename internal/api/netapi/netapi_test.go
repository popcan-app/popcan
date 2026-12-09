package netapi_test

import (
	"context"
	"encoding/json"
	stdnet "net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/netapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	key  = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	key2 = "AQECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
)

type noFleet struct{}

func (noFleet) List(context.Context) ([]fleet.Device, error) { return []fleet.Device{}, nil }

func (noFleet) Do(context.Context, string, func(*deviceapi.Client) error) error {
	return fleet.ErrNotRunning
}

func (noFleet) Subscribe(context.Context, string) (<-chan deviceapi.Event, func(), error) {
	return nil, nil, fleet.ErrNotRunning
}

type testPool struct {
	mu     sync.Mutex
	health []exits.Health
	probe  error
}

func (*testPool) Apply(context.Context, []exits.Spec) error { return nil }

func (*testPool) Dial(context.Context, string, string, string) (stdnet.Conn, error) {
	return nil, exits.ErrDown
}

func (p *testPool) Health() []exits.Health {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.health)
}

func (p *testPool) Probe(_ context.Context, id string) (time.Duration, error) {
	if p.probe != nil {
		return 0, p.probe
	}
	if !exits.ValidID(id) || id == "nope" {
		return 0, exits.ErrUnknown
	}
	return 42 * time.Millisecond, nil
}

func (*testPool) Close() error { return nil }

var thePool = map[*testing.T]*testPool{}

func setup(t *testing.T, withPool bool) (*apitest.Env, *network.Service) {
	t.Helper()
	e := apitest.New(t)
	n, err := network.New(context.Background(), e.Store.Q, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	o := netapply.Options{Network: n, Fleet: noFleet{}}
	if withPool {
		p := &testPool{}
		thePool[t] = p
		o.Pool = p
	}
	netapi.Register(e.API, n)
	netapi.RegisterApply(e.API, n, netapply.New(o))
	e.Start()
	e.Owner()
	return e, n
}

func wgConf(k string) string {
	return "[Interface]\nPrivateKey = " + k + "\nAddress = 10.64.0.2/32\n[Peer]\nPublicKey = " + key + "\nEndpoint = vpn.example.net:51820\nAllowedIPs = 0.0.0.0/0\n"
}

func importExit(t *testing.T, e *apitest.Env, name, k string) (int, network.Exit) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"name": name, "config": wgConf(k)})
	c, b := e.Do(http.MethodPost, "/api/v1/network/exits", string(body))
	var ex network.Exit
	_ = json.Unmarshal([]byte(b), &ex)
	if strings.Contains(b, k) {
		t.Fatal("private key in answer")
	}
	return c, ex
}

func TestDNS(t *testing.T) {
	e, n := setup(t, false)
	if _, b := e.Do(http.MethodGet, "/api/v1/network/resolvers", ""); !strings.Contains(b, "quad9") {
		t.Fatal(b)
	}
	c, b := e.Do(http.MethodGet, "/api/v1/network/dns", "")
	if c != 200 || !strings.Contains(b, `"resolver":"default"`) || !strings.Contains(b, `"all":false`) || !strings.Contains(b, `"id":"adult"`) {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/network/dns", `{"resolver":"custom","custom":[],"protocol":"plain","fallback":false,"blocks":{"ads":true,"malware":true,"adult":false},"allow":[],"devices":{},"all":false}`); c != 422 {
		t.Fatalf("custom without servers %d", c)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/network/dns", `{"resolver":"quad9","custom":[],"protocol":"doh","fallback":true,"blocks":{"ads":true,"malware":true,"adult":false},"allow":["ok.example.com"],"devices":{"d1":"cloudflare"},"all":true}`); c != 200 || !strings.Contains(b, `"all":true`) {
		t.Fatalf("dns %d %s", c, b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/network/dns/allow", `{"domain":"Tracker.Example.net"}`); c != 200 || !strings.Contains(b, "tracker.example.net") {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/dns/allow", `{"domain":"bad domain"}`); c != 422 {
		t.Fatal("bad domain allowed", c)
	}
	n.RecordDNS("d1", traffic.DNSQuery{Package: "com.example.tv", Name: "ads.example.com", Blocked: "ads", Ms: 10})
	n.RecordDNS("d1", traffic.DNSQuery{Package: "com.example.tv", Name: "video.example.com", Ms: 20})
	n.RecordDNS("d1", traffic.DNSQuery{Package: "com.example.tv", Name: "video.example.com", Ms: 30})
	var st network.DNSStats
	c, b = e.Do(http.MethodGet, "/api/v1/network/dns/stats?device=d1&page=1&pageSize=1", "")
	if c != 200 || json.Unmarshal([]byte(b), &st) != nil {
		t.Fatal(c, b)
	}
	if st.Total != 3 || st.Blocked != 1 || st.AverageMs != 20 || len(st.Trend) != 24 || st.DomainsTotal != 2 || len(st.Domains) != 1 || st.Domains[0].Domain != "video.example.com" || st.ResolverName != "Cloudflare" {
		t.Fatalf("%+v", st)
	}
	var log []network.DNSLogEntry
	_, b = e.Do(http.MethodGet, "/api/v1/network/dns/log?blocked=true&limit=5", "")
	if json.Unmarshal([]byte(b), &log) != nil || len(log) != 1 || log[0].Name != "ads.example.com" {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/network/dns/log?limit=500", ""); c != 422 {
		t.Fatal("limit not capped", c)
	}
}

func TestDNSAndSafetyVersions(t *testing.T) {
	e, _ := setup(t, false)
	for _, r := range []struct{ path, body string }{
		{"/api/v1/network/dns", `"resolver":"quad9","custom":[],"protocol":"doh","fallback":true,"blocks":{"ads":true,"malware":true,"adult":false},"allow":[],"devices":{},"all":true}`},
		{"/api/v1/network/safety", `"killSwitch":false,"vpnDns":true,"reconnect":30}`},
	} {
		if _, b := e.Do(http.MethodGet, r.path, ""); !strings.Contains(b, `"version":0`) {
			t.Fatal(b)
		}
		if c, b := e.Do(http.MethodPut, r.path, `{"version":0,`+r.body); c != 200 || !strings.Contains(b, `"version":1`) {
			t.Fatal(c, b)
		}
		if c, b := e.Do(http.MethodPut, r.path, `{"version":0,`+r.body); c != 409 || !strings.Contains(b, "stale") {
			t.Fatal("stale version accepted", c, b)
		}
		if c, b := e.Do(http.MethodPut, r.path, `{`+r.body); c != 200 || !strings.Contains(b, `"version":2`) {
			t.Fatal("change without a version", c, b)
		}
	}
	if _, b := e.Do(http.MethodPost, "/api/v1/network/dns/allow", `{"domain":"ok.example.com"}`); !strings.Contains(b, `"version":3`) || !strings.Contains(b, `"all":true`) {
		t.Fatal(b)
	}
	if _, b := e.Do(http.MethodPost, "/api/v1/network/dns/allow", `{"domain":"ok.example.com"}`); !strings.Contains(b, `"version":3`) {
		t.Fatal("repeated allow moved the version", b)
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/network/dns", ""); !strings.Contains(b, `"version":3`) || !strings.Contains(b, "ok.example.com") {
		t.Fatal(b)
	}
}

func TestRules(t *testing.T) {
	e, _ := setup(t, false)
	c, ex := importExit(t, e, "Home router", key)
	if c != 200 {
		t.Fatal(c)
	}
	rules := func(version int, exit string) string {
		return `{"version":` + itoa(version) + `,"default":"direct","rules":[{"id":"r1","enabled":true,"conditions":[{"kind":"domain","value":"*.ads.example"}],"exit":"block"},{"id":"r2","enabled":true,"conditions":[{"kind":"app","value":"com.example.tv"}],"exit":"` + exit + `"}]}`
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/network/rules", rules(0, ex.ID)); c != 200 || !strings.Contains(b, `"problems":{}`) || !strings.Contains(b, `"version":1`) {
		t.Fatalf("rules %d %s", c, b)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/network/rules", rules(0, ex.ID)); c != 409 || !strings.Contains(b, "stale") {
		t.Fatalf("stale version accepted %d %s", c, b)
	}
	bad := `{"version":1,"default":"direct","rules":[{"id":"r1","enabled":true,"conditions":[{"kind":"net","value":"not-a-net"}],"exit":"block"},{"id":"R 2","enabled":true,"conditions":[{"kind":"time","value":"25:00-01:00"}],"exit":"Bad Exit"}]}`
	c, b := e.Do(http.MethodPut, "/api/v1/network/rules", bad)
	if c != 422 {
		t.Fatalf("invalid rules %d %s", c, b)
	}
	for _, loc := range []string{"body.rules[0].conditions[0].value", "body.rules[1].id", "body.rules[1].conditions[0].value", "body.rules[1].exit"} {
		if !strings.Contains(b, `"location":"`+loc+`"`) {
			t.Fatalf("missing %s in %s", loc, b)
		}
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/network/rules", ""); !strings.Contains(b, `"version":1`) || !strings.Contains(b, `"hits":{}`) {
		t.Fatal("invalid rules were stored", b)
	}
	c, b = e.Do(http.MethodPost, "/api/v1/network/rules/test", `{"device":"d1","app":"com.example.tv","host":"video.example.com"}`)
	if c != 200 || !strings.Contains(b, `"rule":"r2"`) || !strings.Contains(b, `"exit":"`+ex.ID+`"`) || !strings.Contains(b, `"source":"rule"`) || !strings.Contains(b, `"index":1`) {
		t.Fatal(c, b)
	}
	if _, b := e.Do(http.MethodPost, "/api/v1/network/rules/test", `{"device":"d1","app":"com.example.mail","host":"x.ads.example"}`); !strings.Contains(b, `"exit":"block"`) {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/rules/test", `{"device":"../d1","app":"com.example.tv","host":"x"}`); c != 422 {
		t.Fatal("bad device", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/network/exits/"+ex.ID, ""); c != 204 {
		t.Fatal("remove")
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/network/rules", ""); !strings.Contains(b, `"r2":"exit"`) {
		t.Fatalf("removed exit not reported: %s", b)
	}
	if _, b := e.Do(http.MethodPost, "/api/v1/network/rules/test", `{"device":"d1","app":"com.example.tv","host":"video.example.com"}`); !strings.Contains(b, `"exit":"block"`) || !strings.Contains(b, `"reason":"exit-missing"`) {
		t.Fatal("removed exit with kill switch did not block", b)
	}
}

func TestExits(t *testing.T) {
	e, _ := setup(t, true)
	c, ex := importExit(t, e, "Home router", key)
	if c != 200 {
		t.Fatal(c)
	}
	if c, b := importExit(t, e, "Copy", key); c != 409 || b.ID != "" {
		t.Fatal("duplicate key imported", c)
	}
	c, other := importExit(t, e, "Office", key2)
	if c != 200 {
		t.Fatal(c)
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/network/exits/"+ex.ID+"/config", ""); strings.Contains(b, "PrivateKey = "+key) || !strings.Contains(b, "(hidden)") {
		t.Fatal("private key leaked")
	}
	body, _ := json.Marshal(map[string]string{"config": wgConf(key)})
	if c, b := e.Do(http.MethodPatch, "/api/v1/network/exits/"+other.ID, string(body)); c != 409 || !strings.Contains(b, "duplicate-key") {
		t.Fatal("replacement with another exit's key", c, b)
	}
	repl := strings.Replace(wgConf(key2), "10.64.0.2/32", "10.70.0.9/32", 1)
	body, _ = json.Marshal(map[string]any{"config": repl, "name": "Office 2"})
	if c, b := e.Do(http.MethodPatch, "/api/v1/network/exits/"+other.ID, string(body)); c != 200 || !strings.Contains(b, "10.70.0.9/32") || !strings.Contains(b, "Office 2") {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodPatch, "/api/v1/network/exits/"+other.ID, `{"config":"junk"}`); c != 422 {
		t.Fatal("junk replacement")
	}
	thePool[t].mu.Lock()
	thePool[t].health = []exits.Health{{ID: other.ID, State: exits.Up, LastHandshake: time.Unix(1765000000, 0), Latency: 42 * time.Millisecond}}
	thePool[t].mu.Unlock()
	if c, _ := e.Do(http.MethodPatch, "/api/v1/network/exits/"+ex.ID, `{"enabled":false}`); c != 200 {
		t.Fatalf("patch %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/network/devices/d1/apps/com.example.tv/exit", `{"exit":"`+other.ID+`"}`); c != 200 {
		t.Fatal(c)
	}
	var list []netapi.ExitView
	c, b := e.Do(http.MethodGet, "/api/v1/network/exits", "")
	if c != 200 || json.Unmarshal([]byte(b), &list) != nil || len(list) != 2 {
		t.Fatal(c, b)
	}
	for _, v := range list {
		if v.ID == other.ID && (v.State != "up" || v.LatencyMs != 42 || v.HandshakeAt == nil || len(v.Routes) != 1 || v.Routes[0].Package != "com.example.tv") {
			t.Fatalf("%+v", v)
		}
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/network/exits/"+other.ID+"/probe", ""); c != 200 || !strings.Contains(b, `"latencyMs":42`) {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/exits/nope/probe", ""); c != 404 {
		t.Fatal("probe unknown", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/network/safety", `{"killSwitch":false,"vpnDns":true,"reconnect":7}`); c != 422 {
		t.Fatal("reconnect 7 accepted")
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/network/safety", `{"killSwitch":false,"vpnDns":true,"reconnect":30}`); c != 200 {
		t.Fatal("safety")
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/exits", `{"name":"x","config":"junk"}`); c != 422 {
		t.Fatal("junk config")
	}
}

func TestProbeWithoutATarget(t *testing.T) {
	e, _ := setup(t, true)
	_, ex := importExit(t, e, "Home", key)
	thePool[t].probe = exits.ErrNoProbe
	if c, b := e.Do(http.MethodPost, "/api/v1/network/exits/"+ex.ID+"/probe", ""); c != 409 || !strings.Contains(b, "no-probe-target") {
		t.Fatal(c, b)
	}
}

func TestProbeWithoutPool(t *testing.T) {
	e, _ := setup(t, false)
	_, ex := importExit(t, e, "Home", key)
	if c, _ := e.Do(http.MethodPost, "/api/v1/network/exits/"+ex.ID+"/probe", ""); c != 503 {
		t.Fatal(c)
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/network/exits", ""); !strings.Contains(b, `"state":"off"`) {
		t.Fatal(b)
	}
}

func TestAppExitTrafficStatus(t *testing.T) {
	e, n := setup(t, false)
	_, ex := importExit(t, e, "Home", key)
	path := "/api/v1/network/devices/d1/apps/com.example.tv/exit"
	if _, b := e.Do(http.MethodGet, path, ""); !strings.Contains(b, `"exit":"default"`) || !strings.Contains(b, `"steered":false`) {
		t.Fatal(b)
	}
	if c, b := e.Do(http.MethodPut, path, `{"exit":"`+ex.ID+`"}`); c != 200 || !strings.Contains(b, `"steered":true`) || !strings.Contains(b, `"effective":"`+ex.ID+`"`) {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodPut, path, `{"exit":"wg-nothere"}`); c != 422 {
		t.Fatal("unknown exit accepted", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/network/devices/d1/apps/bad%20name/exit", `{"exit":"direct"}`); c != 422 {
		t.Fatal("bad package accepted", c)
	}
	if c, b := e.Do(http.MethodPut, path, `{"exit":"default"}`); c != 200 || !strings.Contains(b, `"exit":"default"`) {
		t.Fatal(c, b)
	}
	n.RecordFlow("d1", traffic.Flow{Exit: "direct", ReqSize: 100, RespSize: 900, Rule: "r1"})
	n.RecordFlow("d1", traffic.Flow{Exit: "block"})
	n.Add("d1", ex.ID, 5000)
	c, b := e.Do(http.MethodGet, "/api/v1/network/traffic/today?device=d1", "")
	if c != 200 || !strings.Contains(b, `"total":6000`) || !strings.Contains(b, `"measuredDirectOnlyForRouted":true`) || !strings.Contains(b, `{"exit":"block","bytes":0,"connections":1}`) {
		t.Fatal(c, b)
	}
	if _, b := e.Do(http.MethodGet, "/api/v1/network/rules", ""); !strings.Contains(b, `"hits":{"r1":1}`) {
		t.Fatal(b)
	}
	c, b = e.Do(http.MethodGet, "/api/v1/network/devices/d1/status", "")
	if c != 200 || !strings.Contains(b, `"generation":0`) || !strings.Contains(b, `"warnings":[]`) {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/network/devices/bad!/status", ""); c != 422 {
		t.Fatal("bad device", c)
	}
}

func TestScopes(t *testing.T) {
	e, _ := setup(t, false)
	_, tok, err := e.Auth.CreateAPIToken(context.Background(), "reader", []string{"network.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if c, _ := e.Do(http.MethodGet, "/api/v1/network/dns/stats", ""); c != 200 {
		t.Fatal(c)
	}
	for _, w := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/network/dns/allow", `{"domain":"a.example.com"}`},
		{http.MethodPut, "/api/v1/network/rules", `{"version":0,"default":"direct","rules":[]}`},
		{http.MethodPut, "/api/v1/network/devices/d1/apps/com.example.tv/exit", `{"exit":"direct"}`},
		{http.MethodPost, "/api/v1/network/exits/wg-1/probe", ""},
	} {
		if c, _ := e.Do(w.method, w.path, w.body); c != 403 {
			t.Fatal(w.path, c)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
