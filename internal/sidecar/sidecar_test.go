package sidecar_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/sidecar"
)

const token = "pcs_test_token_0123456789abcdefghijklmnop"

func fakeDialer(srv *deviceapitest.Server) sidecar.Dialer {
	return sidecar.DialerFunc(func(_ context.Context, s sidecar.Socket) (net.Conn, error) {
		switch s {
		case sidecar.SocketDevice:
			return srv.Pipe(), nil
		case sidecar.SocketPackages:
			return srv.UploadPipe(), nil
		}
		return nil, sidecar.ErrUnsupported
	})
}

func start(t *testing.T, s *sidecar.Server) *httptest.Server {
	t.Helper()
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(hs.Close)
	return hs
}

func TestEndToEnd(t *testing.T) {
	dev := deviceapitest.New(deviceapitest.Default())
	hs := start(t, &sidecar.Server{Token: token, Dialer: fakeDialer(dev)})
	c, err := sidecar.NewClient(hs.URL, token, hs.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	h, err := c.Health(ctx)
	if err != nil || !h.OK || !h.Device {
		t.Fatal(h, err)
	}
	hello, err := c.Hello(ctx)
	if err != nil || !hello.Has("ui") {
		t.Fatal(hello, err)
	}
	dc, err := c.Dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer dc.Close()
	ds, err := dc.Displays(ctx)
	if err != nil || len(ds) != 1 {
		t.Fatal(ds, err)
	}
	f, err := dc.Screenshot(ctx, 0, 1200)
	if err != nil || len(f.PNG) == 0 {
		t.Fatal(err)
	}
	res, err := c.Upload(ctx, deviceapi.UploadHeader{ID: "game", Name: "game.apk", Size: 6}, strings.NewReader("abcdef"))
	if err != nil || res.Size != 6 {
		t.Fatal(res, err)
	}
	if _, err := dc.Install(ctx, deviceapi.InstallRequest{Uploads: []string{"game"}}); err != nil {
		t.Fatal(err)
	}
}

func TestAuth(t *testing.T) {
	dev := deviceapitest.New(deviceapitest.Default())
	hs := start(t, &sidecar.Server{Token: token, Dialer: fakeDialer(dev)})
	for _, h := range []string{"", "Bearer", "Bearer wrong", "Basic " + token, "Bearer " + token + "x", "bearer " + token} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, hs.URL+"/v1/health", nil)
		if h != "" {
			req.Header.Set("Authorization", h)
		}
		res, err := hs.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%q: %d", h, res.StatusCode)
		}
	}
	c, _ := sidecar.NewClient(hs.URL, strings.Repeat("x", 40), hs.Client())
	if _, err := c.Dial(t.Context()); !errors.Is(err, sidecar.ErrUnauthorized) {
		t.Fatal(err)
	}
	short := start(t, &sidecar.Server{Token: "short", Dialer: fakeDialer(dev)})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, short.URL+"/v1/health", nil)
	req.Header.Set("Authorization", "Bearer short")
	res, _ := short.Client().Do(req)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatal("a short configured token must never authorize")
	}
}

func TestTunnelLimit(t *testing.T) {
	dev := deviceapitest.New(deviceapitest.Default())
	hs := start(t, &sidecar.Server{Token: token, Dialer: fakeDialer(dev), MaxTunnels: 1})
	c, _ := sidecar.NewClient(hs.URL, token, hs.Client())
	first, err := c.Dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Dial(t.Context()); !errors.Is(err, sidecar.ErrBusy) {
		t.Fatalf("second tunnel: %v", err)
	}
	_ = first.Close()
}

func TestUploadLimits(t *testing.T) {
	dev := deviceapitest.New(deviceapitest.Default())
	hs := start(t, &sidecar.Server{Token: token, Dialer: fakeDialer(dev), MaxUpload: 4})
	c, _ := sidecar.NewClient(hs.URL, token, hs.Client())
	if _, err := c.Upload(t.Context(), deviceapi.UploadHeader{ID: "a", Size: 5}, strings.NewReader("12345")); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	for _, q := range []string{"?id=../x", "?id=a&name=a%2Fb", ""} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, hs.URL+"/v1/packages/uploads"+q, strings.NewReader("123"))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := hs.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: %d", q, res.StatusCode)
		}
	}
}

func TestDeviceDown(t *testing.T) {
	down := sidecar.DialerFunc(func(context.Context, sidecar.Socket) (net.Conn, error) { return nil, errors.New("refused") })
	hs := start(t, &sidecar.Server{Token: token, Dialer: down})
	c, _ := sidecar.NewClient(hs.URL, token, hs.Client())
	h, err := c.Health(t.Context())
	if err != nil || h.Device {
		t.Fatal(h, err)
	}
	if _, err := c.Hello(t.Context()); !errors.Is(err, sidecar.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := c.Dial(t.Context()); !errors.Is(err, sidecar.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestNewClientValidates(t *testing.T) {
	for _, e := range []string{"", "ftp://example.test", "http://", "::"} {
		if _, err := sidecar.NewClient(e, token, nil); !errors.Is(err, sidecar.ErrBadEndpoint) {
			t.Fatal(e)
		}
	}
	if _, err := sidecar.NewClient("http://example.test:7300", "short", nil); !errors.Is(err, sidecar.ErrBadEndpoint) {
		t.Fatal("short token")
	}
}

func TestReadTokenAndFlags(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "token")
	if _, err := sidecar.ReadToken(p); !errors.Is(err, sidecar.ErrToken) {
		t.Fatal(err)
	}
	_ = os.WriteFile(p, []byte("short\n"), 0o600)
	if _, err := sidecar.ReadToken(p); !errors.Is(err, sidecar.ErrToken) {
		t.Fatal(err)
	}
	_ = os.WriteFile(p, []byte(token+"\n"), 0o600)
	if got, err := sidecar.ReadToken(p); err != nil || got != token {
		t.Fatal(err)
	}
	cfg, err := sidecar.ParseFlags([]string{"-listen", "127.0.0.1:0", "-token-file", p}, os.Stderr)
	if err != nil || cfg.Listen != "127.0.0.1:0" || cfg.TokenFile != p {
		t.Fatal(cfg, err)
	}
}

func TestAbstractDialerRefusesUnknownSockets(t *testing.T) {
	if _, err := (sidecar.AbstractDialer{}).Dial(t.Context(), "popcan.net"); err == nil {
		t.Fatal("unknown socket dialled")
	}
}

func TestPeerPin(t *testing.T) {
	dev := deviceapitest.New(deviceapitest.Default())
	hs := start(t, &sidecar.Server{Token: token, Dialer: fakeDialer(dev)})
	c, err := sidecar.NewClient(hs.URL, token, hs.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	h, err := c.Health(ctx)
	if err != nil || h.PeerUID == nil || *h.PeerUID != 10026 {
		t.Fatal(h, err)
	}
	pinned := c.WithPeer(10026)
	if uid, ok := pinned.Peer(); !ok || uid != 10026 {
		t.Fatal(uid, ok)
	}
	if _, ok := c.Peer(); ok {
		t.Fatal("WithPeer changed the original client")
	}
	dc, err := pinned.Dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = dc.Close()

	impostor := uint32(10099)
	dev.Update(func(s *deviceapitest.State) { s.SocketUID = &impostor })
	if _, err := pinned.Dial(ctx); !errors.Is(err, sidecar.ErrPeer) {
		t.Fatalf("dial: %v", err)
	}
	if _, err := pinned.Hello(ctx); !errors.Is(err, sidecar.ErrPeer) {
		t.Fatalf("hello: %v", err)
	}
	if _, err := pinned.Health(ctx); !errors.Is(err, sidecar.ErrPeer) {
		t.Fatalf("health: %v", err)
	}
	if _, err := pinned.Upload(ctx, deviceapi.UploadHeader{ID: "game", Name: "game.apk", Size: 3}, strings.NewReader("abc")); !errors.Is(err, sidecar.ErrPeer) {
		t.Fatalf("upload: %v", err)
	}

	dev.Update(func(s *deviceapitest.State) { s.SocketUID = nil })
	if _, err := pinned.Dial(ctx); !errors.Is(err, sidecar.ErrPeer) {
		t.Fatalf("unknown peer: %v", err)
	}

	for _, q := range []string{"abc", "-1", "4294967296"} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, hs.URL+"/v1/hello?peer="+q, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := hs.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("peer=%s: %d", q, res.StatusCode)
		}
	}
}

func TestSideSockets(t *testing.T) {
	uid := uint32(10026)
	opened := make(chan sidecar.Socket, 4)
	d := sidecar.DialerFunc(func(_ context.Context, s sidecar.Socket) (net.Conn, error) {
		a, b := net.Pipe()
		opened <- s
		go func() {
			defer b.Close()
			line := make([]byte, 128)
			n, _ := b.Read(line)
			_, _ = b.Write([]byte(`{"ok":true,"echo":` + strconv.Itoa(n) + "}\n"))
			_, _ = b.Write([]byte{0, 0, 0, 1, 0x67})
		}()
		return &deviceapitest.PeerPipe{Conn: a, UID: &uid}, nil
	})
	hs := start(t, &sidecar.Server{Token: token, Dialer: d})
	c, err := sidecar.NewClient(hs.URL, token, hs.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, name := range []string{"screen", "files", "logs", "appdata", "camera.feed", "audio"} {
		conn, err := c.WithPeer(uid).Socket(ctx, name)
		if err != nil {
			t.Fatal(name, err)
		}
		if _, err := conn.Write([]byte("{\"display\":0}\n")); err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(conn)
		if err != nil && !errors.Is(err, io.EOF) {
			t.Fatal(name, err)
		}
		if !bytes.HasSuffix(got, []byte{0, 0, 0, 1, 0x67}) || !bytes.HasPrefix(got, []byte(`{"ok":true,"echo":14}`)) {
			t.Fatalf("%s: %q", name, got)
		}
		_ = conn.Close()
		if s := <-opened; string(s) != "popcan."+name {
			t.Fatalf("%s opened %s", name, s)
		}
	}
	if _, err := c.Socket(ctx, "device"); !errors.Is(err, sidecar.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := c.WithPeer(uid+1).Socket(ctx, "screen"); !errors.Is(err, sidecar.ErrPeer) {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, hs.URL+"/v1/sockets/web", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := hs.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatal(res.StatusCode)
	}
}
