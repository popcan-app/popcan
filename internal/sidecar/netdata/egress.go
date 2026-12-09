package netdata

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/netplan"
)

const (
	egressHead     = 8 << 10
	egressDeadline = 10 * time.Second
	reasonEgress   = "egress-unreachable"
)

type Refusal struct{ Reason string }

func (r *Refusal) Error() string { return "netdata: egress refused: " + r.Reason }

var knownReasons = map[string]bool{
	netplan.ReasonToken: true, netplan.ReasonExit: true, netplan.ReasonDown: true,
	exits.ReasonDenied: true, netplan.ReasonDial: true, netplan.ReasonBusy: true, netplan.ReasonBadRequest: true,
}

type headLimit struct {
	r   io.Reader
	n   int
	off bool
}

func (h *headLimit) Read(b []byte) (int, error) {
	if h.off {
		return h.r.Read(b)
	}
	if h.n <= 0 {
		return 0, io.ErrUnexpectedEOF
	}
	if len(b) > h.n {
		b = b[:h.n]
	}
	n, err := h.r.Read(b)
	h.n -= n
	return n, err
}

type bufConn struct {
	net.Conn
	r io.Reader
}

func (c *bufConn) Read(b []byte) (int, error) { return c.r.Read(b) }

func (c *bufConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

func (p *Plane) egress(ctx context.Context, st *state, exit string, dst netip.AddrPort) (net.Conn, error) {
	if !st.egress.IsValid() || !dst.IsValid() {
		return nil, &Refusal{Reason: netplan.ReasonBadRequest}
	}
	c, err := p.o.Dial(ctx, "tcp", st.egress.String())
	if err != nil {
		p.egressHealth(false, "dial")
		return nil, &Refusal{Reason: reasonEgress}
	}
	target := netip.AddrPortFrom(dst.Addr().Unmap(), dst.Port()).String()
	_ = c.SetDeadline(time.Now().Add(egressDeadline))
	req := "CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\nProxy-Authorization: Bearer " + st.cfg.Egress.Token +
		"\r\n" + netplan.HeaderExit + ": " + exit + "\r\n\r\n"
	if _, err := io.WriteString(c, req); err != nil {
		_ = c.Close()
		p.egressHealth(false, "write")
		return nil, &Refusal{Reason: reasonEgress}
	}
	lim := &headLimit{r: c, n: egressHead}
	br := bufio.NewReaderSize(lim, 4096)
	res, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		_ = c.Close()
		p.egressHealth(false, "read")
		return nil, &Refusal{Reason: reasonEgress}
	}
	_ = res.Body.Close()
	p.egressHealth(true, "")
	if res.StatusCode != http.StatusOK {
		_ = c.Close()
		reason := strings.TrimSpace(res.Header.Get(netplan.HeaderReason))
		if !knownReasons[reason] {
			reason = netplan.ReasonBadRequest
		}
		return nil, &Refusal{Reason: reason}
	}
	lim.off = true
	_ = c.SetDeadline(time.Time{})
	return &bufConn{Conn: c, r: br}, nil
}
