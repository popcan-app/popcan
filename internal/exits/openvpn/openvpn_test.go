package openvpn

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/exitstest"
	"github.com/popcan-app/popcan/internal/routing"
)

var target = peerAddr + ":7"

var caPEM = sync.OnceValue(func() string {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca.example.com"}, NotBefore: time.Unix(0, 0), NotAfter: time.Unix(4e9, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
})

func spec(t testing.TB, id, host string) exits.Spec {
	t.Helper()
	o, err := routing.ParseOpenVPN("client\ndev tun\nremote " + host + " 1194 udp\nauth-user-pass\nremote-cert-tls server\n<ca>\n" + caPEM() + "</ca>\n")
	if err != nil {
		t.Fatal(err)
	}
	return exits.Spec{ID: id, Kind: exits.KindOpenVPN, OpenVPN: o, Login: exits.Login{Username: fakeUser, Password: fakePass}}
}

func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "ov")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func newPool(t *testing.T, o Options) *Pool {
	t.Helper()
	if o.Binary == "" {
		o.Binary = self(t)
	}
	if o.Self == "" {
		o.Self = self(t)
	}
	if o.Dir == "" {
		o.Dir = shortDir(t)
	}
	if o.Tick == 0 {
		o.Tick = 50 * time.Millisecond
	}
	p := New(o)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func TestConformance(t *testing.T) {
	exitstest.Run(t, func(t *testing.T) exitstest.Harness {
		return exitstest.Harness{
			Pool:     newPool(t, Options{}),
			Spec:     func(t *testing.T, id string) exits.Spec { return spec(t, id, "vpn.example.com") },
			DeadSpec: func(t *testing.T, id string) exits.Spec { return spec(t, id, "dead.example") },
			Target:   target,
		}
	})
}

func waitHealth(t *testing.T, p *Pool, id string, ok func(exits.Health) bool) exits.Health {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		for _, h := range p.Health() {
			if h.ID == id && ok(h) {
				return h
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: health never matched: %+v", id, p.Health())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSetupErrorsAreOff(t *testing.T) {
	noLogin := spec(t, "nologin", "vpn.example.com")
	noLogin.Login = exits.Login{}
	badLogin := spec(t, "badlogin", "vpn.example.com")
	badLogin.Login.Password = "a\nb"
	p := newPool(t, Options{})
	if err := p.Apply(t.Context(), []exits.Spec{noLogin, badLogin}); err != nil {
		t.Fatal(err)
	}
	for _, h := range p.Health() {
		if h.State != exits.Off || h.Error != "login" {
			t.Fatalf("health %+v", h)
		}
	}
	if _, err := p.Dial(t.Context(), "nologin", "tcp", target); !errors.Is(err, exits.ErrDown) {
		t.Fatalf("dial: %v", err)
	}

	missing := New(Options{Binary: "", Self: self(t), Dir: shortDir(t)})
	missing.o.Binary = ""
	t.Cleanup(func() { _ = missing.Close() })
	if err := missing.Apply(t.Context(), []exits.Spec{spec(t, "a", "vpn.example.com")}); err != nil {
		t.Fatal(err)
	}
	if hs := missing.Health(); len(hs) != 1 || hs[0].State != exits.Off || hs[0].Error != "openvpn-missing" {
		t.Fatalf("health %+v", hs)
	}
}

func TestAuthFailureIsDownAndRetriedWithBackoff(t *testing.T) {
	s := spec(t, "a", "vpn.example.com")
	s.Login.Password = "wrong"
	p := newPool(t, Options{})
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	waitHealth(t, p, "a", func(h exits.Health) bool { return h.State == exits.Down && h.Error == "auth" })
	p.mu.Lock()
	tun := p.tunnels["a"]
	p.mu.Unlock()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tun.mu.Lock()
		f := tun.failures
		tun.mu.Unlock()
		if f >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no retries")
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.Login.Password = fakePass
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
}

func TestExitedProcessIsRestarted(t *testing.T) {
	p := newPool(t, Options{})
	if err := p.Apply(t.Context(), []exits.Spec{spec(t, "a", "exit.example")}); err != nil {
		t.Fatal(err)
	}
	waitHealth(t, p, "a", func(h exits.Health) bool { return h.State == exits.Down && h.Error == "exited" })
	p.mu.Lock()
	tun := p.tunnels["a"]
	p.mu.Unlock()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tun.mu.Lock()
		f := tun.failures
		tun.mu.Unlock()
		if f >= 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("never restarted")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestLinkReplacedAfterRestart(t *testing.T) {
	p := newPool(t, Options{})
	if err := p.Apply(t.Context(), []exits.Spec{spec(t, "a", "restart.example")}); err != nil {
		t.Fatal(err)
	}
	first := waitHealth(t, p, "a", func(h exits.Health) bool { return h.State == exits.Up })
	waitHealth(t, p, "a", func(h exits.Health) bool {
		return h.State == exits.Up && h.LastHandshake.After(first.LastHandshake)
	})
	c, err := p.Dial(t.Context(), "a", "tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	exitstest.Echo(t, c)
	_ = c.Close()
}

func TestDroppedLinkRefusesAndNeverFallsBack(t *testing.T) {
	p := newPool(t, Options{DownAfter: time.Hour})
	if err := p.Apply(t.Context(), []exits.Spec{spec(t, "a", "drop.example")}); err != nil {
		t.Fatal(err)
	}
	waitHealth(t, p, "a", func(h exits.Health) bool { return h.State == exits.Up })
	waitHealth(t, p, "a", func(h exits.Health) bool { return h.State != exits.Up })
	if _, err := p.Dial(t.Context(), "a", "tcp", target); !errors.Is(err, exits.ErrDown) {
		t.Fatalf("dial after the tunnel dropped: %v", err)
	}
	if _, err := p.Probe(t.Context(), "a"); !errors.Is(err, exits.ErrDown) {
		t.Fatalf("probe: %v", err)
	}
}

func TestDialTargets(t *testing.T) {
	p := newPool(t, Options{})
	if err := p.Apply(t.Context(), []exits.Spec{spec(t, "a", "vpn.example.com")}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
	for _, addr := range []string{"[2001:db8::1]:443", "127.0.0.1:80", "0.0.0.0:80", "224.0.0.1:80", "10.8.0.1:0", "[::ffff:127.0.0.1]:80"} {
		if c, err := p.Dial(t.Context(), "a", "tcp", addr); err == nil {
			_ = c.Close()
			t.Fatalf("%s dialed", addr)
		}
	}
	c, err := p.Dial(t.Context(), "a", "tcp4", "[::ffff:10.8.0.1]:7")
	if err != nil {
		t.Fatal(err)
	}
	exitstest.Echo(t, c)
	_ = c.Close()
}

func TestRuntimeFilesArePrivateAndRemoved(t *testing.T) {
	dir := shortDir(t)
	p := newPool(t, Options{Dir: dir})
	if err := p.Apply(t.Context(), []exits.Spec{spec(t, "a", "vpn.example.com")}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
	runs, _ := filepath.Glob(filepath.Join(dir, "popcan-ovpn-*"))
	if len(runs) != 1 {
		t.Fatalf("runs %v", runs)
	}
	st, err := os.Stat(runs[0])
	if err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v %v", st, err)
	}
	for _, f := range []string{configName, authName} {
		st, err := os.Stat(filepath.Join(runs[0], f))
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v %v", f, st, err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(runs[0], configName))
	if strings.Contains(string(b), fakePass) {
		t.Fatal("password in the profile")
	}
	if err := p.Apply(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if left, _ := filepath.Glob(filepath.Join(dir, "popcan-ovpn-*")); len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("runtime directory left behind")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestHostileSpecsRefused(t *testing.T) {
	p := newPool(t, Options{})
	good := spec(t, "a", "vpn.example.com")
	inject := good
	inject.OpenVPN.Remotes = []routing.OpenVPNRemote{{Host: "vpn.example.com\nup /bin/sh", Port: 1194, Proto: "udp"}}
	cipher := good
	cipher.OpenVPN.Cipher = "AES\nplugin /x.so"
	x509 := good
	x509.OpenVPN.VerifyX509Name = "a\" \nup /bin/sh"
	noCA := good
	noCA.OpenVPN.CA = ""
	wrongKind := good
	wrongKind.Kind = exits.KindWireGuard
	ca := good
	ca.OpenVPN.CA = caPEM() + "</ca>\nup /bin/sh\n<ca>\n"
	for name, s := range map[string]exits.Spec{"remote": inject, "cipher": cipher, "x509": x509, "no ca": noCA, "kind": wrongKind, "ca": ca} {
		if err := p.Apply(t.Context(), []exits.Spec{s}); !errors.Is(err, exits.ErrSpec) {
			t.Fatalf("%s accepted: %v", name, err)
		}
	}
	if len(p.Health()) != 0 {
		t.Fatal("a refused spec was applied")
	}
}

func TestRender(t *testing.T) {
	s := spec(t, "a", "vpn.example.com")
	text := render(s.OpenVPN, "/run/x", true)
	for _, want := range []string{"dev-node \"unix:/run/x/" + ChildName + "\"\n", "script-security 2\n", "dns-updown disable\n", "auth-user-pass \"/run/x/login\"\n", "remote vpn.example.com 1194 udp\n", "ping-restart 60\n"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if fingerprint(s) == fingerprint(spec(t, "a", "vpn2.example.com")) {
		t.Fatal("fingerprint ignores the profile")
	}
	other := s
	other.Login.Password = "x"
	if fingerprint(s) == fingerprint(other) {
		t.Fatal("fingerprint ignores the login")
	}
	if !safeDir("/tmp") || safeDir("/tmp/a b") || safeDir(`/tmp/"`) {
		t.Fatal("safeDir")
	}
}
