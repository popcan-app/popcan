package fake

import (
	"context"
	"net/netip"
)

func (p *Provider) EgressAddr(context.Context) (netip.Addr, error) {
	return netip.AddrFrom4([4]byte{127, 0, 0, 1}), nil
}
