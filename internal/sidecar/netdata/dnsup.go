package netdata

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	maxResolvConf = 64 << 10
	maxSystem     = 3
)

var errUpstream = errors.New("netdata: upstream failed")

type dnsResult struct {
	msg []byte
	ans traffic.DNSAnswer
}

func randomID() uint16 {
	var b [2]byte
	_, _ = rand.Read(b[:])
	return binary.BigEndian.Uint16(b[:])
}

func readResolvConf(path string) []netip.Addr {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []netip.Addr
	s := bufio.NewScanner(io.LimitReader(f, maxResolvConf))
	for s.Scan() && len(out) < maxSystem {
		fields := strings.Fields(s.Text())
		if len(fields) >= 2 && fields[0] == "nameserver" {
			if a, err := netip.ParseAddr(fields[1]); err == nil && !a.IsUnspecified() {
				out = append(out, a.Unmap())
			}
		}
	}
	return out
}

func (p *Plane) resolve(ctx context.Context, st *state, q traffic.DNSQuestion) (dnsResult, error) {
	for _, set := range [][]netplan.Upstream{st.cfg.DNS.Upstreams, st.cfg.DNS.Fallback} {
		for _, u := range set {
			res, err := p.upstream(ctx, st, u, q)
			if err == nil {
				return res, nil
			}
			if ctx.Err() != nil {
				return dnsResult{}, errUpstream
			}
		}
	}
	return dnsResult{}, errUpstream
}

func (p *Plane) upstream(ctx context.Context, st *state, u netplan.Upstream, q traffic.DNSQuestion) (dnsResult, error) {
	switch u.Protocol {
	case "system":
		for _, a := range st.system {
			if res, err := p.plain(ctx, netip.AddrPortFrom(a, 53), q); err == nil {
				return res, nil
			}
		}
	case "plain":
		if a, err := netip.ParseAddr(u.Addr); err == nil {
			return p.plain(ctx, netip.AddrPortFrom(a.Unmap(), 53), q)
		}
	case "dot":
		if a, err := netip.ParseAddr(u.Addr); err == nil {
			return p.dot(ctx, netip.AddrPortFrom(a.Unmap(), 853), u.ServerName, q)
		}
	case "doh":
		return p.doh(ctx, u.URL, q)
	}
	return dnsResult{}, errUpstream
}

func (p *Plane) plain(ctx context.Context, addr netip.AddrPort, q traffic.DNSQuestion) (dnsResult, error) {
	id := randomID()
	query, err := q.Query(id)
	if err != nil {
		return dnsResult{}, errUpstream
	}
	c, err := p.o.Dial(ctx, "udp", addr.String())
	if err != nil {
		return dnsResult{}, errUpstream
	}
	defer c.Close()
	_ = c.SetDeadline(deadline(ctx, p.o.Timeout))
	if _, err := c.Write(query); err != nil {
		return dnsResult{}, errUpstream
	}
	buf := make([]byte, traffic.DNSMaxUDP+1)
	for range 4 {
		n, err := c.Read(buf)
		if err != nil {
			return dnsResult{}, errUpstream
		}
		ans, err := traffic.ParseDNSAnswer(buf[:n], traffic.DNSMaxUDP, q, id)
		if err != nil {
			continue
		}
		if ans.Truncated {
			tc, err := p.o.Dial(ctx, "tcp", addr.String())
			if err != nil {
				return dnsResult{}, errUpstream
			}
			defer tc.Close()
			return exchangeStream(ctx, tc, q, p.o.Timeout)
		}
		return dnsResult{msg: append([]byte(nil), buf[:n]...), ans: ans}, nil
	}
	return dnsResult{}, errUpstream
}

func deadline(ctx context.Context, d time.Duration) time.Time {
	t := time.Now().Add(d)
	if dl, ok := ctx.Deadline(); ok && dl.Before(t) {
		return dl
	}
	return t
}

func exchangeStream(ctx context.Context, c net.Conn, q traffic.DNSQuestion, timeout time.Duration) (dnsResult, error) {
	id := randomID()
	query, err := q.Query(id)
	if err != nil {
		return dnsResult{}, errUpstream
	}
	_ = c.SetDeadline(deadline(ctx, timeout))
	if _, err := c.Write(frame(query)); err != nil {
		return dnsResult{}, errUpstream
	}
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return dnsResult{}, errUpstream
	}
	msg := make([]byte, binary.BigEndian.Uint16(hdr[:]))
	if _, err := io.ReadFull(c, msg); err != nil {
		return dnsResult{}, errUpstream
	}
	ans, err := traffic.ParseDNSAnswer(msg, traffic.DNSMaxMessage, q, id)
	if err != nil || ans.Truncated {
		return dnsResult{}, errUpstream
	}
	return dnsResult{msg: msg, ans: ans}, nil
}

func (p *Plane) dot(ctx context.Context, addr netip.AddrPort, name string, q traffic.DNSQuestion) (dnsResult, error) {
	raw, err := p.o.Dial(ctx, "tcp", addr.String())
	if err != nil {
		return dnsResult{}, errUpstream
	}
	c := tls.Client(raw, &tls.Config{ServerName: name, RootCAs: p.o.Roots, MinVersion: tls.VersionTLS12})
	defer c.Close()
	_ = c.SetDeadline(deadline(ctx, p.o.Timeout))
	if err := c.HandshakeContext(ctx); err != nil {
		return dnsResult{}, errUpstream
	}
	return exchangeStream(ctx, c, q, p.o.Timeout)
}

func (p *Plane) doh(ctx context.Context, url string, q traffic.DNSQuestion) (dnsResult, error) {
	query, err := q.Query(0)
	if err != nil {
		return dnsResult{}, errUpstream
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(query))
	if err != nil {
		return dnsResult{}, errUpstream
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	res, err := p.o.HTTP.Do(req)
	if err != nil {
		return dnsResult{}, errUpstream
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/dns-message") {
		return dnsResult{}, errUpstream
	}
	msg, err := io.ReadAll(io.LimitReader(res.Body, traffic.DNSMaxMessage+1))
	if err != nil {
		return dnsResult{}, errUpstream
	}
	ans, err := traffic.ParseDNSAnswer(msg, traffic.DNSMaxMessage, q, 0)
	if err != nil || ans.Truncated {
		return dnsResult{}, errUpstream
	}
	return dnsResult{msg: msg, ans: ans}, nil
}

type streamUpstream struct {
	addr       netip.AddrPort
	dot        bool
	serverName string
}

func exitUpstreams(st *state, exit string) []streamUpstream {
	var out []streamUpstream
	if st.cfg.DNS.VPNDNS {
		for _, a := range st.exitDNS[exit] {
			out = append(out, streamUpstream{addr: netip.AddrPortFrom(a.Unmap(), 53)})
		}
		if len(out) > 0 {
			return out
		}
	}
	for _, set := range [][]netplan.Upstream{st.cfg.DNS.Upstreams, st.cfg.DNS.Fallback} {
		for _, u := range set {
			a, err := netip.ParseAddr(u.Addr)
			if err != nil {
				continue
			}
			switch u.Protocol {
			case "plain":
				out = append(out, streamUpstream{addr: netip.AddrPortFrom(a.Unmap(), 53)})
			case "dot":
				out = append(out, streamUpstream{addr: netip.AddrPortFrom(a.Unmap(), 853), dot: true, serverName: u.ServerName})
			}
		}
	}
	return out
}

func (p *Plane) exitDNS(ctx context.Context, st *state, exit string, q traffic.DNSQuestion) (dnsResult, error) {
	last := errUpstream
	for _, u := range exitUpstreams(st, exit) {
		c, err := p.egress(ctx, st, exit, u.addr)
		if err != nil {
			if _, ok := errors.AsType[*Refusal](err); ok {
				return dnsResult{}, err
			}
			last = err
			continue
		}
		if u.dot {
			tc := tls.Client(c, &tls.Config{ServerName: u.serverName, RootCAs: p.o.Roots, MinVersion: tls.VersionTLS12})
			_ = tc.SetDeadline(deadline(ctx, p.o.Timeout))
			if err := tc.HandshakeContext(ctx); err != nil {
				_ = tc.Close()
				continue
			}
			c = tc
		}
		res, err := exchangeStream(ctx, c, q, p.o.Timeout)
		_ = c.Close()
		if err == nil {
			return res, nil
		}
		last = err
	}
	return dnsResult{}, last
}
