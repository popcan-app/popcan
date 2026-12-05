package sidecar

import (
	"context"
	"errors"
	"net"
)

type Socket string

const (
	SocketDevice   Socket = "popcan.device"
	SocketPackages Socket = "popcan.packages"
)

var ErrUnsupported = errors.New("sidecar: abstract unix sockets need linux")

type Dialer interface {
	Dial(ctx context.Context, s Socket) (net.Conn, error)
}

type DialerFunc func(ctx context.Context, s Socket) (net.Conn, error)

func (f DialerFunc) Dial(ctx context.Context, s Socket) (net.Conn, error) { return f(ctx, s) }
