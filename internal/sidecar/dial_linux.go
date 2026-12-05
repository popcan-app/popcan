//go:build linux

package sidecar

import (
	"context"
	"net"
	"syscall"
)

type AbstractDialer struct{}

func (AbstractDialer) Dial(ctx context.Context, s Socket) (net.Conn, error) {
	if !knownSocket(s) {
		return nil, ErrUnsupported
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", "@"+string(s))
	if err != nil {
		return nil, err
	}
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return c, nil
	}
	rc, err := uc.SyscallConn()
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	var cred *syscall.Ucred
	var cerr error
	if err := rc.Control(func(fd uintptr) {
		cred, cerr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || cerr != nil || cred == nil {
		_ = c.Close()
		return nil, ErrPeer
	}
	return &peerConn{UnixConn: uc, uid: cred.Uid}, nil
}

type peerConn struct {
	*net.UnixConn
	uid uint32
}

func (p *peerConn) PeerUID() (uint32, bool) { return p.uid, true }

func knownSocket(s Socket) bool {
	switch s {
	case SocketDevice, SocketPackages, SocketScreen, SocketFiles, SocketLogs, SocketAppData, SocketCamera:
		return true
	}
	return false
}
