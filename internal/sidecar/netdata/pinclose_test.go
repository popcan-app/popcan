package netdata

import (
	"crypto/tls"
	"crypto/x509"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestPinnerClosingAfterTheHandshakeIsSpliced(t *testing.T) {
	devCert, devKey, err := traffic.NewCA("Popcan test CA", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	upCert, upKey, err := traffic.NewCA("upstream", time.Now)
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
	w := startWorld(t, Options{Roots: upRoots})
	w.tlsUp = up
	cfg := testConfig()
	cfg.Listeners = freePorts(t)
	cfg.Mitm = netplan.Mitm{CertPEM: devCert, KeyPEM: devKey, Default: traffic.Always}
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	port := w.p.State().Listeners.Mitm
	w.as(uidFree, liveDst)
	for i := range 2 {
		c := tls.Client(w.raw(port), &tls.Config{RootCAs: devRoots, ServerName: "store.example", MinVersion: tls.VersionTLS12})
		if err := c.Handshake(); err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
		eventually(t, "no flow for the closed connection", func() bool { return len(w.flows()) == i+1 })
		if f := w.flows()[i]; !f.Decrypted || f.Error != "client-closed" || f.Package != "com.example.free" {
			t.Fatalf("%+v", f)
		}
	}
	if !w.p.pinning.Pinned("d1", "com.example.free", "store.example") {
		t.Fatal("not pinned")
	}
	if !w.has(func(e traffic.Event) bool {
		return e.Alert != nil && e.Alert.Closed && e.Alert.Host == "store.example" && e.Alert.Package == "com.example.free"
	}) {
		t.Fatal("no closed alert reported to the server")
	}
	c := tls.Client(w.raw(port), &tls.Config{RootCAs: upRoots, ServerName: "store.example", MinVersion: tls.VersionTLS12})
	if err := c.Handshake(); err != nil {
		t.Fatal("pinned host still decrypted:", err)
	}
	_ = c.Close()
	eventually(t, "no spliced flow", func() bool { return len(w.flows()) == 3 })
	if f := w.flows()[2]; f.Decrypted {
		t.Fatalf("%+v", f)
	}

	cfg.Generation++
	cfg.Mitm.Pins = []netplan.Pin{{Package: "com.example.free", Host: "store.example"}}
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if !w.p.pinning.Pinned("d1", "com.example.free", "store.example") {
		t.Fatal("pushed pin dropped")
	}
	cfg.Generation++
	cfg.Mitm.Pins = nil
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if w.p.pinning.Pinned("d1", "com.example.free", "store.example") {
		t.Fatal("pin the server forgot is still held")
	}
	c = tls.Client(w.raw(port), &tls.Config{RootCAs: devRoots, ServerName: "store.example", MinVersion: tls.VersionTLS12})
	if err := c.Handshake(); err != nil {
		t.Fatal("forgotten pin not decrypted again:", err)
	}
	_ = c.Close()
}

func TestUnconfirmedLocalPinsExpireOnApply(t *testing.T) {
	w := startWorld(t, Options{})
	cfg := testConfig()
	cfg.Listeners = freePorts(t)
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	w.p.pinning.Closed("d1", "com.example.free", "fresh.example")
	w.p.pinning.Closed("d1", "com.example.free", "fresh.example")
	cfg.Generation++
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if !w.p.pinning.Pinned("d1", "com.example.free", "fresh.example") {
		t.Fatal("a pin the server has not heard of yet was dropped")
	}
	w.mu.Lock()
	w.clock = w.clock.Add(2 * time.Minute)
	w.mu.Unlock()
	cfg.Generation++
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if w.p.pinning.Pinned("d1", "com.example.free", "fresh.example") {
		t.Fatal("a local pin the server never listed is kept")
	}
}
