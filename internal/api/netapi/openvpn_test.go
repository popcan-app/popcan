package netapi_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/secrets/memory"
)

func testCA(t *testing.T) string {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca.example.com"}, NotBefore: time.Unix(0, 0), NotAfter: time.Unix(4e9, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestOpenVPNImport(t *testing.T) {
	e, n := setup(t, true)
	profile := "remote vpn.example.com 1194 udp\nauth-user-pass\n<ca>\n" + testCA(t) + "</ca>\n"
	body := func(m map[string]string) string {
		b, _ := json.Marshal(m)
		return string(b)
	}
	const path = "/api/v1/network/exits/openvpn"
	if c, b := e.Do(http.MethodPost, path, body(map[string]string{"name": "Work", "profile": profile, "username": "u", "password": "p"})); c != 503 {
		t.Fatalf("import without Stash %d %s", c, b)
	}
	n.SetSecrets(memory.New())
	if c, b := e.Do(http.MethodPost, path, body(map[string]string{"name": "Work", "profile": profile})); c != 422 || !strings.Contains(b, "username and password") {
		t.Fatalf("import without a login %d %s", c, b)
	}
	if c, b := e.Do(http.MethodPost, path, body(map[string]string{"name": "Work", "profile": profile + "up /bin/sh\n", "username": "u", "password": "p"})); c != 422 || !strings.Contains(b, "unsupported OpenVPN profile") {
		t.Fatalf("import of a script %d %s", c, b)
	}
	c, b := e.Do(http.MethodPost, path, body(map[string]string{"name": "Work", "profile": profile, "username": "user@example.com", "password": "s3cret"}))
	if c != 200 || strings.Contains(b, "s3cret") || !strings.Contains(b, `"kind":"openvpn"`) || !strings.Contains(b, `"login":true`) {
		t.Fatalf("import %d %s", c, b)
	}
	var ex network.Exit
	_ = json.Unmarshal([]byte(b), &ex)
	if c, b := e.Do(http.MethodPatch, "/api/v1/network/exits/"+ex.ID, `{"password":"new-pass!"}`); c != 200 || strings.Contains(b, "new-pass!") {
		t.Fatalf("password change %d %s", c, b)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/network/exits/"+ex.ID+"/config", ""); c != 200 || strings.Contains(b, "new-pass!") || !strings.Contains(b, "remote vpn.example.com 1194 udp") {
		t.Fatalf("config %d %s", c, b)
	}
}
