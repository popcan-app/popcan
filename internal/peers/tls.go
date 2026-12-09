package peers

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"time"
)

const (
	ALPN     = "popcan/join/1"
	ALPNMesh = "popcan/mesh/1"
)

var ErrPeerKey = errors.New("peers: peer certificate is not an Ed25519 endpoint key")

func selfCert(key ed25519.PrivateKey, now time.Time) (tls.Certificate, error) {
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "popcan-endpoint"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

func peerKey(raw [][]byte) (ed25519.PublicKey, error) {
	if len(raw) != 1 {
		return nil, ErrPeerKey
	}
	c, err := x509.ParseCertificate(raw[0])
	if err != nil {
		return nil, ErrPeerKey
	}
	pub, ok := c.PublicKey.(ed25519.PublicKey)
	if !ok || c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) != nil {
		return nil, ErrPeerKey
	}
	return pub, nil
}

func connKey(c *tls.Conn) (ed25519.PublicKey, error) {
	certs := c.ConnectionState().PeerCertificates
	raw := make([][]byte, 0, len(certs))
	for _, x := range certs {
		raw = append(raw, x.Raw)
	}
	return peerKey(raw)
}

func serverTLS(cert tls.Certificate) *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequireAnyClientCert,
		NextProtos:   []string{ALPN, ALPNMesh},
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			_, err := peerKey(raw)
			return err
		},
	}
}

func clientTLS(cert tls.Certificate, want ed25519.PublicKey, alpn string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		Certificates:       []tls.Certificate{cert},
		NextProtos:         []string{alpn},
		ServerName:         "popcan-endpoint",
		InsecureSkipVerify: true, //nolint:gosec // the peer is pinned to the token's endpoint key below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			got, err := peerKey(raw)
			if err != nil {
				return err
			}
			if !bytes.Equal(got, want) {
				return ErrPeerKey
			}
			return nil
		},
	}
}
