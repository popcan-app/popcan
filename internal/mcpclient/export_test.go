package mcpclient

import (
	"context"
	"crypto/tls"
	"net"
	"net/netip"
	"sync/atomic"
)

// Route sends connections to names of a test to where they listen. A host without a public address stays behind the
// guard, as in Popcan.
func (s *Service) Route(conf *tls.Config, addrs map[string]netip.Addr, listen map[string]string) {
	s.client.tls = conf
	s.client.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if a, ok := addrs[host]; ok {
			return []netip.Addr{a}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	s.client.dial = func(private bool, refused *atomic.Bool) func(context.Context, string, string) (net.Conn, error) {
		return func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			a, ok := addrs[host]
			if !ok {
				return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
			}
			if err := guard(private, refused)(network, net.JoinHostPort(a.String(), port), nil); err != nil {
				return nil, err
			}
			return (&net.Dialer{}).DialContext(ctx, network, listen[host])
		}
	}
}
