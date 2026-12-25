package devices

import (
	"context"
	"net"
	"net/netip"
	"time"
)

// ConnectWait is for the bare connection to an address on this host, which answers at once or not at all.
const ConnectWait = 3 * time.Second

// Connector makes the connections to the sidecar of a device that is on no network of this server. addr is the host and
// port of Device.Endpoint.
type Connector interface {
	Connect(ctx context.Context, addr string) (net.Conn, error)
}

// EgressSource answers the address under which a device reaches the ways out of its server.
type EgressSource interface {
	EgressAddr(ctx context.Context) (netip.Addr, error)
}

// Full is a provider with everything one may have.
type Full interface {
	Provider
	ImageUpdater
	ImageFetcher
	ImageRemover
	SidecarUpdater
	TokenWriter
	StaleReader
	FaultReader
	StorageReader
	DiskReader
	Reacher
	EgressSource
	Connector
}

// Fill gives a provider what it lacks: an answer that changes nothing where a caller goes on without it, else ErrUnavailable.
func Fill(p Provider) Full {
	if f, ok := p.(Full); ok {
		return f
	}
	return filled{p}
}

type filled struct{ Provider }

func (f filled) UpdateImage(ctx context.Context, id, ref string) (ImageChange, error) {
	if p, ok := f.Provider.(ImageUpdater); ok {
		return p.UpdateImage(ctx, id, ref)
	}
	return ImageChange{}, ErrUnavailable
}

func (f filled) PullImage(ctx context.Context, id string, said func(Fetched)) (ImageChange, error) {
	if p, ok := f.Provider.(ImageUpdater); ok {
		return p.PullImage(ctx, id, said)
	}
	return ImageChange{}, ErrUnavailable
}

func (f filled) HasImage(ctx context.Context) (bool, error) {
	if p, ok := f.Provider.(ImageFetcher); ok {
		return p.HasImage(ctx)
	}
	return true, nil
}

func (f filled) FetchImage(ctx context.Context, said func(Fetched)) error {
	if p, ok := f.Provider.(ImageFetcher); ok {
		return p.FetchImage(ctx, said)
	}
	return nil
}

func (f filled) RemoveImage(ctx context.Context, ref string) error {
	if p, ok := f.Provider.(ImageRemover); ok {
		return p.RemoveImage(ctx, ref)
	}
	return ErrUnavailable
}

func (f filled) PullSidecar(ctx context.Context) error {
	if p, ok := f.Provider.(SidecarUpdater); ok {
		return p.PullSidecar(ctx)
	}
	return nil
}

func (f filled) UpdateSidecar(ctx context.Context, id string) (bool, error) {
	if p, ok := f.Provider.(SidecarUpdater); ok {
		return p.UpdateSidecar(ctx, id)
	}
	return false, nil
}

func (f filled) WriteToken(ctx context.Context, id, token string) error {
	if p, ok := f.Provider.(TokenWriter); ok {
		return p.WriteToken(ctx, id, token)
	}
	return nil
}

func (f filled) Stale(ctx context.Context, id string) (bool, error) {
	if p, ok := f.Provider.(StaleReader); ok {
		return p.Stale(ctx, id)
	}
	return false, nil
}

func (f filled) Fault(ctx context.Context, id string) (Fault, error) {
	if p, ok := f.Provider.(FaultReader); ok {
		return p.Fault(ctx, id)
	}
	return Fault{}, nil
}

func (f filled) DataUsage(ctx context.Context, id string) (int64, error) {
	if p, ok := f.Provider.(StorageReader); ok {
		return p.DataUsage(ctx, id)
	}
	return 0, ErrUnavailable
}

func (f filled) DiskUsage(ctx context.Context, keep string) (DiskUsage, error) {
	if p, ok := f.Provider.(DiskReader); ok {
		return p.DiskUsage(ctx, keep)
	}
	return DiskUsage{}, ErrUnavailable
}

func (f filled) Reach(ctx context.Context) error {
	if p, ok := f.Provider.(Reacher); ok {
		return p.Reach(ctx)
	}
	return nil
}

func (f filled) EgressAddr(ctx context.Context) (netip.Addr, error) {
	if p, ok := f.Provider.(EgressSource); ok {
		return p.EgressAddr(ctx)
	}
	return netip.Addr{}, ErrUnavailable
}

func (f filled) Connect(ctx context.Context, addr string) (net.Conn, error) {
	if p, ok := f.Provider.(Connector); ok {
		return p.Connect(ctx, addr)
	}
	return (&net.Dialer{Timeout: ConnectWait}).DialContext(ctx, "tcp", addr)
}
