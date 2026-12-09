package ddns

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/acme"
)

type fakeCA struct {
	t      *testing.T
	now    func() time.Time
	lookup func(name string) []string
	life   time.Duration

	mu     sync.Mutex
	key    *ecdsa.PrivateKey
	root   *x509.Certificate
	nonce  int
	serial int64
	thumb  string
	orders int
	valid  map[int]bool
	leaf   []byte
	refuse string
	host   string
	mux    *http.ServeMux
}

const caBase = "https://ca.test"

func newCA(t *testing.T, now func() time.Time, lookup func(string) []string) *fakeCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test ca"}, NotBefore: now().Add(-time.Hour), NotAfter: now().Add(10 * 365 * 24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := x509.ParseCertificate(der)
	c := &fakeCA{t: t, now: now, lookup: lookup, life: 90 * 24 * time.Hour, key: key, root: root, serial: 1, valid: map[int]bool{}, mux: http.NewServeMux()}
	c.mux.HandleFunc("GET /directory", c.directory)
	c.mux.HandleFunc("HEAD /nonce", func(http.ResponseWriter, *http.Request) {})
	c.mux.HandleFunc("POST /account", c.account)
	c.mux.HandleFunc("POST /order", c.newOrder)
	c.mux.HandleFunc("POST /order/{n}", c.order)
	c.mux.HandleFunc("POST /authz/{n}", c.authz)
	c.mux.HandleFunc("POST /chal/{n}", c.challenge)
	c.mux.HandleFunc("POST /finalize/{n}", c.finalize)
	c.mux.HandleFunc("POST /cert/{n}", c.cert)
	return c
}

func (c *fakeCA) pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(c.root)
	return p
}

func (c *fakeCA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nonce++
	w.Header().Set("Replay-Nonce", "n"+strconv.Itoa(c.nonce))
	if c.refuse != "" && strings.HasPrefix(r.URL.Path, c.refuse) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"type":"urn:ietf:params:acme:error:unauthorized","detail":"no"}`)
		return
	}
	c.mux.ServeHTTP(w, r)
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (c *fakeCA) directory(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]any{
		"newNonce": caBase + "/nonce", "newAccount": caBase + "/account", "newOrder": caBase + "/order",
		"revokeCert": caBase + "/revoke", "keyChange": caBase + "/key", "meta": map[string]string{"termsOfService": caBase + "/terms"},
	})
}

func jws(r *http.Request) (header, payload []byte) {
	var b struct{ Protected, Payload string }
	_ = json.NewDecoder(r.Body).Decode(&b)
	header, _ = base64.RawURLEncoding.DecodeString(b.Protected)
	payload, _ = base64.RawURLEncoding.DecodeString(b.Payload)
	return header, payload
}

func (c *fakeCA) account(w http.ResponseWriter, r *http.Request) {
	head, _ := jws(r)
	var h struct{ JWK struct{ X, Y string } }
	_ = json.Unmarshal(head, &h)
	x, _ := base64.RawURLEncoding.DecodeString(h.JWK.X)
	y, _ := base64.RawURLEncoding.DecodeString(h.JWK.Y)
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), slices.Concat([]byte{4}, x, y))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	thumb, _ := acme.JWKThumbprint(crypto.PublicKey(pub))
	code := http.StatusCreated
	if c.thumb == thumb {
		code = http.StatusOK
	}
	c.thumb = thumb
	w.Header().Set("Location", caBase+"/account/1")
	reply(w, code, map[string]any{"status": "valid"})
}

func (c *fakeCA) orderDoc(n string) map[string]any {
	i, _ := strconv.Atoi(n)
	status := "pending"
	if c.valid[i] {
		status = "ready"
	}
	return map[string]any{"status": status, "authorizations": []string{caBase + "/authz/" + n}, "finalize": caBase + "/finalize/" + n}
}

func (c *fakeCA) newOrder(w http.ResponseWriter, r *http.Request) {
	_, raw := jws(r)
	var o struct{ Identifiers []struct{ Value string } }
	_ = json.Unmarshal(raw, &o)
	if len(o.Identifiers) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	c.orders++
	c.host = o.Identifiers[0].Value
	n := strconv.Itoa(c.orders)
	w.Header().Set("Location", caBase+"/order/"+n)
	reply(w, http.StatusCreated, c.orderDoc(n))
}

func (c *fakeCA) order(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, c.orderDoc(r.PathValue("n")))
}

func (c *fakeCA) authzDoc(n string) map[string]any {
	i, _ := strconv.Atoi(n)
	status := "pending"
	if ok, seen := c.valid[i]; ok {
		status = "valid"
	} else if seen {
		status = "invalid"
	}
	return map[string]any{
		"status": status, "identifier": map[string]string{"type": "dns", "value": c.host},
		"challenges": []map[string]string{
			{"type": "http-01", "url": caBase + "/chal/x", "token": "t", "status": "pending"},
			{"type": "dns-01", "url": caBase + "/chal/" + n, "token": "token-" + n, "status": "pending"},
		},
	}
}

func (c *fakeCA) authz(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, c.authzDoc(r.PathValue("n")))
}

func (c *fakeCA) challenge(w http.ResponseWriter, r *http.Request) {
	n := r.PathValue("n")
	i, _ := strconv.Atoi(n)
	sum := sha256.Sum256([]byte("token-" + n + "." + c.thumb))
	want := base64.RawURLEncoding.EncodeToString(sum[:])
	name, _, _ := strings.Cut(c.host, ".")
	c.valid[i] = slices.Contains(c.lookup(name), want)
	reply(w, http.StatusOK, map[string]string{"type": "dns-01", "url": caBase + "/chal/" + n, "token": "token-" + n, "status": "processing"})
}

func (c *fakeCA) finalize(w http.ResponseWriter, r *http.Request) {
	_, raw := jws(r)
	var f struct{ CSR string }
	_ = json.Unmarshal(raw, &f)
	der, _ := base64.RawURLEncoding.DecodeString(f.CSR)
	csr, err := x509.ParseCertificateRequest(der)
	if err != nil || csr.CheckSignature() != nil || len(csr.DNSNames) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	c.serial++
	tpl := &x509.Certificate{SerialNumber: big.NewInt(c.serial), DNSNames: csr.DNSNames, NotBefore: c.now().Add(-time.Minute), NotAfter: c.now().Add(c.life), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	c.leaf, err = x509.CreateCertificate(rand.Reader, tpl, c.root, csr.PublicKey, c.key)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	n := r.PathValue("n")
	doc := c.orderDoc(n)
	doc["status"], doc["certificate"] = "valid", caBase+"/cert/"+n
	reply(w, http.StatusOK, doc)
}

func (c *fakeCA) cert(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/pem-certificate-chain")
	_ = pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: c.leaf})
	_ = pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: c.root.Raw})
}
