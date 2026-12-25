// Package machines is the contract of the machines one Popcan runs on.
package machines

import (
	"context"
	"net"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

// Setting is the key of the switch for everything here. Off, no part of it is made.
const Setting = "machines.enabled"

// Machine is what the server can do on one machine. The code that talks to an engine always runs on the machine that
// has it; what is far away answers wire.ErrAway.
type Machine interface {
	ID() string
	// Phone has every optional interface of devices that the fleet asks a provider for.
	Phone() devices.Provider
	Apps() run.Runtime
	Facts(ctx context.Context) (wire.Facts, error)
	Dial(ctx context.Context, end wire.End) (net.Conn, error)
}
