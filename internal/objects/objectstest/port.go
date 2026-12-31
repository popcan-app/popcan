package objectstest

import (
	"net"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
)

var ports atomic.Int32

// Port is a free one below those the system gives to connections, so none takes it before a server listens or while it
// starts again.
func Port(t testing.TB) string {
	t.Helper()
	for range 100 {
		port := strconv.Itoa(10000 + (os.Getpid()*20+int(ports.Add(1)))%10000)
		l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:"+port)
		if err != nil {
			continue
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		return port
	}
	t.Fatal("no port is free")
	return ""
}
