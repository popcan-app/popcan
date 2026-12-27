package network

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/fake"
	"github.com/popcan-app/popcan/internal/exits/mux"
	"github.com/popcan-app/popcan/internal/exits/openvpn"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store/db"
)

func testCA(t *testing.T) (string, string) {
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
	kd, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))
}

type countingSecrets struct {
	*memory.Store
	deleted []string
}

func (c *countingSecrets) Delete(ctx context.Context, id string) error {
	c.deleted = append(c.deleted, id)
	return c.Store.Delete(ctx, id)
}

func TestOpenVPNExits(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	ca, key := testCA(t)
	login := "client\ndev tun\nremote vpn.example.com 443 tcp\nauth-user-pass\ndhcp-option DNS 10.8.0.1\n<ca>\n" + ca + "</ca>\n"
	if _, err := s.ImportOpenVPN(ctx, "Work", login, "user@example.com", "pw"); !errors.Is(err, ErrSecrets) {
		t.Fatalf("import without Stash: %v", err)
	}
	sec := &countingSecrets{Store: memory.New()}
	s.SetSecrets(sec)
	if _, err := s.ImportOpenVPN(ctx, "Work", login, "", ""); !errors.Is(err, ErrLogin) {
		t.Fatalf("import without a login: %v", err)
	}
	if _, err := s.ImportOpenVPN(ctx, "Work", login, "user@example.com", "a\nb"); !errors.Is(err, ErrLogin) {
		t.Fatalf("import with a bad password: %v", err)
	}
	if _, err := s.ImportOpenVPN(ctx, "Work", "remote vpn.example.com\nup /bin/sh\n", "u", "p"); !errors.Is(err, routing.ErrOpenVPNUnsupported) {
		t.Fatalf("import of a script: %v", err)
	}
	e, err := s.ImportOpenVPN(ctx, "Work", login, "user@example.com", "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if e.Kind != exits.KindOpenVPN || !strings.HasPrefix(e.ID, "ov-") || e.Endpoint != "vpn.example.com:443" || !e.Login || e.Username != "user@example.com" || len(e.DNS) != 1 || len(e.Addresses) != 0 {
		t.Fatalf("exit %+v", e)
	}
	rows, err := s.q.ListVPNExits(ctx)
	if err != nil || len(rows) != 1 || strings.Contains(rows[0].Config, "s3cret") {
		t.Fatalf("password stored outside Stash: %v %v", rows, err)
	}
	specs, err := s.ExitSpecs(ctx)
	if err != nil || len(specs) != 1 || specs[0].Login != (exits.Login{Username: "user@example.com", Password: "s3cret"}) || specs[0].OpenVPN.Remotes[0].Port != 443 {
		t.Fatalf("specs %+v %v", specs, err)
	}

	user := "other@example.com"
	if _, err := s.ChangeExit(ctx, e.ID, ExitChange{Username: &user}); err != nil {
		t.Fatal(err)
	}
	specs, _ = s.ExitSpecs(ctx)
	if specs[0].Login != (exits.Login{Username: user, Password: "s3cret"}) {
		t.Fatalf("username change lost the password: %+v", specs[0].Login)
	}
	pw := "new-pass!"
	if _, err := s.ChangeExit(ctx, e.ID, ExitChange{Password: &pw}); err != nil {
		t.Fatal(err)
	}
	specs, _ = s.ExitSpecs(ctx)
	if specs[0].Login.Password != "new-pass!" {
		t.Fatalf("password not replaced: %+v", specs[0].Login)
	}
	text, err := s.ExitConfig(ctx, e.ID)
	if err != nil || strings.Contains(text, "new-pass!") || !strings.Contains(text, "remote vpn.example.com 443 tcp") {
		t.Fatalf("config %q %v", text, err)
	}

	certProfile := "client\nremote vpn.example.com\n<ca>\n" + ca + "</ca>\n<cert>\n" + ca + "</cert>\n<key>\n" + key + "</key>\n"
	if _, err := s.ChangeExit(ctx, e.ID, ExitChange{Config: &certProfile}); err != nil {
		t.Fatal(err)
	}
	if len(sec.deleted) != 1 {
		t.Fatalf("login kept after it was no longer needed: %v", sec.deleted)
	}
	text, _ = s.ExitConfig(ctx, e.ID)
	if strings.Contains(text, "PRIVATE KEY") {
		t.Fatal("private key shown")
	}
	if _, err := s.ChangeExit(ctx, e.ID, ExitChange{Config: &login}); !errors.Is(err, ErrLogin) {
		t.Fatalf("switch to a login profile without one: %v", err)
	}
	wgText := wg(testKey)
	w, err := s.ImportWireGuard(ctx, "Home", wgText)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeExit(ctx, w.ID, ExitChange{Username: &user}); !errors.Is(err, routing.ErrConfig) {
		t.Fatalf("login on a WireGuard exit: %v", err)
	}
	if _, err := s.ChangeExit(ctx, e.ID, ExitChange{Config: &wgText}); err == nil {
		t.Fatal("a WireGuard config replaced an OpenVPN profile")
	}

	inline := "remote vpn.example.com\n<ca>\n" + ca + "</ca>\n<auth-user-pass>\ninline@example.com\ninlinepw\n</auth-user-pass>\n"
	e2, err := s.ImportOpenVPN(ctx, "Inline", inline, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveExit(ctx, e2.ID); err != nil {
		t.Fatal(err)
	}
	if len(sec.deleted) != 2 {
		t.Fatalf("login left in Stash after remove: %v", sec.deleted)
	}
	if _, err := sec.Value(ctx, sec.deleted[1], "t"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("secret still there: %v", err)
	}
}

func bulkyCA(t *testing.T) string {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for n := 1200; n < 2000; n += 5 {
		tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca.example.com"}, NotBefore: time.Unix(0, 0), NotAfter: time.Unix(4e9, 0)}
		for i := range n {
			tpl.DNSNames = append(tpl.DNSNames, "h"+strconv.Itoa(i)+".example.com")
		}
		der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
		if err != nil {
			t.Fatal(err)
		}
		line := base64.StdEncoding.EncodeToString(der)
		if len(line) > 32300 && len(line) < 32650 {
			return "-----BEGIN CERTIFICATE-----\n" + line + "\n-----END CERTIFICATE-----\n"
		}
	}
	t.Fatal("no certificate of the wanted size")
	return ""
}

func TestOpenVPNPoolRefusalKeepsOtherExits(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	s.SetSecrets(memory.New())
	ov := openvpn.New(openvpn.Options{})
	t.Cleanup(func() { _ = ov.Close() })
	s.SetExitValidator(mux.New(map[string]exits.Pool{exits.KindOpenVPN: ov, exits.KindWireGuard: fake.New()}))

	bulky := "remote vpn.example.com\nauth-user-pass\n<ca>\n" + bulkyCA(t) + "</ca>\n"
	o, err := routing.ParseOpenVPN(bulky)
	if err != nil {
		t.Fatalf("the parser must accept the profile: %v", err)
	}
	if _, err := s.ImportOpenVPN(ctx, "Bulky", bulky, "user@example.com", "pw"); !errors.Is(err, routing.ErrOpenVPN) {
		t.Fatalf("import of a profile the pool refuses: %v", err)
	}
	ca, _ := testCA(t)
	good := "remote vpn.example.com\nauth-user-pass\n<ca>\n" + ca + "</ca>\n"
	e, err := s.ImportOpenVPN(ctx, "Good", good, "user@example.com", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeExit(ctx, e.ID, ExitChange{Config: &bulky}); !errors.Is(err, routing.ErrOpenVPN) {
		t.Fatalf("change to a profile the pool refuses: %v", err)
	}
	w, err := s.ImportWireGuard(ctx, "Home", wg(testKey))
	if err != nil {
		t.Fatal(err)
	}

	b, _ := json.Marshal(openvpnConfig{OpenVPN: o})
	if err := s.q.PutVPNExit(ctx, db.PutVPNExitParams{ID: "ov-000000000000", Name: "Saved earlier", Kind: exits.KindOpenVPN, Config: string(b), Enabled: 1, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	specs, err := s.ExitSpecs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, sp := range specs {
		ids = append(ids, sp.ID)
	}
	if len(ids) != 2 || !slices.Contains(ids, e.ID) || !slices.Contains(ids, w.ID) {
		t.Fatalf("specs %v", ids)
	}
}

func TestPlaceOfAnExit(t *testing.T) {
	s, _ := newService(t)
	ctx := t.Context()
	e, err := s.ImportWireGuard(ctx, "Home", wg(testKey))
	if err != nil || e.Country != "" || e.Tags == nil || len(e.Tags) != 0 {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err = s.ChangeExit(ctx, e.ID, ExitChange{Country: new("DE"), Tags: &[]string{"shop", "bank", "shop"}}); err != nil || e.Country != "DE" || strings.Join(e.Tags, ",") != "bank,shop" {
		t.Fatalf("%+v %v", e, err)
	}
	for name, ch := range map[string]ExitChange{"country": {Country: new("de")}, "tag": {Tags: &[]string{"No spaces"}}, "many": {Tags: &[]string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}}} {
		if _, err := s.ChangeExit(ctx, e.ID, ch); !errors.Is(err, ErrPlace) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if e, err = s.ChangeExit(ctx, e.ID, ExitChange{Name: new("Home two")}); err != nil || e.Country != "DE" || len(e.Tags) != 2 {
		t.Fatalf("a rename lost the place: %+v %v", e, err)
	}
	if e, err = s.ChangeExit(ctx, e.ID, ExitChange{Country: new(""), Tags: &[]string{}}); err != nil || e.Country != "" || len(e.Tags) != 0 {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestOneVPNMoreIsRefusedBeforeAllStop(t *testing.T) {
	s, _ := newService(t)
	ctx := t.Context()
	l := machinetest.NewLines()
	l.SetExits(machines.Exit{Machine: "m_attic", Name: "Attic"})
	s.SetMachines(l)
	conf := func(n int) string {
		key := make([]byte, 32)
		key[0], key[31] = byte(n+1), 64
		k := base64.StdEncoding.EncodeToString(key)
		return "[Interface]\nPrivateKey = " + k + "\nAddress = 10.64.0.2/32\n[Peer]\nPublicKey = " + testKey + "\nEndpoint = 192.0.2.80:51820\nAllowedIPs = 0.0.0.0/0\n"
	}
	last := ""
	for n := range exits.MaxExits - 1 {
		e, err := s.ImportWireGuard(ctx, "VPN", conf(n))
		if err != nil {
			t.Fatal(n, err)
		}
		last = e.ID
	}
	if specs, err := s.ExitSpecs(ctx); err != nil || len(specs) != exits.MaxExits || exits.Check(specs) != nil {
		t.Fatal(len(specs), err)
	}
	if _, err := s.ImportWireGuard(ctx, "VPN", conf(100)); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	if _, err := s.UpdateExit(ctx, last, nil, new(false), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportWireGuard(ctx, "VPN", conf(100)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateExit(ctx, last, nil, new(true), nil); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
}
