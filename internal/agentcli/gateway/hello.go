package gateway

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const (
	maxHello = 64 << 10
	// extensionECH hides the name that is really asked for.
	extensionECH = 0xfe0d
)

var errHello = errors.New("gateway: the tunnel does not open with a TLS handshake for its host")

// readHello reads a TLS client's first message and answers its bytes when it asks for host and hides nothing.
func readHello(ctx context.Context, c net.Conn, in io.Reader, host string) ([]byte, error) {
	_ = c.SetReadDeadline(time.Now().Add(headTimeout))
	defer func() { _ = c.SetReadDeadline(time.Time{}) }()
	want := host
	if _, err := netip.ParseAddr(host); err == nil {
		want = ""
	}
	var raw bytes.Buffer
	good := false
	_ = tls.Server(helloConn{Conn: c, r: io.TeeReader(io.LimitReader(in, maxHello), &raw)}, &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			good = strings.EqualFold(h.ServerName, want) && !slices.Contains(h.Extensions, extensionECH)
			return nil, errHello
		},
	}).HandshakeContext(ctx)
	if !good {
		return nil, errHello
	}
	return raw.Bytes(), nil
}

// helloConn lets the TLS server read and keeps what it answers.
type helloConn struct {
	net.Conn
	r io.Reader
}

func (c helloConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func (helloConn) Write(p []byte) (int, error) { return len(p), nil }

func (helloConn) Close() error { return nil }
