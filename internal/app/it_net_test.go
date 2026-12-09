//go:build it

package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/net/dns/dnsmessage"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"

	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/api/netapi"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/store"
)

const tunnelName = "inside.popcan.test"

var tunnelAddr = netip.MustParseAddr("10.9.0.1")

func wgKey(t *testing.T) (priv, pub []byte) {
	t.Helper()
	priv = make([]byte, 32)
	_, _ = rand.Read(priv)
	priv[0] &= 248
	priv[31] = priv[31]&127 | 64
	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		t.Fatal(err)
	}
	return priv, pub
}

func serve(ln net.Listener, f func(net.Conn)) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = c.Close() }()
			_ = c.SetDeadline(time.Now().Add(30 * time.Second))
			f(c)
		}()
	}
}

func echo(c net.Conn) { _, _ = io.Copy(c, c) }

func answerDNS(c net.Conn) {
	for {
		var n uint16
		if binary.Read(c, binary.BigEndian, &n) != nil {
			return
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		var m dnsmessage.Message
		if m.Unpack(b) != nil || len(m.Questions) != 1 {
			return
		}
		q := m.Questions[0]
		r := dnsmessage.Message{Header: dnsmessage.Header{ID: m.ID, Response: true, RecursionAvailable: true}, Questions: m.Questions}
		switch {
		case !strings.EqualFold(q.Name.String(), tunnelName+"."):
			r.RCode = dnsmessage.RCodeNameError
		case q.Type == dnsmessage.TypeA:
			r.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: 1}, Body: &dnsmessage.AResource{A: tunnelAddr.As4()}}}
		}
		out, err := r.Pack()
		if err != nil {
			return
		}
		if _, err := c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(out))), out...)); err != nil {
			return
		}
	}
}

func tunnel(t *testing.T) (conf string, dev *device.Device) {
	t.Helper()
	clientPriv, clientPub := wgKey(t)
	peerPriv, peerPub := wgKey(t)
	tun, tnet, err := netstack.CreateNetTUN([]netip.Addr{tunnelAddr}, nil, 1420)
	if err != nil {
		t.Fatal(err)
	}
	dev = device.NewDevice(tun, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	t.Cleanup(dev.Close)
	if err := dev.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=0\npublic_key=%s\nallowed_ip=10.9.0.2/32\n", hex.EncodeToString(peerPriv), hex.EncodeToString(clientPub))); err != nil {
		t.Fatal(err)
	}
	if err := dev.Up(); err != nil {
		t.Fatal(err)
	}
	for port, f := range map[uint16]func(net.Conn){7: echo, 53: answerDNS} {
		ln, err := tnet.ListenTCPAddrPort(netip.AddrPortFrom(tunnelAddr, port))
		if err != nil {
			t.Fatal(err)
		}
		go serve(ln, f)
	}
	text, _ := dev.IpcGet()
	_, rest, _ := strings.Cut(text, "listen_port=")
	port, _, _ := strings.Cut(rest, "\n")
	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = 10.9.0.2/32\nDNS = %s\n\n[Peer]\nPublicKey = %s\nEndpoint = 127.0.0.1:%s\nAllowedIPs = 0.0.0.0/0\nPersistentKeepalive = 5\n",
		b64(clientPriv), tunnelAddr, b64(peerPub), port), dev
}

type outside struct {
	addr     string
	tcp, udp atomic.Int64
}

func (o *outside) hits() [2]int64 { return [2]int64{o.tcp.Load(), o.udp.Load()} }

func listenOutside(t *testing.T, addr string, ports ...int) *outside {
	t.Helper()
	o := &outside{addr: addr}
	for _, p := range ports {
		at := net.JoinHostPort(addr, strconv.Itoa(p))
		ln, err := net.Listen("tcp", at)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go serve(ln, func(c net.Conn) { o.tcp.Add(1); echo(c) })
		pc, err := net.ListenPacket("udp", at)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = pc.Close() })
		go func() {
			b := make([]byte, 2048)
			for {
				n, from, err := pc.ReadFrom(b)
				if errors.Is(err, net.ErrClosed) {
					return
				}
				if err == nil {
					o.udp.Add(1)
					_, _ = pc.WriteTo(b[:n], from)
				}
			}
		}()
	}
	return o
}

func (s *itServer) probeNet(t *testing.T, id string, targets ...string) map[string]string {
	t.Helper()
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	since := time.Now().UnixMilli() - 5000
	prefix := "PROBE net " + run + " "
	if err := s.a.Fleet.Do(t.Context(), id, func(c *deviceapi.Client) error {
		return c.Call(t.Context(), "display.launch", map[string]any{"display": 0, "package": probe, "uri": "popcanprobe://run?" + url.Values{"id": {run}, "net": {strings.Join(targets, ",")}}.Encode()}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	eventually(t, "probe "+strings.Join(targets, ","), time.Duration(len(targets)*15+60)*time.Second, func() bool {
		var l deviceapi.Logs
		if err := s.a.Fleet.Do(t.Context(), id, func(c *deviceapi.Client) error {
			var err error
			l, err = c.LogsRead(t.Context(), deviceapi.LogQuery{Package: probe, Tags: []string{"PopcanProbe"}, Since: since, Max: 1000})
			return err
		}); err != nil {
			return false
		}
		done := false
		for _, e := range l.Entries {
			rest, ok := strings.CutPrefix(e.Message, prefix)
			if !ok {
				continue
			}
			if rest == "done" {
				done = true
			} else if target, res, ok := strings.Cut(rest, " "); ok {
				out[target] = res
			}
		}
		return done
	})
	t.Logf("probe: %v", out)
	return out
}

func restartSidecar(t *testing.T, id string) {
	t.Helper()
	sock := os.Getenv("POPCAN_IT_DOCKER_SOCKET")
	if sock == "" {
		sock = "/var/run/docker.sock"
	}
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://docker/containers/popcan-"+id+"-sidecar/restart?t=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("restart the sidecar: %s", res.Status)
	}
}

func TestITRoutedApp(t *testing.T) {
	sidecarImage, apkPath, outsideAddr := os.Getenv("POPCAN_IT_SIDECAR_IMAGE"), os.Getenv("POPCAN_IT_PROBE_APK"), os.Getenv("POPCAN_IT_OUTSIDE_ADDR")
	if sidecarImage == "" || apkPath == "" || outsideAddr == "" {
		t.Skip("POPCAN_IT_SIDECAR_IMAGE, POPCAN_IT_PROBE_APK and POPCAN_IT_OUTSIDE_ADDR (an address of this host outside Docker's subnets) are needed")
	}
	apk, err := os.ReadFile(apkPath)
	if err != nil {
		t.Fatal(err)
	}
	out := listenOutside(t, outsideAddr, 443, 3478, 19302)
	ctx := t.Context()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	setup, err := a.Auth.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := a.Auth.Setup(ctx, setup, "Owner", "correct horse battery", "")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	s := &itServer{a: a, url: srv.URL, tok: tok}
	for k, v := range map[string]string{
		"devices.sidecarImage":  sidecarImage,
		"devices.image":         os.Getenv("POPCAN_IT_DEVICE_IMAGE"),
		"devices.network":       "popcan-it",
		"devices.uplinkNetwork": "popcan-it-uplink",
	} {
		if v != "" {
			s.ok(t, http.MethodPut, "/api/v1/settings/"+k, `{"value":`+strconv.Quote(v)+`}`, nil)
		}
	}
	var d fleet.Device
	s.ok(t, http.MethodPost, "/api/v1/devices", `{"name":"IT routes","kind":"phone","start":true}`, &d)
	t.Cleanup(func() { _ = a.Fleet.Delete(context.Background(), d.ID) })
	s.awake(t, d.ID)

	dev, nw := "/api/v1/devices/"+d.ID, "/api/v1/network"
	exitPath := nw + "/devices/" + d.ID + "/apps/" + probe + "/exit"
	install := func(t *testing.T) {
		t.Helper()
		if code, b := s.do(t, http.MethodPut, "/api/v1/devices/shared/files/content?path=%2Fprobe.apk&overwrite=true", apk, nil); code != http.StatusOK {
			t.Fatalf("upload: %d %s", code, b)
		}
		var up filesapi.InstallUpload
		s.ok(t, http.MethodPost, "/api/v1/devices/shared/files/install", `{"path":"/probe.apk","toDevice":"`+d.ID+`"}`, &up)
		var r devicesapi.InstallResult
		s.ok(t, http.MethodPost, dev+"/packages", `{"uploads":["`+up.Upload+`"]}`, &r)
		if !r.Installed || r.Package != probe {
			t.Fatalf("%+v", r)
		}
	}
	applied := func(t *testing.T, what string) {
		t.Helper()
		var st netapi.ApplyStatus
		end := time.Now().Add(3 * time.Minute)
		for calm := 0; calm < 3; time.Sleep(2 * time.Second) {
			s.ok(t, http.MethodGet, nw+"/devices/"+d.ID+"/status", "", &st)
			if st.Error == "" && st.Generation > 0 && st.Applied == st.Generation {
				calm++
			} else {
				calm = 0
			}
			if time.Now().After(end) {
				t.Fatalf("%s is not applied: %+v", what, st)
			}
		}
		t.Logf("%s: %+v", what, st)
	}
	route := func(t *testing.T) (string, deviceapi.NetState) {
		t.Helper()
		var st deviceapi.NetState
		if err := a.Fleet.Do(ctx, d.ID, func(c *deviceapi.Client) error {
			var err error
			st, err = c.NetState(ctx)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(st.Apps, func(n deviceapi.NetApp) bool { return n.Package == probe || slices.Contains(n.Packages, probe) })
		if i < 0 {
			return "", st
		}
		return st.Apps[i].Route, st
	}
	direct := func(proto string, port int) string {
		return proto + ":" + net.JoinHostPort(out.addr, strconv.Itoa(port))
	}
	inside := "tcp:" + netip.AddrPortFrom(tunnelAddr, 7).String()
	attack := []string{direct("udp", 443), direct("udp", 3478), direct("udp", 19302), direct("tcp", 443)}
	noLeak := func(t *testing.T, what string) {
		t.Helper()
		before := out.hits()
		for target, res := range s.probeNet(t, d.ID, attack...) {
			if strings.HasPrefix(res, "ok") {
				t.Errorf("%s: %s answered %s", what, target, res)
			}
		}
		if after := out.hits(); after != before {
			t.Errorf("%s: the app reached the outside directly, tcp and udp hits %v, before %v", what, after, before)
		}
	}

	install(t)
	applied(t, "the first plan")
	for target, res := range s.probeNet(t, d.ID, attack...) {
		if !strings.HasPrefix(res, "ok:probe") {
			t.Fatalf("a direct app must reach the outside, %s gave %s", target, res)
		}
	}

	conf, peer := tunnel(t)
	var e network.Exit
	s.ok(t, http.MethodPost, nw+"/exits", `{"name":"IT tunnel","config":`+strconv.Quote(conf)+`}`, &e)
	state := func(want string, limit time.Duration) {
		t.Helper()
		eventually(t, "the exit is "+want, limit, func() bool {
			var all []netapi.ExitView
			s.ok(t, http.MethodGet, nw+"/exits", "", &all)
			return slices.ContainsFunc(all, func(v netapi.ExitView) bool { return v.ID == e.ID && v.State == want })
		})
	}
	state("up", 2*time.Minute)
	s.ok(t, http.MethodPut, exitPath, `{"exit":"`+e.ID+`"}`, nil)
	applied(t, "the app's exit")

	through := func(t *testing.T) {
		t.Helper()
		got := s.probeNet(t, d.ID, inside, "dns:"+tunnelName)
		if got[inside] != "ok:probe" {
			t.Errorf("TCP through the exit: %q", got[inside])
		}
		if got["dns:"+tunnelName] != "ok:"+tunnelAddr.String() {
			t.Errorf("DNS through the exit: %q", got["dns:"+tunnelName])
		}
	}
	t.Run("device state", func(t *testing.T) {
		r, st := route(t)
		if r != "popcan" {
			t.Errorf("the app is on route %q", r)
		}
		for _, r := range st.Routes {
			if r.UDP != 0 {
				t.Errorf("route with udp: %+v", r)
			}
		}
	})
	t.Run("through the exit", through)
	t.Run("no udp and nothing direct", func(t *testing.T) { noLeak(t, "routed") })
	t.Run("sidecar restart", func(t *testing.T) {
		restartSidecar(t, d.ID)
		s.awake(t, d.ID)
		noLeak(t, "right after the restart")
		applied(t, "the plan after the restart")
		noLeak(t, "after the restart")
		through(t)
	})
	t.Run("fresh install", func(t *testing.T) {
		s.ok(t, http.MethodDelete, dev+"/packages/"+probe, "", nil)
		applied(t, "the plan without the app")
		install(t)
		installed := time.Now()
		for range 3 {
			noLeak(t, "launched "+time.Since(installed).Round(time.Millisecond).String()+" after the install")
		}
		applied(t, "the plan with the app again")
		noLeak(t, "reinstalled")
		through(t)
	})
	t.Run("install after the choice was stored", func(t *testing.T) {
		s.ok(t, http.MethodDelete, dev+"/packages/"+probe, "", nil)
		applied(t, "the plan without the app")
		s.ok(t, http.MethodPut, exitPath, `{"exit":"direct"}`, nil)
		applied(t, "a direct choice for the missing app")
		stores := false
		if err := a.Fleet.Do(ctx, d.ID, func(c *deviceapi.Client) error {
			if stores = c.Hello().Has("pendingChoices"); !stores {
				return nil
			}
			loose := "direct"
			_, err := c.NetAppsSet(ctx, []deviceapi.NetAppChoice{{Package: probe, Route: &loose}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if r, _ := route(t); stores && r != "direct" {
			t.Errorf("the missing app's leftover choice is %q", r)
		}
		s.ok(t, http.MethodPut, exitPath, `{"exit":"`+e.ID+`"}`, nil)
		applied(t, "the exit for the missing app")
		if r, _ := route(t); stores && r != "popcan" {
			t.Errorf("the missing app's stored choice is %q", r)
		}
		install(t)
		installed := time.Now()
		for range 3 {
			noLeak(t, "launched "+time.Since(installed).Round(time.Millisecond).String()+" after the install")
		}
		applied(t, "the plan with the app again")
		noLeak(t, "installed")
		through(t)
	})
	t.Run("exit down", func(t *testing.T) {
		if err := peer.Down(); err != nil {
			t.Fatal(err)
		}
		noLeak(t, "the exit just went down")
		state("down", 6*time.Minute)
		noLeak(t, "the exit is down")
	})
	t.Run("exit removed", func(t *testing.T) {
		s.ok(t, http.MethodDelete, nw+"/exits/"+e.ID, "", nil)
		applied(t, "the plan without the exit")
		noLeak(t, "the exit is removed")
	})
	t.Run("direct again", func(t *testing.T) {
		s.ok(t, http.MethodPut, exitPath, `{"exit":"direct"}`, nil)
		applied(t, "the app is direct")
		for target, res := range s.probeNet(t, d.ID, attack...) {
			if !strings.HasPrefix(res, "ok:probe") {
				t.Errorf("%s gave %s", target, res)
			}
		}
	})
}
