//go:build !linux

package podman

import (
	"context"
	"net"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

func open(context.Context, string, string, uint32) (net.Conn, error) {
	return nil, run.ErrUnavailable
}

func comesFrom(*net.UnixConn, uint32) bool { return true }

const peers = false
