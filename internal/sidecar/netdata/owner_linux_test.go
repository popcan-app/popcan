package netdata

import (
	"net/netip"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

type boundSocket struct {
	at     string
	uid    int
	v6only bool
}

func (b boundSocket) open(t *testing.T, port int) int {
	t.Helper()
	a := netip.MustParseAddr(b.at)
	fam, sa := unix.AF_INET6, unix.Sockaddr(&unix.SockaddrInet6{Port: port, Addr: a.As16()})
	if a.Is4() {
		fam, sa = unix.AF_INET, &unix.SockaddrInet4{Port: port, Addr: a.As4()}
	}
	fd, err := unix.Socket(fam, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		t.Fatal(err)
	}
	if fam == unix.AF_INET6 {
		only := 0
		if b.v6only {
			only = 1
		}
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, only); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Bind(fd, sa); err != nil {
		t.Fatal(err)
	}
	if err := unix.Fchown(fd, b.uid, -1); err != nil {
		t.Fatal(err)
	}
	return fd
}

func TestTheOwnerOfAUDPPort(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("giving sockets to other uids needs root")
	}
	for _, c := range []struct {
		name  string
		socks []boundSocket
		peer  string
		uid   int
		ok    bool
	}{
		{"one socket", []boundSocket{{at: "0.0.0.0", uid: uidBank}}, "127.0.0.1", uidBank, true},
		{"two sockets of one app", []boundSocket{{at: "0.0.0.0", uid: uidBank}, {at: "0.0.0.0", uid: uidBank}}, "127.0.0.1", uidBank, true},
		{"two apps", []boundSocket{{at: "0.0.0.0", uid: uidBank}, {at: "0.0.0.0", uid: uidFree}}, "127.0.0.1", 0, false},
		{"an app and root", []boundSocket{{at: "0.0.0.0", uid: uidBank}, {at: "127.0.0.1", uid: 0}}, "127.0.0.1", 0, false},
		{"another address", []boundSocket{{at: "127.0.0.1", uid: uidBank}, {at: "127.0.0.2", uid: uidFree}}, "127.0.0.1", uidBank, true},
		{"both families", []boundSocket{{at: "0.0.0.0", uid: uidBank}, {at: "::", uid: uidFree}}, "127.0.0.1", 0, false},
		{"IPv6 alone beside it", []boundSocket{{at: "0.0.0.0", uid: uidBank}, {at: "::", uid: uidFree, v6only: true}}, "127.0.0.1", uidBank, true},
		{"a socket of both families", []boundSocket{{at: "::", uid: uidFree}}, "127.0.0.1", uidFree, true},
		{"two apps over IPv6", []boundSocket{{at: "::", uid: uidBank}, {at: "::1", uid: uidFree}}, "::1", 0, false},
		{"IPv6 with IPv4 beside it", []boundSocket{{at: "::", uid: uidBank, v6only: true}, {at: "0.0.0.0", uid: uidFree}}, "::1", uidBank, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			port := 0
			for _, b := range c.socks {
				fd := b.open(t, port)
				sa, err := unix.Getsockname(fd)
				if err != nil {
					t.Fatal(err)
				}
				switch a := sa.(type) {
				case *unix.SockaddrInet4:
					port = a.Port
				case *unix.SockaddrInet6:
					port = a.Port
				}
			}
			peer := netip.AddrPortFrom(netip.MustParseAddr(c.peer), uint16(port)) //nolint:gosec // a port
			uid, ok := newSysOwners("").UDP(peer)
			if ok != c.ok || ok && uid != c.uid {
				t.Fatalf("uid %d, %v", uid, ok)
			}
		})
	}
}
