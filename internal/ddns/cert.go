package ddns

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/acme"

	"github.com/popcan-app/contracts/dns"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	accountFile  = "account.key"
	certExt      = ".pem"
	maxCertFile  = 1 << 20
	maxChain     = 8
	pemKey       = "PRIVATE KEY"
	pemCert      = "CERTIFICATE"
	certRetry    = time.Hour
	certRetryMax = 24 * time.Hour
	certForced   = 15 * time.Minute
	certSoon     = 5 * time.Minute
)

var (
	errNoCert    = errors.New("ddns: no valid certificate")
	errDirectory = errors.New("ddns: invalid ACME directory")
	errTXT       = errors.New("ddns: the challenge record was not accepted")
	errACME      = errors.New("ddns: the certificate authority refused")
	errCAOffline = errors.New("ddns: the certificate authority is unreachable")
	errStore     = errors.New("ddns: certificate not stored")
)

func hostOf(name string) string { return name + "." + dns.Domain }

type certs struct{ dir string }

func (c certs) path(name string) string { return filepath.Join(c.dir, name+certExt) }

func (c certs) write(path string, raw []byte) error {
	if c.dir == "" {
		return errStore
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return errStore
	}
	f, err := os.CreateTemp(c.dir, ".tmp-")
	if err != nil {
		return errStore
	}
	tmp := f.Name()
	_, werr := f.Write(raw)
	err = errors.Join(werr, f.Chmod(0o600), f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return errStore
	}
	return nil
}

func (c certs) account() (*ecdsa.PrivateKey, error) {
	path := filepath.Join(c.dir, accountFile)
	if raw, err := os.ReadFile(path); err == nil {
		if b, _ := pem.Decode(raw); b != nil && b.Type == pemKey {
			if k, err := x509.ParsePKCS8PrivateKey(b.Bytes); err == nil {
				if ec, ok := k.(*ecdsa.PrivateKey); ok {
					return ec, nil
				}
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, errStore
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, errStore
	}
	return key, c.write(path, pem.EncodeToMemory(&pem.Block{Type: pemKey, Bytes: raw}))
}

func (c certs) save(name string, key *ecdsa.PrivateKey, chain [][]byte, now time.Time) error {
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return errStore
	}
	var buf bytes.Buffer
	_ = pem.Encode(&buf, &pem.Block{Type: pemKey, Bytes: raw})
	for _, der := range chain {
		_ = pem.Encode(&buf, &pem.Block{Type: pemCert, Bytes: der})
	}
	if _, err := parseCert(name, buf.Bytes(), now); err != nil {
		return errACME
	}
	return c.write(c.path(name), buf.Bytes())
}

func (c certs) load(name string, now time.Time) (*tls.Certificate, error) {
	if c.dir == "" || dns.CheckName(name) != nil {
		return nil, errNoCert
	}
	raw, err := os.ReadFile(c.path(name))
	if err != nil {
		return nil, errNoCert
	}
	return parseCert(name, raw, now)
}

func parseCert(name string, raw []byte, now time.Time) (*tls.Certificate, error) {
	if len(raw) > maxCertFile {
		return nil, errNoCert
	}
	cert, err := tls.X509KeyPair(raw, raw)
	if err != nil || len(cert.Certificate) > maxChain || cert.Leaf == nil {
		return nil, errNoCert
	}
	if cert.Leaf.VerifyHostname(hostOf(name)) != nil || !now.Before(cert.Leaf.NotAfter) || now.Before(cert.Leaf.NotBefore) {
		return nil, errNoCert
	}
	return &cert, nil
}

func renewAt(leaf *x509.Certificate) time.Time {
	return leaf.NotAfter.Add(-leaf.NotAfter.Sub(leaf.NotBefore) / 3)
}

func (c certs) retain(names []db.DdnsName) {
	if c.dir == "" || len(names) == 0 {
		return
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), certExt)
		if ok && !slices.ContainsFunc(names, func(n db.DdnsName) bool { return n.Name == name }) {
			_ = os.Remove(filepath.Join(c.dir, e.Name()))
		}
	}
}

func (c certs) clear() error {
	if c.dir == "" {
		return nil
	}
	return os.RemoveAll(c.dir)
}

func (s *Service) certificate(ctx context.Context, cfg Config, key ed25519.PrivateKey, n *db.DdnsName) error {
	now := s.opt.Now()
	cert, err := s.certs.load(n.Name, now)
	if err == nil && now.Before(renewAt(cert.Leaf)) {
		return nil
	}
	ev, evErr := s.opt.Q.DDNSEvents(ctx)
	if evErr == nil && ev.CertError != "" {
		tried := time.Unix(ev.CertTriedAt, 0)
		base := certBase(ev.CertError)
		wait := max(s.run.certAt.Sub(tried), base)
		if s.run.forced && !s.run.certLimited {
			wait = min(base, certForced)
		}
		if now.Before(tried.Add(wait)) {
			return nil
		}
	}
	mode := dns.ModeCert
	if err == nil && n.SentMode == string(dns.ModeDDNS) && cfg.Mode == string(dns.ModeDDNS) {
		mode = dns.ModeDDNS
	}
	ictx, cancel := context.WithTimeout(ctx, issueTimeout)
	defer cancel()
	ierr := s.issue(ictx, cfg, key, n, mode)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(ierr, ErrOff) || !s.opt.Config(ctx).on() {
		return ErrOff
	}
	done := s.opt.Now()
	if ierr == nil {
		s.run.certFails = 0
		s.opt.Log.Info("certificate issued")
		return s.opt.Q.DDNSCertTried(ctx, db.DDNSCertTriedParams{CertTriedAt: done.Unix()})
	}
	code := certCode(ierr)
	s.opt.Log.Info("certificate not issued", "code", code)
	wait := min(certBase(code)<<min(s.run.certFails, 5), certRetryMax)
	s.run.certLimited = false
	if ae, ok := errors.AsType[*acme.Error](ierr); ok {
		if d, limited := acme.RateLimit(ae); limited {
			s.run.certLimited = true
			wait = max(wait, min(d, 7*certRetryMax))
		}
	}
	s.run.certFails++
	s.run.certAt = done.Add(wait)
	return s.opt.Q.DDNSCertTried(ctx, db.DDNSCertTriedParams{CertError: code, CertTriedAt: done.Unix()})
}

func certBase(code string) time.Duration {
	switch code {
	case "dns", "unreachable":
		return certSoon
	}
	return certRetry
}

func certCode(err error) string {
	switch {
	case errors.Is(err, errDirectory):
		return "directory"
	case errors.Is(err, errTXT):
		return "dns"
	case errors.Is(err, errStore):
		return "storage"
	case errors.Is(err, errCAOffline):
		return "unreachable"
	}
	return "refused"
}

func acmeErr(err error) error {
	var ae *acme.Error
	var az *acme.AuthorizationError
	var oe *acme.OrderError
	switch {
	case errors.Is(err, ErrOff):
		return ErrOff
	case errors.As(err, &ae), errors.As(err, &az), errors.As(err, &oe):
		return errors.Join(errACME, err)
	}
	return errCAOffline
}

func retryACME(n int, _ *http.Request, res *http.Response) time.Duration {
	if n > 3 || (res != nil && res.StatusCode == http.StatusTooManyRequests) {
		return -1
	}
	return time.Duration(n) * time.Second
}

func (s *Service) issue(ctx context.Context, cfg Config, key ed25519.PrivateKey, n *db.DdnsName, mode dns.Mode) error {
	u, err := url.Parse(cfg.ACME)
	if err != nil || !httpsOrLoopback(u) {
		return errDirectory
	}
	account, err := s.certs.account()
	if err != nil {
		return err
	}
	cl := &acme.Client{Key: account, DirectoryURL: cfg.ACME, HTTPClient: s.client, UserAgent: "popcan", RetryBackoff: retryACME}
	if _, err := cl.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return acmeErr(err)
	}
	order, err := cl.AuthorizeOrder(ctx, acme.DomainIDs(hostOf(n.Name)))
	if err != nil {
		return acmeErr(err)
	}
	if len(order.AuthzURLs) > 1 {
		return errACME
	}
	for _, authz := range order.AuthzURLs {
		if err := s.prove(ctx, cfg, key, n, mode, cl, authz); err != nil {
			return err
		}
	}
	if order.Status != acme.StatusReady {
		uri := order.URI
		if order, err = cl.WaitOrder(ctx, uri); err != nil {
			return acmeErr(err)
		}
		order.URI = uri
	}
	leaf, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return errStore
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: []string{hostOf(n.Name)}}, leaf)
	if err != nil {
		return errStore
	}
	chain, _, err := cl.CreateCertFromOrder(ctx, order, csr, true)
	if err != nil {
		return acmeErr(err)
	}
	return s.certs.save(n.Name, leaf, chain, s.opt.Now())
}

func (s *Service) prove(ctx context.Context, cfg Config, key ed25519.PrivateKey, n *db.DdnsName, mode dns.Mode, cl *acme.Client, authz string) error {
	z, err := cl.GetAuthorization(ctx, authz)
	if err != nil {
		return acmeErr(err)
	}
	if z.Status == acme.StatusValid {
		return nil
	}
	i := slices.IndexFunc(z.Challenges, func(c *acme.Challenge) bool { return c.Type == "dns-01" })
	if i < 0 {
		return errACME
	}
	chal := z.Challenges[i]
	value, err := cl.DNS01ChallengeRecord(chal.Token)
	if err != nil {
		return errACME
	}
	if err := s.send(ctx, cfg, key, n, dns.Update{Mode: mode, TXT: dns.Values(value)}); err != nil {
		if errors.Is(err, ErrOff) {
			return err
		}
		return errTXT
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_ = s.send(cctx, cfg, key, n, dns.Update{Mode: mode, TXT: dns.Values()})
	}()
	if err := s.opt.Settle(ctx, settleTime); err != nil {
		return errCAOffline
	}
	if _, err := cl.Accept(ctx, chal); err != nil {
		return acmeErr(err)
	}
	if _, err := cl.WaitAuthorization(ctx, z.URI); err != nil {
		return acmeErr(err)
	}
	return nil
}
