package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

const routes = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
	"eth1\t00001EAC\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\t0\t0\n" +
	"eth0\t00000000\t010011AC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n"

func TestOnlyThisHostIsAProxy(t *testing.T) {
	t.Parallel()
	read := func(string) ([]byte, error) { return []byte(routes), nil }
	inside := func(string) (os.FileInfo, error) { return nil, nil }
	outside := func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	container, host := hostProxy(read, inside), hostProxy(read, outside)
	blind := hostProxy(func(string) ([]byte, error) { return nil, errors.New("no routes") }, inside)
	for _, tt := range []struct {
		addr                   string
		container, host, blind bool
	}{
		{"127.0.0.1", true, true, true},
		{"::1", true, true, true},
		{"172.17.0.1", true, false, false},
		{"172.17.0.9", false, false, false},
		{"172.30.0.1", false, false, false},
		{"192.0.2.7", false, false, false},
		{"0.0.0.0", false, false, false},
	} {
		a := netip.MustParseAddr(tt.addr)
		if container(a) != tt.container || host(a) != tt.host || blind(a) != tt.blind {
			t.Errorf("%s: %v %v %v", tt.addr, container(a), host(a), blind(a))
		}
	}
}

func FuzzDefaultGateway(f *testing.F) {
	f.Add(routes)
	f.Add("eth0 00000000 zz 0 0 0 0 00000000")
	f.Fuzz(func(t *testing.T, s string) {
		if g := defaultGateway(s); g.IsValid() && !g.Is4() {
			t.Fatal(g)
		}
	})
}

func TestForgedHeadersNeitherEvadeTheLimitNorMakeAnAddressSecure(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	link, err := a.Auth.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	h, base := a.Handler(), "http://192.0.2.10:8080"
	send := func(peer, client, path string, body map[string]string) *http.Response {
		t.Helper()
		b, _ := json.Marshal(body)
		r := httptest.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, base+path, strings.NewReader(string(b)))
		r.RemoteAddr = peer
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-For", client)
		r.Header.Set("X-Forwarded-Proto", "https")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		_, _ = io.Copy(io.Discard, w.Result().Body)
		return w.Result()
	}
	cookie := func(res *http.Response) *http.Cookie {
		t.Helper()
		if res.StatusCode != http.StatusOK || len(res.Cookies()) != 1 {
			t.Fatal(res.StatusCode, len(res.Cookies()))
		}
		return res.Cookies()[0]
	}
	const password = "correct horse battery"
	if cookie(send("203.0.113.9:1", "198.51.100.1", "/api/v1/session/setup", map[string]string{"token": link, "name": "Me", "password": password})).Secure {
		t.Error("a visitor made a plain address secure")
	}
	sign := func(peer, client, password string) *http.Response {
		return send(peer, client, "/api/v1/session/password", map[string]string{"password": password})
	}
	tooLongToHash, last := strings.Repeat("é", 600), 0
	for i := range 21 {
		last = sign("203.0.113.9:1", "198.51.100."+string(rune('0'+i%10)), tooLongToHash).StatusCode
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("forged addresses evade the limit: %d", last)
	}
	if !cookie(sign("127.0.0.1:1", "198.51.100.1", password)).Secure {
		t.Error("the proxy of this host is not believed")
	}
	if err := a.Settings.Set(ctx, "server.origin", "https://panel.example"); err != nil {
		t.Fatal(err)
	}
	base = "http://panel.example"
	if !cookie(sign("192.0.2.7:1", "", password)).Secure {
		t.Error("the owner's own https address is not secure")
	}
}
