package sidecar

import "testing"

func TestEveryTunnelledSocketIsKnown(t *testing.T) {
	for name, s := range sideSockets {
		if !knownSocket(s) {
			t.Errorf("the dialer refuses the socket %q", name)
		}
	}
	for _, s := range []Socket{SocketDevice, SocketPackages} {
		if !knownSocket(s) {
			t.Errorf("the dialer refuses %q", s)
		}
	}
	for _, s := range []Socket{"", "popcan.web", "popcan.net", "audio"} {
		if knownSocket(s) {
			t.Errorf("the dialer accepts %q", s)
		}
	}
}
