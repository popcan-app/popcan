package fake

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/sidecar"
)

const maxDevices = 64

type snapshot struct {
	meta devices.Snapshot
	data deviceapitest.State
}

type device struct {
	d     devices.Device
	token string
	data  deviceapitest.State
	id    string
	dev   *deviceapitest.Server
	srv   *http.Server
	snaps map[string]snapshot
}

type Provider struct {
	mu      sync.Mutex
	devs    map[string]*device
	lost    map[string]*device
	subs    map[chan devices.Event]struct{}
	now     func() time.Time
	seq     int
	initial func() deviceapitest.State
	images  map[string]string
	broken  map[string]bool
	removed []string
	usage   map[string]int64
	imgUse  []devices.ImageDisk
	ca      func(ctx context.Context, device string) []byte
	onSwap  func()
	onPull  func(context.Context, func(devices.Fetched)) error
	trials  map[string]bool
	halves  map[string]string
	marks   map[string]devices.Mark
	drops   int
	fit     func(phonefit.Job) (phonefit.Report, error)
	fits    []phonefit.Job
}

const (
	DefaultImage   = "fake"
	DefaultImageID = "sha256:fake0001"
)

func New(now func() time.Time) *Provider {
	if now == nil {
		now = time.Now
	}
	return &Provider{devs: map[string]*device{}, lost: map[string]*device{}, subs: map[chan devices.Event]struct{}{}, now: now, initial: deviceapitest.Default, images: map[string]string{DefaultImage: DefaultImageID}, broken: map[string]bool{DefaultImageID: false}, usage: map[string]int64{}, imgUse: DefaultImageUsage()}
}

func DefaultImageUsage() []devices.ImageDisk {
	return []devices.ImageDisk{{Role: devices.ImageDevice, Bytes: 3 << 30}, {Role: devices.ImageServer, Bytes: 150 << 20}}
}

func (p *Provider) SetImageUsage(images []devices.ImageDisk) {
	p.mu.Lock()
	p.imgUse = slices.Clone(images)
	p.mu.Unlock()
}

func (p *Provider) SetInitial(f func() deviceapitest.State) {
	p.mu.Lock()
	p.initial = f
	p.mu.Unlock()
}

// SetCA gives each device the CA it trusts as a system CA from its next start, like
// POPCAN_CA_CERTS on the Docker provider.
func (p *Provider) SetCA(f func(ctx context.Context, device string) []byte) {
	p.mu.Lock()
	p.ca = f
	p.mu.Unlock()
}

func (p *Provider) PublishImage(ref, imageID string, healthy bool) {
	p.mu.Lock()
	p.images[ref] = imageID
	p.broken[imageID] = !healthy
	p.mu.Unlock()
}

func (p *Provider) SetDataUsage(id string, bytes int64) {
	p.mu.Lock()
	p.usage[id] = bytes
	p.mu.Unlock()
}

func (p *Provider) Device(id string) *deviceapitest.Server {
	p.mu.Lock()
	defer p.mu.Unlock()
	if d, ok := p.devs[id]; ok {
		return d.dev
	}
	return nil
}

func (p *Provider) emit(id string, s devices.State) {
	for ch := range p.subs {
		select {
		case ch <- devices.Event{DeviceID: id, State: s}:
		default:
		}
	}
}

func (p *Provider) get(id string) (*device, error) {
	if !devices.ValidID(id) {
		return nil, devices.ErrNotFound
	}
	d, ok := p.devs[id]
	if !ok {
		return nil, devices.ErrNotFound
	}
	return d, nil
}

func clone(d devices.Device) devices.Device {
	d.Identity = maps.Clone(d.Identity)
	if d.Identity == nil {
		d.Identity = map[string]string{}
	}
	return d
}

func (p *Provider) Create(_ context.Context, spec devices.Spec) (devices.Device, error) {
	if err := spec.Validate(); err != nil {
		return devices.Device{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.devs[spec.ID]; ok {
		return devices.Device{}, devices.ErrExists
	}
	if len(p.devs) >= maxDevices {
		return devices.Device{}, devices.ErrLimit
	}
	d := &device{
		d:     devices.Device{ID: spec.ID, Name: spec.Name, Kind: spec.Kind, State: devices.Stopped, Resources: spec.Resources, Identity: maps.Clone(spec.Identity), Image: DefaultImage, ImageID: p.images[DefaultImage], Created: p.now()},
		token: spec.SidecarToken,
		data:  p.initial(),
		snaps: map[string]snapshot{},
	}
	if spec.Kind == devices.Tablet {
		d.data.Displays[0].Width, d.data.Displays[0].Height, d.data.Displays[0].DPI = 1600, 2560, 320
	}
	was := p.lost[spec.ID]
	if spec.DataID != "" && was != nil && was.id != "" && was.id != spec.DataID {
		return devices.Device{}, devices.ErrExists
	}
	d.id = spec.DataID
	if was != nil {
		d.snaps = was.snaps
		if was.id != "" {
			d.data, d.id = was.data, was.id
		}
		delete(p.lost, spec.ID)
	}
	if d.id == "" {
		p.seq++
		d.id = fmt.Sprintf("d%06d", p.seq)
	}
	p.devs[spec.ID] = d
	return clone(d.d), nil
}

func (p *Provider) Get(_ context.Context, id string) (devices.Device, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return devices.Device{}, err
	}
	return clone(d.d), nil
}

func (p *Provider) List(context.Context) ([]devices.Device, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]devices.Device, 0, len(p.devs))
	for _, id := range slices.Sorted(maps.Keys(p.devs)) {
		out = append(out, clone(p.devs[id].d))
	}
	return out, nil
}

func (p *Provider) WriteToken(_ context.Context, id, token string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err == nil && d.d.State != devices.Running {
		d.token = token
	}
	return err
}

func (p *Provider) Start(ctx context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return err
	}
	if d.d.State == devices.Running {
		return nil
	}
	if _, half := p.halves[id]; half {
		return devices.ErrUnfinished
	}
	if p.broken[d.d.ImageID] {
		d.d.State = devices.Failed
		return devices.ErrUnavailable
	}
	if p.ca != nil {
		d.data.CAs = slices.DeleteFunc(d.data.CAs, func(c deviceapi.CACert) bool { return c.Source == "boot" })
		if c, ok := deviceapitest.BootCA(p.ca(ctx, id)); ok {
			d.data.CAs = append(d.data.CAs, c)
		}
	}
	d.dev = deviceapitest.New(d.data)
	dev := d.dev
	sc := &sidecar.Server{Token: d.token, Net: &plane{}, Dialer: sidecar.DialerFunc(func(_ context.Context, s sidecar.Socket) (net.Conn, error) {
		switch s {
		case sidecar.SocketDevice:
			return dev.Pipe(), nil
		case sidecar.SocketPackages:
			return dev.UploadPipe(), nil
		}
		if c, ok := dev.SidePipe(strings.TrimPrefix(string(s), "popcan.")); ok {
			return c, nil
		}
		return nil, sidecar.ErrUnsupported
	})}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return devices.ErrUnavailable
	}
	d.srv = &http.Server{Handler: sc.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func(s *http.Server) { _ = s.Serve(ln) }(d.srv)
	d.d.Endpoint = "http://" + ln.Addr().String()
	d.d.State = devices.Running
	p.emit(id, devices.Running)
	return nil
}

func (p *Provider) stop(d *device) {
	if d.d.State != devices.Running {
		return
	}
	_ = d.srv.Close()
	d.data = d.dev.State()
	d.srv, d.dev = nil, nil
	d.d.Endpoint = ""
	d.d.State = devices.Stopped
	p.emit(d.d.ID, devices.Stopped)
}

func (p *Provider) Stop(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return err
	}
	p.stop(d)
	return nil
}

func (p *Provider) Delete(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return err
	}
	p.stop(d)
	delete(p.devs, id)
	delete(p.halves, id)
	delete(p.marks, id)
	p.emit(id, devices.Missing)
	return nil
}

// Lose removes a device by hand, past the server: its containers, with data its data too. Its snapshots stay.
func (p *Provider) Lose(id string, data bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := p.devs[id]
	if d == nil {
		return
	}
	p.stop(d)
	delete(p.devs, id)
	if data {
		d.id = ""
	}
	p.lost[id] = d
	p.emit(id, devices.Missing)
}

func (p *Provider) DataID(_ context.Context, id string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return "", err
	}
	return d.id, nil
}

func (p *Provider) Update(_ context.Context, id string, r devices.Resources) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return err
	}
	if !r.Valid() {
		return devices.ErrInvalid
	}
	d.d.Resources = r
	return nil
}

func (p *Provider) CreateSnapshot(_ context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return devices.Snapshot{}, err
	}
	if !devices.ValidSnapshotName(name) {
		return devices.Snapshot{}, devices.ErrInvalid
	}
	if d.d.State == devices.Running {
		return devices.Snapshot{}, devices.ErrState
	}
	if _, half := p.halves[id]; half {
		return devices.Snapshot{}, devices.ErrUnfinished
	}
	if len(d.snaps) >= 32 {
		return devices.Snapshot{}, devices.ErrLimit
	}
	p.seq++
	s := snapshot{meta: devices.Snapshot{ID: fmt.Sprintf("s%06d", p.seq), DeviceID: id, Name: name, Created: p.now(), Peer: peer}, data: d.data}
	d.snaps[s.meta.ID] = s
	return s.meta, nil
}

func (p *Provider) DataVolume(id string) string           { return "data-" + id }
func (p *Provider) SnapshotVolume(id, snap string) string { return "snap-" + id + "-" + snap }

func (p *Provider) EmptySnapshot(_ context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return devices.Snapshot{}, err
	}
	p.seq++
	s := snapshot{meta: devices.Snapshot{ID: fmt.Sprintf("s%06d", p.seq), DeviceID: id, Name: name, Created: p.now(), Peer: peer}, data: d.data}
	d.snaps[s.meta.ID] = s
	return s.meta, nil
}

func (p *Provider) ListSnapshots(_ context.Context, id string) ([]devices.Snapshot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return nil, err
	}
	out := make([]devices.Snapshot, 0, len(d.snaps))
	for _, k := range slices.Sorted(maps.Keys(d.snaps)) {
		out = append(out, d.snaps[k].meta)
	}
	return out, nil
}

func (p *Provider) RestoreSnapshot(_ context.Context, id, snap string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return err
	}
	s, ok := d.snaps[snap]
	if !ok {
		return devices.ErrNotFound
	}
	if d.d.State == devices.Running {
		return devices.ErrState
	}
	d.data = s.data
	delete(p.halves, id)
	return nil
}

func (p *Provider) DeleteSnapshot(_ context.Context, id, snap string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return err
	}
	if _, ok := d.snaps[strings.TrimSpace(snap)]; !ok {
		return devices.ErrNotFound
	}
	delete(d.snaps, snap)
	return nil
}

func (p *Provider) RemoveImage(_ context.Context, ref string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, ok := p.images[ref]
	if !ok {
		id = ref
	}
	for _, d := range p.devs {
		if d.d.ImageID == id {
			return devices.ErrState
		}
	}
	for r, i := range p.images {
		if i == id {
			delete(p.images, r)
		}
	}
	delete(p.broken, id)
	p.removed = append(p.removed, id)
	return nil
}

func (p *Provider) RemovedImages() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.removed)
}

// OnPullImage calls f for the download of each PullImage; an error of it is the answer.
func (p *Provider) OnPullImage(f func(ctx context.Context, said func(devices.Fetched)) error) {
	p.mu.Lock()
	p.onPull = f
	p.mu.Unlock()
}

func (p *Provider) PullImage(ctx context.Context, id string, said func(devices.Fetched)) (devices.ImageChange, error) {
	p.mu.Lock()
	f := p.onPull
	p.mu.Unlock()
	if f != nil {
		if err := f(ctx, said); err != nil {
			return devices.ImageChange{}, err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return devices.ImageChange{}, err
	}
	to, ok := p.images[DefaultImage]
	if !ok {
		return devices.ImageChange{}, devices.ErrUnavailable
	}
	return devices.ImageChange{From: d.d.ImageID, To: to, Changed: to != d.d.ImageID}, nil
}

// OnUpdateImage calls f each time an image is swapped, before the swap.
func (p *Provider) OnUpdateImage(f func()) {
	p.mu.Lock()
	p.onSwap = f
	p.mu.Unlock()
}

func (p *Provider) UpdateImage(_ context.Context, id, ref string) (devices.ImageChange, error) {
	p.mu.Lock()
	f := p.onSwap
	p.mu.Unlock()
	if f != nil {
		f()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.get(id)
	if err != nil {
		return devices.ImageChange{}, err
	}
	if d.d.State == devices.Running {
		return devices.ImageChange{}, devices.ErrState
	}
	if ref == "" {
		ref = DefaultImage
	}
	to, ok := p.images[ref]
	if _, known := p.broken[ref]; !ok && known {
		to, ok = ref, true
	}
	if !ok {
		return devices.ImageChange{}, devices.ErrUnavailable
	}
	ch := devices.ImageChange{From: d.d.ImageID, To: to, Changed: to != d.d.ImageID}
	if ch.Changed {
		d.d.Image, d.d.ImageID, d.d.State = ref, to, devices.Stopped
	}
	return ch, nil
}

func (p *Provider) DataUsage(_ context.Context, id string) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.get(id); err != nil {
		return 0, err
	}
	if n, ok := p.usage[id]; ok {
		return n, nil
	}
	return 1 << 30, nil
}

func (p *Provider) DiskUsage(_ context.Context, keep string) (devices.DiskUsage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := devices.DiskUsage{Images: slices.Clone(p.imgUse)}
	all := make([]devices.DeviceDisk, 0, len(p.devs))
	for id, d := range p.devs {
		data, ok := p.usage[id]
		if !ok {
			data = 1 << 30
		}
		all = append(all, devices.DeviceDisk{ID: id, Data: data, Snapshots: int64(len(d.snaps)) * data})
	}
	out.Devices, out.MoreDevices, out.MoreBytes = devices.CapDevices(all, keep)
	return out, nil
}

func (p *Provider) Events(ctx context.Context) (<-chan devices.Event, error) {
	ch := make(chan devices.Event, 64)
	p.mu.Lock()
	p.subs[ch] = struct{}{}
	p.mu.Unlock()
	go func() {
		<-ctx.Done()
		p.mu.Lock()
		delete(p.subs, ch)
		close(ch)
		p.mu.Unlock()
	}()
	return ch, nil
}

func (p *Provider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, d := range p.devs {
		p.stop(d)
	}
	return nil
}
