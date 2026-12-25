package sipua

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
)

var errOtherCertificate = errors.New("sipua: the server showed another certificate than the accepted one")

type otherCertificate struct{ shown string }

func (e *otherCertificate) Error() string { return errOtherCertificate.Error() }
func (e *otherCertificate) Unwrap() error { return errOtherCertificate }

func fingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	return hex.EncodeToString(sum[:])
}

// onlyCertificate replaces the usual check by a stricter one: the server has to show exactly this certificate.
func onlyCertificate(conf *tls.Config, want string) {
	conf.InsecureSkipVerify = true
	conf.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errOtherCertificate
		}
		if shown := fingerprint(cs.PeerCertificates[0]); subtle.ConstantTimeCompare([]byte(shown), []byte(want)) != 1 {
			return &otherCertificate{shown}
		}
		return nil
	}
}

func (t *trunk) refusedCertificate(err error) {
	var invalid *tls.CertificateVerificationError
	var other *otherCertificate
	shown := ""
	switch {
	case errors.As(err, &other):
		shown = other.shown
	case errors.As(err, &invalid) && len(invalid.UnverifiedCertificates) > 0:
		shown = fingerprint(invalid.UnverifiedCertificates[0])
	}
	t.mu.Lock()
	t.refused = shown
	t.mu.Unlock()
}
