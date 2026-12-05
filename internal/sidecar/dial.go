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
	SocketScreen   Socket = "popcan.screen"
	SocketFiles    Socket = "popcan.files"
	SocketLogs     Socket = "popcan.logs"
	SocketAppData  Socket = "popcan.appdata"
	SocketCamera   Socket = "popcan.camera.feed"
	SocketAudio    Socket = "popcan.audio"
)

var sideSockets = map[string]Socket{"screen": SocketScreen, "files": SocketFiles, "logs": SocketLogs, "appdata": SocketAppData, "camera.feed": SocketCamera, "audio": SocketAudio}

func SideSocket(name string) (Socket, bool) {
	s, ok := sideSockets[name]
	return s, ok
}

var (
	ErrUnsupported = errors.New("sidecar: abstract unix sockets need linux")
	ErrPeer        = errors.New("sidecar: socket served by an unexpected process")
)

type PeerConn interface {
	net.Conn
	PeerUID() (uint32, bool)
}

func peerUID(c net.Conn) (uint32, bool) {
	if p, ok := c.(PeerConn); ok {
		return p.PeerUID()
	}
	return 0, false
}

type Dialer interface {
	Dial(ctx context.Context, s Socket) (net.Conn, error)
}

type DialerFunc func(ctx context.Context, s Socket) (net.Conn, error)

func (f DialerFunc) Dial(ctx context.Context, s Socket) (net.Conn, error) { return f(ctx, s) }
