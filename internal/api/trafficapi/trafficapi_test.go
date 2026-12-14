package trafficapi_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/trafficapi"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestTrafficAPI(t *testing.T) {
	e := apitest.New(t)
	n, err := network.New(context.Background(), e.Store.Q, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	trafficapi.Register(e.API, n)
	e.Start()
	e.Owner()
	base := "/api/v1/traffic"
	if c, _ := e.Do(http.MethodPut, base+"/policies/com.example.shop", `{"mode":"task","consent":false}`); c != 204 {
		t.Fatalf("put %d", c)
	}
	if c, _ := e.Do(http.MethodPut, base+"/policies/com.example.shop@10", `{"mode":"never"}`); c != 204 {
		t.Fatalf("put profile %d", c)
	}
	if c, _ := e.Do(http.MethodPut, base+"/policies/bad", `{"mode":"task"}`); c != 422 {
		t.Fatalf("bad pkg %d", c)
	}
	if c, _ := e.Do(http.MethodPost, base+"/windows", `{"package":"com.example.shop","minutes":5}`); c != 409 {
		t.Fatalf("no consent %d", c)
	}
	_, _ = e.Do(http.MethodPut, base+"/policies/com.example.shop", `{"mode":"task","consent":true}`)
	c, b := e.Do(http.MethodPost, base+"/windows", `{"package":"com.example.shop","minutes":5}`)
	if c != 200 || !strings.Contains(b, `"w1"`) {
		t.Fatalf("open %d %s", c, b)
	}
	if _, b := e.Do(http.MethodGet, base+"/policies", ""); !strings.Contains(b, `"task"`) {
		t.Fatal(b)
	}
	if _, b := e.Do(http.MethodGet, base+"/capture/com.example.other", ""); !strings.Contains(b, `"state":"restart"`) || !strings.Contains(b, `"own":false`) {
		t.Fatal("an app without a choice follows the default", b)
	}
	if _, b := e.Do(http.MethodGet, base+"/capture/com.example.shop@10", ""); !strings.Contains(b, `"state":"owner-off"`) || !strings.Contains(b, `"own":true`) {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodPut, base+"/policies/com.example.other", `{"mode":"never"}`); c != 204 {
		t.Fatalf("never %d", c)
	}
	if _, b := e.Do(http.MethodGet, base+"/capture/com.example.other", ""); !strings.Contains(b, `"state":"owner-off"`) || !strings.Contains(b, `"own":true`) {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodPut, base+"/policies/com.example.other", `{"mode":"default"}`); c != 204 {
		t.Fatalf("default %d", c)
	}
	if _, b := e.Do(http.MethodGet, base+"/capture/com.example.other", ""); !strings.Contains(b, `"own":false`) {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodDelete, base+"/windows/w1", ""); c != 204 {
		t.Fatalf("close %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, base+"/windows/w1", ""); c != 404 {
		t.Fatalf("close again %d", c)
	}
	id := n.Ring.Add(traffic.Flow{Host: "api.example.com", RespBody: []byte(`{"ok":true}`)})
	n.Ring.Add(traffic.Flow{Package: "com.example.other", Host: "other.example.com"})
	if _, b := e.Do(http.MethodGet, base+"/flows?package=com.example.other", ""); !strings.Contains(b, "other.example.com") || strings.Contains(b, "api.example.com") {
		t.Fatal(b)
	}
	n.Ring.Add(traffic.Flow{Host: "vpn.example.com", Exit: "home", Rule: "r1"})
	if _, b := e.Do(http.MethodGet, base+"/flows?exit=home&rule=r1", ""); !strings.Contains(b, "vpn.example.com") || strings.Contains(b, "api.example.com") {
		t.Fatal(b)
	}
	if _, b := e.Do(http.MethodGet, base+"/flows?exit=direct", ""); !strings.Contains(b, "api.example.com") || strings.Contains(b, "vpn.example.com") {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodGet, base+"/flows?rule="+strings.Repeat("r", 33), ""); c != 422 {
		t.Fatalf("long rule %d", c)
	}
	if _, b := e.Do(http.MethodGet, base+"/flows/1", ""); !strings.Contains(b, `\"ok\"`) || id != 1 {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodGet, base+"/flows/999", ""); c != 404 {
		t.Fatalf("missing flow %d", c)
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(`{"promo":"coffee"}`))
	_ = zw.Close()
	zid := n.Ring.Add(traffic.Flow{Host: "api.example.com", RespHead: map[string]string{"Content-Encoding": "gzip"}, RespBody: gz.Bytes()})
	if _, b := e.Do(http.MethodGet, fmt.Sprintf("%s/flows/%d", base, zid), ""); !strings.Contains(b, `coffee`) || !strings.Contains(b, `"binary":false`) {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodDelete, base+"/flows", ""); c != 204 {
		t.Fatal("clear")
	}
	n.Pins.Alert("com.example.shop", "pinned.example.com", 48)
	n.Pins.Alert("com.example.shop", "pinned.example.com", 48)
	if _, b := e.Do(http.MethodGet, base+"/pins", ""); !strings.Contains(b, "pinned.example.com") {
		t.Fatal(b)
	}
	if c, _ := e.Do(http.MethodDelete, base+"/pins?package=com.example.shop&host=pinned.example.com", ""); c != 204 || n.Pins.Pinned("com.example.shop", "pinned.example.com") {
		t.Fatal("forget pin")
	}
	_, b1 := e.Do(http.MethodGet, base+"/ca", "")
	_, b2 := e.Do(http.MethodPost, base+"/ca", "")
	if !strings.Contains(b1, "BEGIN CERTIFICATE") || b1 == b2 {
		t.Fatal("ca")
	}
}
