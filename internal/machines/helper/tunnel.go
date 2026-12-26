package helper

import (
	"context"

	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

type tunnel struct{ *link.Helper }

func (t tunnel) Look(a wire.Addresses) error {
	t.SetAddresses(a.UDP, a.Panel)
	return nil
}

// Through opens tunnels with these options. The key and the addresses come from the Line.
func Through(o link.HelperOptions) Open {
	return func(_ context.Context, l Line) (Tunnel, error) {
		own := o
		own.Key, own.Address, own.Main, own.UDP, own.Panel = l.Key, l.Address, l.Main, l.Addresses.UDP, l.Addresses.Panel
		own.Last, own.Reached, own.Former = l.Last, l.Reached, l.Former
		h, err := link.Connect(own)
		if err != nil {
			return nil, err
		}
		return tunnel{h}, nil
	}
}
