package remote

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxPhones = 64
	maxCopies = 256
	maxLine   = 300
	maxEvent  = 4 << 10
	maxBytes  = 1 << 50

	eventPause = 20 * time.Millisecond
	streamMin  = time.Second
	streamMax  = 30 * time.Second
)

func nothing(v any) bool { return v == nil }

func (p *Provider) endpoint() string {
	return "http://" + netip.AddrPortFrom(p.o.Address, wire.PortPhone).String()
}

// seen is a device as this machine sees it: its sidecar is reached through the tunnel alone.
func (p *Provider) seen(d devices.Device) devices.Device {
	d.Endpoint = ""
	if d.State == devices.Running {
		d.Endpoint = p.endpoint()
	}
	if d.Identity == nil {
		d.Identity = map[string]string{}
	}
	return d
}

func validDevice(d devices.Device) bool {
	switch d.State {
	case devices.Stopped, devices.Starting, devices.Running, devices.Failed:
	default:
		return false
	}
	return devices.ValidID(d.ID) && devices.ValidName(d.Name) && devices.ValidKind(d.Kind) && d.Resources.Valid() && devices.ValidIdentity(d.Identity) && validRef(d.Image) && validRef(d.ImageID)
}

func validRef(s string) bool {
	return len(s) <= 512 && !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' })
}

func validCopy(id string) func(devices.Snapshot) bool {
	return func(s devices.Snapshot) bool {
		return devices.ValidID(s.ID) && s.DeviceID == id && devices.ValidSnapshotName(s.Name) && s.Size >= 0 && s.Size <= maxBytes
	}
}

func validChange(c devices.ImageChange) bool {
	return c.From != "" && c.To != "" && validRef(c.From) && validRef(c.To) &&
		c.Changed == (strings.TrimPrefix(c.From, "sha256:") != strings.TrimPrefix(c.To, "sha256:"))
}

func (p *Provider) Create(ctx context.Context, spec devices.Spec) (devices.Device, error) {
	d, err := order(ctx, p, wire.PhoneCreate, wire.Phone{Spec: &spec}, nil, func(d devices.Device) bool { return d.ID == spec.ID && validDevice(d) })
	if err != nil {
		return devices.Device{}, err
	}
	return p.seen(d), nil
}

func (p *Provider) Get(ctx context.Context, id string) (devices.Device, error) {
	d, err := ask(ctx, p, wire.AskPhone, wire.Phone{ID: id}, func(d devices.Device) bool { return d.ID == id && validDevice(d) })
	if err != nil {
		return devices.Device{}, err
	}
	return p.seen(d), nil
}

func (p *Provider) List(ctx context.Context) ([]devices.Device, error) {
	list, err := ask(ctx, p, wire.AskPhones, wire.Phone{}, func(l []devices.Device) bool {
		return len(l) <= maxPhones && !slices.ContainsFunc(l, func(d devices.Device) bool { return !validDevice(d) })
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i] = p.seen(list[i])
	}
	return list, nil
}

func (p *Provider) Start(ctx context.Context, id string) error {
	_, err := again(ctx, p, wire.PhoneStart, wire.Phone{ID: id}, nil, nothing)
	return err
}

func (p *Provider) Stop(ctx context.Context, id string) error {
	_, err := again(ctx, p, wire.PhoneStop, wire.Phone{ID: id}, nil, nothing)
	return err
}

func (p *Provider) Delete(ctx context.Context, id string) error {
	_, err := order(ctx, p, wire.PhoneDelete, wire.Phone{ID: id}, nil, nothing)
	return err
}

func (p *Provider) Update(ctx context.Context, id string, r devices.Resources) error {
	_, err := again(ctx, p, wire.PhoneResources, wire.Phone{ID: id, Resources: &r}, nil, nothing)
	return err
}

func (p *Provider) DataID(ctx context.Context, id string) (string, error) {
	return ask(ctx, p, wire.AskData, wire.Phone{ID: id}, func(s string) bool { return s == "" || devices.ValidID(s) })
}

func (p *Provider) CreateSnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	return order(ctx, p, wire.PhoneCopy, wire.Phone{ID: id, Name: name, Peer: peer}, nil, func(s devices.Snapshot) bool {
		return validCopy(id)(s) && s.Name == name && (s.Peer == nil) == (peer == nil) && (peer == nil || *s.Peer == *peer)
	})
}

func (p *Provider) ListSnapshots(ctx context.Context, id string) ([]devices.Snapshot, error) {
	list, err := ask(ctx, p, wire.AskCopies, wire.Phone{ID: id}, func(l []devices.Snapshot) bool {
		known, valid := map[string]bool{}, validCopy(id)
		for _, s := range l {
			if known[s.ID] || !valid(s) {
				return false
			}
			known[s.ID] = true
		}
		return len(l) <= maxCopies
	})
	if err == nil && list == nil {
		list = []devices.Snapshot{}
	}
	return list, err
}

func (p *Provider) RestoreSnapshot(ctx context.Context, id, snap string) error {
	_, err := again(ctx, p, wire.PhoneRestore, wire.Phone{ID: id, Snapshot: snap}, nil, nothing)
	return err
}

func (p *Provider) DeleteSnapshot(ctx context.Context, id, snap string) error {
	_, err := order(ctx, p, wire.PhoneCopyRemove, wire.Phone{ID: id, Snapshot: snap}, nil, nothing)
	return err
}

// UpdateImage is not repeated: a second answer would say that nothing changed, and the way back would be lost.
func (p *Provider) UpdateImage(ctx context.Context, id, ref string) (devices.ImageChange, error) {
	return order(ctx, p, wire.PhoneImage, wire.Phone{ID: id, Image: ref}, nil, validChange)
}

func (p *Provider) PullImage(ctx context.Context, id string, said func(devices.Fetched)) (devices.ImageChange, error) {
	return again(ctx, p, wire.PhonePull, wire.Phone{ID: id}, said, validChange)
}

func (p *Provider) HasImage(ctx context.Context) (bool, error) {
	return ask[bool](ctx, p, wire.AskHasImage, wire.Phone{}, nil)
}

// FetchImage ends with ctx for the caller alone: the machine goes on, and the next one finds what has arrived.
func (p *Provider) FetchImage(ctx context.Context, said func(devices.Fetched)) error {
	_, err := again(ctx, p, wire.PhoneFetch, wire.Phone{}, said, nothing)
	return err
}

func (p *Provider) RemoveImage(ctx context.Context, ref string) error {
	_, err := again(ctx, p, wire.PhoneImageRemove, wire.Phone{Image: ref}, nil, nothing)
	return err
}

func (p *Provider) PullSidecar(ctx context.Context) error {
	_, err := again(ctx, p, wire.PhoneSidecarPull, wire.Phone{}, nil, nothing)
	return err
}

func (p *Provider) UpdateSidecar(ctx context.Context, id string) (bool, error) {
	return order[bool](ctx, p, wire.PhoneSidecar, wire.Phone{ID: id}, nil, nil)
}

func (p *Provider) WriteToken(ctx context.Context, id, token string) error {
	_, err := again(ctx, p, wire.PhoneToken, wire.Phone{ID: id, Token: token}, nil, nothing)
	return err
}

func (p *Provider) Stale(ctx context.Context, id string) (bool, error) {
	return ask[bool](ctx, p, wire.AskStale, wire.Phone{ID: id}, nil)
}

func (p *Provider) Fault(ctx context.Context, id string) (devices.Fault, error) {
	f, err := ask[devices.Fault](ctx, p, wire.AskFault, wire.Phone{ID: id}, nil)
	f.Refused = textcap.Line(f.Refused, maxLine)
	f.Lines = textcap.List(f.Lines, devices.MaxFaultLines, maxLine)
	return f, err
}

func (p *Provider) DataUsage(ctx context.Context, id string) (int64, error) {
	return ask(ctx, p, wire.AskSize, wire.Phone{ID: id}, func(n int64) bool { return n >= 0 && n <= maxBytes })
}

func (p *Provider) DiskUsage(ctx context.Context, keep string) (devices.DiskUsage, error) {
	return ask(ctx, p, wire.AskDisk, wire.Phone{Keep: keep}, func(u devices.DiskUsage) bool {
		return u.Valid() && u.MoreBytes <= maxBytes && u.Agents <= maxBytes &&
			!slices.ContainsFunc(u.Devices, func(d devices.DeviceDisk) bool {
				return d.Data > maxBytes || d.Snapshots > maxBytes || d.Containers > maxBytes
			}) && !slices.ContainsFunc(u.Images, func(i devices.ImageDisk) bool { return i.Bytes > maxBytes })
	})
}

// EgressAddr is the machine's own address on the network of its phone. That it leads on to this machine is up to the machine.
func (p *Provider) EgressAddr(ctx context.Context) (netip.Addr, error) {
	return ask(ctx, p, wire.AskEgress, wire.Phone{}, func(a netip.Addr) bool { return a.IsGlobalUnicast() && a.Zone() == "" && !a.Is4In6() })
}

// Reach has nothing to do: the machine joins the network of its phone by itself.
func (p *Provider) Reach(context.Context) error { return nil }

// Connect leads to the phone's sidecar and nowhere else.
func (p *Provider) Connect(ctx context.Context, addr string) (net.Conn, error) {
	to := netip.AddrPortFrom(p.o.Address, wire.PortPhone)
	if addr != to.String() {
		return nil, wire.ErrAway
	}
	ctx, cancel := context.WithTimeout(ctx, connectWait)
	defer cancel()
	return p.o.Net.Dial(ctx, to)
}

func (p *Provider) Facts(ctx context.Context) (wire.Facts, error) {
	var f wire.Facts
	err := p.call(ctx, askWait, http.MethodGet, wire.FactsPath, nil, http.StatusOK, &f)
	if err != nil {
		return wire.Facts{}, err
	}
	return f, nil
}

// Free is the free space of the disk the phone is on.
func (p *Provider) Free(ctx context.Context) (int64, error) {
	f, err := p.Facts(ctx)
	return f.DiskFree, err
}

// Events are hints. While the line is broken there are none.
func (p *Provider) Events(ctx context.Context) (<-chan devices.Event, error) {
	ch, ready := make(chan devices.Event, 64), make(chan struct{})
	go func() {
		defer close(ch)
		wait, first := streamMin, ready
		for ctx.Err() == nil {
			began := time.Now()
			p.stream(ctx, ch, func() {
				if first != nil {
					close(first)
					first = nil
				}
			})
			if time.Since(began) > streamMax {
				wait = streamMin
			}
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
			wait = min(2*wait, streamMax)
		}
	}()
	select {
	case <-ready:
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
	}
	return ch, nil
}

func (p *Provider) stream(ctx context.Context, ch chan<- devices.Event, open func()) {
	if p.quiet() {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p.mu.Lock()
	p.endStream = cancel
	p.mu.Unlock()
	res, err := p.request(ctx, http.MethodGet, wire.EventsPath, nil)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return
	}
	open()
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(make([]byte, 0, 512), maxEvent)
	for lines.Scan() {
		var e wire.Event
		if len(bytes.TrimSpace(lines.Bytes())) == 0 {
			continue
		}
		if err := wire.Decode(bytes.NewReader(lines.Bytes()), maxEvent, &e); err != nil {
			_ = p.nonsense(wire.EventsPath, err)
			return
		}
		select {
		case ch <- *e.Phone:
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(eventPause):
		}
	}
}
