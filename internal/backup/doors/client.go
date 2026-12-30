package doors

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/dialguard"
)

const (
	dialWait = 10 * time.Second
	// answerWait is for a cloud that puts a large upload together before it answers.
	answerWait = 2 * time.Minute
)

// guarded says in the words of places why an address was not reached. Those reasons do not pass by themselves.
type guarded struct{ http.RoundTripper }

func (g guarded) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := g.RoundTripper.RoundTrip(r)
	if err == nil {
		return res, nil
	}
	if errors.Is(err, places.ErrAddress) {
		return nil, &call.Own{Err: places.ErrAddress}
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return nil, &call.Own{Err: places.ErrCertificate}
	}
	if _, ok := errors.AsType[x509.HostnameError](err); ok {
		return nil, &call.Own{Err: places.ErrCertificate}
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return nil, &call.Own{Err: places.ErrProtocol}
	}
	return nil, err
}

func client(allow func(netip.Addr) bool) *http.Client {
	d := &net.Dialer{Timeout: dialWait, Control: dialguard.Control(allow, places.ErrAddress)}
	return &http.Client{
		Transport: guarded{&http.Transport{
			DialContext: d.DialContext, TLSHandshakeTimeout: dialWait, ResponseHeaderTimeout: answerWait, IdleConnTimeout: 90 * time.Second,
			MaxIdleConnsPerHost: 4, DisableCompression: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// PublicClient reaches the internet alone.
func PublicClient() *http.Client { return client(dialguard.Public.Allows) }

// shared is the range of overlay networks such as Tailscale.
var shared = netip.MustParsePrefix("100.64.0.0/10")

// homeClient sends a password without encryption to the home network alone.
func homeClient(address string, allow func(netip.Addr) bool) *http.Client {
	if allow == nil {
		allow = dialguard.Network.Allows
	}
	if !plain(address) {
		return client(allow)
	}
	return client(func(a netip.Addr) bool { return allow(a) && (dialguard.Near.Allows(a) || shared.Contains(a.Unmap())) })
}
