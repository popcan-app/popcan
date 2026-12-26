package remote

import (
	"context"
	"net"
	"net/netip"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	freeWait = 15 * time.Second
	// lookAgain is how soon the events follow a phone that has moved.
	lookAgain = 10 * time.Second
)

// Place is where the phone is now.
type Place struct {
	// Machine is empty for the main machine.
	Machine string
	Phone   devices.Provider
	Free    func(ctx context.Context) (int64, error)
	// Arch is its processor in the words of Go, empty while it is not known.
	Arch string
	// Volumes of another machine are names only copies.Engine can use.
	Volumes devices.VolumeKeeper
}

// Placed is the phone's provider wherever the phone is: each call goes to the machine it is on at that moment.
type Placed struct {
	where func(ctx context.Context) (Place, error)
	look  time.Duration
}

var _ devices.Full = (*Placed)(nil)

func NewPlaced(where func(ctx context.Context) (Place, error)) *Placed {
	return &Placed{where: where, look: lookAgain}
}

func on[T any](ctx context.Context, p *Placed, f func(devices.Full) (T, error)) (T, error) {
	at, err := p.where(ctx)
	if err != nil {
		var none T
		return none, err
	}
	return f(devices.Fill(at.Phone))
}

func (p *Placed) do(ctx context.Context, f func(devices.Full) error) error {
	_, err := on(ctx, p, func(d devices.Full) (struct{}, error) { return struct{}{}, f(d) })
	return err
}

// Volumes are those of the machine the phone is on.
func (p *Placed) Volumes(ctx context.Context) (devices.VolumeKeeper, error) {
	at, err := p.where(ctx)
	return at.Volumes, err
}

// Free is fleet.Options.Free for the disk of the phone's machine.
func (p *Placed) Free() (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), freeWait)
	defer cancel()
	at, err := p.where(ctx)
	if err != nil {
		return 0, err
	}
	if at.Free == nil {
		return 0, devices.ErrUnavailable
	}
	return at.Free(ctx)
}

// Arch is the processor of the phone's machine in the words of Go, empty while it is not known.
func (p *Placed) Arch() string {
	ctx, cancel := context.WithTimeout(context.Background(), freeWait)
	defer cancel()
	at, err := p.where(ctx)
	if err != nil {
		return ""
	}
	return at.Arch
}

func (p *Placed) Create(ctx context.Context, spec devices.Spec) (devices.Device, error) {
	return on(ctx, p, func(d devices.Full) (devices.Device, error) { return d.Create(ctx, spec) })
}

func (p *Placed) Get(ctx context.Context, id string) (devices.Device, error) {
	return on(ctx, p, func(d devices.Full) (devices.Device, error) { return d.Get(ctx, id) })
}

func (p *Placed) List(ctx context.Context) ([]devices.Device, error) {
	return on(ctx, p, func(d devices.Full) ([]devices.Device, error) { return d.List(ctx) })
}

func (p *Placed) Start(ctx context.Context, id string) error {
	return p.do(ctx, func(d devices.Full) error { return d.Start(ctx, id) })
}

func (p *Placed) Stop(ctx context.Context, id string) error {
	return p.do(ctx, func(d devices.Full) error { return d.Stop(ctx, id) })
}

func (p *Placed) Delete(ctx context.Context, id string) error {
	return p.do(ctx, func(d devices.Full) error { return d.Delete(ctx, id) })
}

func (p *Placed) Update(ctx context.Context, id string, r devices.Resources) error {
	return p.do(ctx, func(d devices.Full) error { return d.Update(ctx, id, r) })
}

func (p *Placed) DataID(ctx context.Context, id string) (string, error) {
	return on(ctx, p, func(d devices.Full) (string, error) { return d.DataID(ctx, id) })
}

func (p *Placed) CreateSnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	return on(ctx, p, func(d devices.Full) (devices.Snapshot, error) { return d.CreateSnapshot(ctx, id, name, peer) })
}

func (p *Placed) ListSnapshots(ctx context.Context, id string) ([]devices.Snapshot, error) {
	return on(ctx, p, func(d devices.Full) ([]devices.Snapshot, error) { return d.ListSnapshots(ctx, id) })
}

func (p *Placed) RestoreSnapshot(ctx context.Context, id, snap string) error {
	return p.do(ctx, func(d devices.Full) error { return d.RestoreSnapshot(ctx, id, snap) })
}

func (p *Placed) DeleteSnapshot(ctx context.Context, id, snap string) error {
	return p.do(ctx, func(d devices.Full) error { return d.DeleteSnapshot(ctx, id, snap) })
}

func (p *Placed) UpdateImage(ctx context.Context, id, ref string) (devices.ImageChange, error) {
	return on(ctx, p, func(d devices.Full) (devices.ImageChange, error) { return d.UpdateImage(ctx, id, ref) })
}

func (p *Placed) PullImage(ctx context.Context, id string, said func(devices.Fetched)) (devices.ImageChange, error) {
	return on(ctx, p, func(d devices.Full) (devices.ImageChange, error) { return d.PullImage(ctx, id, said) })
}

func (p *Placed) HasImage(ctx context.Context) (bool, error) {
	return on(ctx, p, func(d devices.Full) (bool, error) { return d.HasImage(ctx) })
}

func (p *Placed) FetchImage(ctx context.Context, said func(devices.Fetched)) error {
	return p.do(ctx, func(d devices.Full) error { return d.FetchImage(ctx, said) })
}

func (p *Placed) RemoveImage(ctx context.Context, ref string) error {
	return p.do(ctx, func(d devices.Full) error { return d.RemoveImage(ctx, ref) })
}

func (p *Placed) PullSidecar(ctx context.Context) error {
	return p.do(ctx, func(d devices.Full) error { return d.PullSidecar(ctx) })
}

func (p *Placed) UpdateSidecar(ctx context.Context, id string) (bool, error) {
	return on(ctx, p, func(d devices.Full) (bool, error) { return d.UpdateSidecar(ctx, id) })
}

func (p *Placed) WriteToken(ctx context.Context, id, token string) error {
	return p.do(ctx, func(d devices.Full) error { return d.WriteToken(ctx, id, token) })
}

func (p *Placed) Stale(ctx context.Context, id string) (bool, error) {
	return on(ctx, p, func(d devices.Full) (bool, error) { return d.Stale(ctx, id) })
}

func (p *Placed) Fault(ctx context.Context, id string) (devices.Fault, error) {
	return on(ctx, p, func(d devices.Full) (devices.Fault, error) { return d.Fault(ctx, id) })
}

func (p *Placed) DataUsage(ctx context.Context, id string) (int64, error) {
	return on(ctx, p, func(d devices.Full) (int64, error) { return d.DataUsage(ctx, id) })
}

func (p *Placed) DiskUsage(ctx context.Context, keep string) (devices.DiskUsage, error) {
	return on(ctx, p, func(d devices.Full) (devices.DiskUsage, error) { return d.DiskUsage(ctx, keep) })
}

func (p *Placed) Reach(ctx context.Context) error {
	return p.do(ctx, func(d devices.Full) error { return d.Reach(ctx) })
}

func (p *Placed) EgressAddr(ctx context.Context) (netip.Addr, error) {
	return on(ctx, p, func(d devices.Full) (netip.Addr, error) { return d.EgressAddr(ctx) })
}

func (p *Placed) Connect(ctx context.Context, addr string) (net.Conn, error) {
	return on(ctx, p, func(d devices.Full) (net.Conn, error) { return d.Connect(ctx, addr) })
}

// Events are those of the machine the phone is on, and of the next one soon after it moved.
func (p *Placed) Events(ctx context.Context) (<-chan devices.Event, error) {
	out := make(chan devices.Event, 64)
	machine, in, stop := p.follow(ctx)
	go func() {
		defer close(out)
		defer func() { stop() }()
		t := time.NewTicker(p.look)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case e, ok := <-in:
				if !ok {
					in = nil
					continue
				}
				select {
				case out <- e:
				default:
				}
			case <-t.C:
				if at, err := p.where(ctx); err == nil && (at.Machine != machine || in == nil) {
					stop()
					machine, in, stop = p.follow(ctx)
				}
			}
		}
	}()
	return out, nil
}

func (p *Placed) follow(ctx context.Context) (string, <-chan devices.Event, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	at, err := p.where(ctx)
	if err != nil {
		return "", nil, cancel
	}
	in, err := at.Phone.Events(ctx)
	if err != nil {
		in = nil
	}
	return at.Machine, in, cancel
}
