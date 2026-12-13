package netdata

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestReplayGoesTheAppsWay(t *testing.T) {
	var cookie string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie = r.Header.Get("Cookie")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	cert, key, err := traffic.NewCA("Popcan test CA", func() time.Time { return noon })
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.Mitm = netplan.Mitm{CertPEM: cert, KeyPEM: key, Apps: []netplan.Decrypt{
		{Package: "com.example.free", Mode: traffic.Always}, {Package: "com.example.bank", Mode: traffic.Always},
	}, Windows: []netplan.Window{}, Pins: []netplan.Pin{}}
	w := newWorld(t, cfg)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	w.p.o.Roots = roots
	world := w.p.o.Dial
	w.p.o.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "198.51.100.30:443" {
			w.mu.Lock()
			w.dials = append(w.dials, network+" "+addr)
			w.mu.Unlock()
			return net.Dial("tcp", srv.Listener.Addr().String())
		}
		return world(ctx, network, addr)
	}
	req := func(uid int, pkg, dst string) traffic.ReplayRequest {
		return traffic.ReplayRequest{UID: uid, Package: pkg, Dst: dst, Host: "example.com", Method: "GET", URL: "https://example.com/orders/42", Header: map[string]string{"Cookie": "sid=1"}}
	}

	f, err := w.p.Replay(t.Context(), req(uidFree, "com.example.free", "198.51.100.30:443"))
	if err != nil || f.Status != 200 || string(f.RespBody) != `{"ok":true}` || !f.Replay || f.Exit != routing.ExitDirect || cookie != "sid=1" {
		t.Fatalf("%+v %v", f, err)
	}
	if len(w.flows()) != 0 {
		t.Fatal("a replay is returned to the server, not emitted")
	}

	_, _ = w.p.Replay(t.Context(), req(uidBank, "com.example.bank", "198.51.100.30:443"))
	if c := w.connects(); len(c) != 1 || c[0].exit != "wg-home" || c[0].target != "198.51.100.30:443" {
		t.Fatalf("the bank's replay leaves through its exit: %+v", c)
	}

	w.dialed()
	f, err = w.p.Replay(t.Context(), req(uidFree, "com.example.free", "172.30.0.5:443"))
	if err != nil || f.Exit != routing.ExitBlock || f.Error != traffic.ReplayBlocked || f.Status != 0 || len(w.dialed()) != 0 {
		t.Fatalf("guarded destinations stay closed: %+v %v", f, err)
	}

	for name, c := range map[string]struct {
		r    traffic.ReplayRequest
		want error
	}{
		"other app's uid": {req(uidFree, "com.example.bank", "198.51.100.30:443"), traffic.ErrReplayRefused},
		"not decrypted":   {req(uidShop, "com.example.shop", "198.51.100.30:443"), ErrReplayAgain},
		"post": {func() traffic.ReplayRequest {
			r := req(uidFree, "com.example.free", "198.51.100.30:443")
			r.Method = "POST"
			return r
		}(), traffic.ErrReplayRequest},
	} {
		if _, err := w.p.Replay(t.Context(), c.r); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := newWorld(t, netplan.Sidecar{}).p.Replay(t.Context(), req(uidFree, "com.example.free", "198.51.100.30:443")); !errors.Is(err, ErrNoConfig) {
		t.Fatalf("before a config: %v", err)
	}
}
