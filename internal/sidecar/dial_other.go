//go:build !linux

package sidecar

import (
	"context"
	"net"
)

type AbstractDialer struct{}

func (AbstractDialer) Dial(context.Context, Socket) (net.Conn, error) { return nil, ErrUnsupported }
