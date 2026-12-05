package fake

import (
	"testing"

	"github.com/popcan-app/popcan/internal/egress"
)

var _ egress.AddrSource = (*Provider)(nil)

func TestEgressAddrIsLoopback(t *testing.T) {
	a, err := New(nil).EgressAddr(t.Context())
	if err != nil || !a.IsLoopback() {
		t.Fatal(a, err)
	}
}
