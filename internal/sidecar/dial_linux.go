//go:build linux

package sidecar

import (
	"context"
	"net"
)

type AbstractDialer struct{}

func (AbstractDialer) Dial(ctx context.Context, s Socket) (net.Conn, error) {
	if !knownSocket(s) {
		return nil, ErrUnsupported
	}
	var d net.Dialer
	return d.DialContext(ctx, "unix", "@"+string(s))
}

func knownSocket(s Socket) bool { return s == SocketDevice || s == SocketPackages }
