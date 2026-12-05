//go:build !linux

package mitm

import "net"

func OriginalDst(net.Conn) (string, error) { return "", ErrNoOrigDst }
