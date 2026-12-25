package machines

import (
	"context"
	"errors"
	"net"
	"net/netip"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// ErrNetworks: the phone's machine never said which networks are around it, so no plan may be made for the phone.
var ErrNetworks = errors.New("machines: the networks around the phone are not known")

// Lines is what the network of the phone needs of the machines: where the phone is, the way back to the exits, and the
// machines that are exits themselves. The service implements it. The network part works without one, as on one machine.
type Lines interface {
	// Site is ErrNetworks while Networks were never told. It never waits for the machine.
	Site(ctx context.Context) (Site, error)
	// Exits are the machines whose owner lets apps out through them, away or not, without the one the phone is on.
	Exits(ctx context.Context) ([]Exit, error)
	// DialExit opens a TCP connection to to from the machine, which refuses what is not public. It is wire.ErrAway at
	// once for a machine that is away, and ErrNotFound for one that is no exit.
	DialExit(ctx context.Context, machine string, to netip.AddrPort) (net.Conn, error)
	// Egress takes the connections of the phone's sidecar at wire.PortEgress, from the machine the phone is on and
	// nobody else. It lives until it is closed, wherever the phone goes meanwhile.
	Egress(ctx context.Context) (net.Listener, error)
	// Changed is closed when Site or Exits answer something else, or a machine is back. Whoever waits asks for the next one.
	Changed() <-chan struct{}
}

// Site is the machine the phone is on, as its network sees it.
type Site struct {
	// Machine is empty for the machine Popcan runs on. Everything else is then empty too, and the server looks itself.
	Machine string
	Away    bool
	// Networks are those the machine told last. They stay while it is away.
	Networks wire.Networks
}

type Exit struct {
	Machine, Name string
	Away          bool
}

// Users is a part of Popcan that puts something on machines or needs them: the network (UseExit, UseRouted), server
// apps (UseApp), tasks (UseTask). The service asks each of them and knows UsePhone itself.
type Users interface {
	Uses(ctx context.Context, machine string) ([]Use, error)
}
