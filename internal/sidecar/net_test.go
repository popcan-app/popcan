package sidecar_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/sidecar/netdata"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func netConfig(t *testing.T, gen uint64) netplan.Sidecar {
	t.Helper()
	return netplan.Sidecar{
		Version: netplan.Version, Generation: gen, Device: "d1", Location: "UTC",
		Listeners: netplan.Listeners{TCP: freePort(t), DNS: freePort(t), RouteDNS: freePort(t), Mitm: freePort(t)},
		Egress:    netplan.Egress{Addr: "192.0.2.10:7320", Token: strings.Repeat("e", 40)},
		Rules:     routing.Rules{Default: routing.ExitDirect, Rules: []routing.Rule{}},
		DNS:       netplan.DNS{Upstreams: []netplan.Upstream{{Protocol: "system"}}},
	}
}

func netServer(t *testing.T) (*sidecar.Server, *sidecar.Client, *httptest.Server) {
	t.Helper()
	s := &sidecar.Server{Token: token}
	plane := netdata.New(netdata.Options{Emit: s.Emit, Loopback: []netip.Addr{netip.MustParseAddr("127.0.0.1")}})
	t.Cleanup(func() { _ = plane.Close() })
	s.Net = plane
	hs := start(t, s)
	c, err := sidecar.NewClient(hs.URL, token, hs.Client())
	if err != nil {
		t.Fatal(err)
	}
	return s, c, hs
}

func put(t *testing.T, hs *httptest.Server, path string, body []byte, hdr map[string]string) int {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, hs.URL+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := hs.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestPutNet(t *testing.T) {
	_, c, hs := netServer(t)
	ctx := t.Context()
	st, err := c.NetState(ctx)
	if err != nil || st.Generation != 0 {
		t.Fatal(st, err)
	}
	cfg := netConfig(t, 7)
	if a, err := c.PutNet(ctx, cfg); err != nil || a.Generation != 7 {
		t.Fatal(a, err)
	}
	if a, err := c.PutNet(ctx, cfg); err != nil || a.Generation != 7 {
		t.Fatal("re-apply", a, err)
	}
	old := cfg
	old.Generation = 6
	if _, err := c.PutNet(ctx, old); !errors.Is(err, netplan.ErrStale) {
		t.Fatal(err)
	}
	st, err = c.NetState(ctx)
	if err != nil || st.Generation != 7 || st.Listeners != cfg.Listeners {
		t.Fatal(st, err)
	}
	good, _ := netplan.Encode(cfg)
	for name, body := range map[string][]byte{
		"unknown field": append(bytes.TrimSuffix(good, []byte("}")), []byte(`,"evil":1}`)...),
		"trailing":      append(bytes.Clone(good), []byte(` {}`)...),
		"version":       bytes.Replace(good, []byte(`"version":1`), []byte(`"version":2`), 1),
		"empty":         nil,
		"not json":      []byte("version=1"),
	} {
		if code := put(t, hs, "/v1/net", body, nil); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", name, code)
		}
	}
	huge := append(bytes.Clone(good), bytes.Repeat([]byte(" "), netplan.MaxConfig)...)
	if code := put(t, hs, "/v1/net", huge, nil); code != http.StatusRequestEntityTooLarge {
		t.Fatal(code)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, hs.URL+"/v1/net", bytes.NewReader(good))
	res, _ := hs.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatal("config accepted without a token")
	}
}

func TestPutBlocklist(t *testing.T) {
	_, c, hs := netServer(t)
	ctx := t.Context()
	body := []byte("ads.example\n")
	sum := sha256.Sum256(body)
	ref := netplan.BlocklistRef{ID: "ads", SHA256: hex.EncodeToString(sum[:])}
	if err := c.PutBlocklist(ctx, netplan.BlocklistRef{ID: "ads", SHA256: strings.Repeat("0", 64)}, bytes.NewReader(body)); err == nil {
		t.Fatal("hash mismatch accepted")
	}
	if err := c.PutBlocklist(ctx, netplan.BlocklistRef{ID: "../x", SHA256: ref.SHA256}, bytes.NewReader(body)); err == nil {
		t.Fatal("bad id accepted")
	}
	if code := put(t, hs, "/v1/net/blocklists/porn", body, map[string]string{sidecar.HeaderSHA256: ref.SHA256}); code != http.StatusBadRequest {
		t.Fatal(code)
	}
	if code := put(t, hs, "/v1/net/blocklists/ads", body, nil); code != http.StatusBadRequest {
		t.Fatal("missing hash", code)
	}
	if err := c.PutBlocklist(ctx, ref, bytes.NewReader(body)); err != nil {
		t.Fatal(err)
	}
	st, err := c.NetState(ctx)
	if err != nil || len(st.Blocklists) != 1 || st.Blocklists[0] != ref {
		t.Fatal(st, err)
	}
}

func TestNetUnavailable(t *testing.T) {
	hs := start(t, &sidecar.Server{Token: token})
	c, _ := sidecar.NewClient(hs.URL, token, hs.Client())
	if _, err := c.PutNet(t.Context(), netConfig(t, 1)); err == nil {
		t.Fatal("applied without a data plane")
	}
	if st, err := c.NetState(t.Context()); err != nil || st.Generation != 0 {
		t.Fatal(st, err)
	}
}
