package netdata

import (
	"crypto/tls"
	"crypto/x509"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestAServerThatRefusesUsIsSpliced(t *testing.T) {
	devCert, devKey, err := traffic.NewCA("Popcan test CA", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	upCert, upKey, err := traffic.NewCA("private authority", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	up, err := traffic.LoadCA(upCert, upKey, time.Now, 4)
	if err != nil {
		t.Fatal(err)
	}
	upRoots, devRoots := x509.NewCertPool(), x509.NewCertPool()
	upRoots.AppendCertsFromPEM(upCert)
	devRoots.AppendCertsFromPEM(devCert)
	w := startWorld(t, Options{Roots: x509.NewCertPool()})
	w.tlsUp = up
	cfg := testConfig()
	cfg.Listeners = freePorts(t)
	cfg.Mitm = netplan.Mitm{CertPEM: devCert, KeyPEM: devKey, Default: traffic.Always}
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	port := w.p.State().Listeners.Mitm
	w.as(uidFree, liveDst)
	dial := func(roots *x509.CertPool, protos ...string) {
		t.Helper()
		seen := len(w.flows())
		c := tls.Client(w.raw(port), &tls.Config{RootCAs: roots, ServerName: "api.example", NextProtos: protos, MinVersion: tls.VersionTLS12})
		if err := c.Handshake(); err != nil {
			t.Fatal(err)
		}
		if roots == devRoots {
			_, _ = c.Read(make([]byte, 1))
		}
		_ = c.Close()
		eventually(t, "no flow", func() bool { return len(w.flows()) == seen+1 })
	}
	last := func() traffic.Flow { f := w.flows(); return f[len(f)-1] }

	dial(upRoots, "h2")
	if f := last(); f.Decrypted || f.Reason != "default:protocol" {
		t.Fatalf("%+v", f)
	}
	for range 2 {
		dial(devRoots)
		if f := last(); f.Error != "upstream-handshake" {
			t.Fatalf("%+v", f)
		}
	}
	if !w.has(func(e traffic.Event) bool {
		return e.Alert != nil && e.Alert.Upstream && e.Alert.Host == "api.example" && e.Alert.Package == "com.example.free"
	}) {
		t.Fatal("the server does not hear of it")
	}
	dial(upRoots)
	if f := last(); f.Decrypted || f.Reason != "default:upstream" {
		t.Fatalf("%+v", f)
	}
	w.p.pinning.Forget("com.example.free", "api.example")
	cfg.Generation++
	cfg.Mitm.Pins = []netplan.Pin{{Package: "com.example.free", Host: "api.example", Reason: traffic.ReasonUpstream}}
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	dial(upRoots)
	if f := last(); f.Decrypted || f.Reason != "default:upstream" {
		t.Fatalf("%+v", f)
	}
}
