//go:build !linux

package docker

import (
	"context"
	"net"
	"path/filepath"
)

// canOpen is false: the engine is in a virtual machine here, and its sockets do not lead out of it.
const canOpen = false

func openSocket(ctx context.Context, dir, name string) (net.Conn, error) {
	return dialUnix(ctx, filepath.Join(dir, name))
}
