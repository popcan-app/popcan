package fleet

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"math"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrNotRunning = errors.New("fleet: device is not running")
	ErrBusy       = errors.New("fleet: too many connections")
)

const (
	desiredRunning = "running"
	desiredStopped = "stopped"
	maxDevices     = 64
)

type Device struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Kind      devices.Kind      `json:"kind" enum:"phone,tablet"`
	State     devices.State     `json:"state" enum:"stopped,starting,running,failed,missing"`
	Desired   string            `json:"desired" enum:"running,stopped"`
	Resources devices.Resources `json:"resources"`
	Identity  map[string]string `json:"identity"`
	Image     string            `json:"image,omitempty"`
	ImageID   string            `json:"imageId,omitempty" doc:"Content digest of the image the device runs"`
	Created   time.Time         `json:"created"`
	Connected bool              `json:"connected"`
	Ready     bool              `json:"ready"`
	Features  []string          `json:"features"`
}

type CreateInput struct {
	Name      string
	Kind      devices.Kind
	Resources devices.Resources
	Identity  map[string]string
}

type Options struct {
	Provider devices.Provider
	Queries  *db.Queries
	Now      func() time.Time
	Rand     io.Reader
	Log      *slog.Logger
	Dial     func(endpoint, token string) (*sidecar.Client, error)
	Pool     PoolLimits
}

type PoolLimits struct {
	Open      int
	Idle      int
	EventsBuf int
}

type Manager struct {
	p    devices.Provider
	q    *db.Queries
	now  func() time.Time
	rnd  io.Reader
	log  *slog.Logger
	dial func(endpoint, token string) (*sidecar.Client, error)
	lim  PoolLimits

	mu    sync.Mutex
	conns map[string]*conn
	cache map[string]devices.Device

	act      sync.Mutex
	activity map[string]activity
	updating sync.Map
	sidecars sync.Map
	ops      sync.Map
	revived  map[string]revival
	checked  map[string]revival
	reviving sync.WaitGroup
	wake     *wakeState

	hookMu   sync.Mutex
	onDelete []func(ctx context.Context, id string)
}

func New(o Options) *Manager {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Rand == nil {
		o.Rand = rand.Reader
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Dial == nil {
		o.Dial = func(e, t string) (*sidecar.Client, error) { return sidecar.NewClient(e, t, nil) }
	}
	if o.Pool.Open <= 0 {
		o.Pool.Open = 8
	}
	if o.Pool.Idle <= 0 {
		o.Pool.Idle = 4
	}
	if o.Pool.EventsBuf <= 0 {
		o.Pool.EventsBuf = 64
	}
	return &Manager{p: o.Provider, q: o.Queries, now: o.Now, rnd: o.Rand, log: o.Log, dial: o.Dial, lim: o.Pool, conns: map[string]*conn{}, cache: map[string]devices.Device{}, activity: map[string]activity{}, revived: map[string]revival{}, checked: map[string]revival{}, wake: newWakeState()}
}

var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

func (m *Manager) newID() (string, error) {
	b := make([]byte, 6)
	if _, err := io.ReadFull(m.rnd, b); err != nil {
		return "", err
	}
	return "d" + idEncoding.EncodeToString(b), nil
}

func (m *Manager) newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := io.ReadFull(m.rnd, b); err != nil {
		return "", err
	}
	return "pcs_" + strings.ToLower(idEncoding.EncodeToString(b)), nil
}

func (m *Manager) row(ctx context.Context, id string) (db.Device, error) {
	if !devices.ValidID(id) {
		return db.Device{}, devices.ErrNotFound
	}
	r, err := m.q.GetDevice(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.Device{}, devices.ErrNotFound
	}
	return r, err
}

func (m *Manager) view(r db.Device, d *devices.Device) Device {
	out := Device{
		ID: r.ID, Name: r.Name, Kind: devices.Kind(r.Kind), State: devices.Missing, Desired: r.State,
		Resources: devices.Resources{CPUMillis: int(r.CpuMillis), MemoryMiB: int(r.MemoryMib)},
		Identity:  map[string]string{}, Created: time.Unix(r.CreatedAt, 0).UTC(), Features: []string{},
	}
	_ = json.Unmarshal([]byte(r.Identity), &out.Identity)
	if d != nil {
		out.State, out.Image, out.ImageID = d.State, d.Image, d.ImageID
		if d.Resources != (devices.Resources{}) || out.Resources == (devices.Resources{}) {
			out.Resources = d.Resources
		}
	}
	m.mu.Lock()
	if c, ok := m.conns[r.ID]; ok {
		out.Connected, out.Features = c.status()
		out.Ready = c.isReady()
	}
	m.mu.Unlock()
	return out
}

func (m *Manager) List(ctx context.Context) ([]Device, error) {
	rows, err := m.q.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	live := map[string]devices.Device{}
	if list, err := m.p.List(ctx); err == nil {
		for _, d := range list {
			live[d.ID] = d
		}
		m.mu.Lock()
		m.cache = maps.Clone(live)
		m.mu.Unlock()
	} else {
		m.mu.Lock()
		live = maps.Clone(m.cache)
		m.mu.Unlock()
	}
	out := make([]Device, 0, len(rows))
	for _, r := range rows {
		var d *devices.Device
		if x, ok := live[r.ID]; ok {
			d = &x
		}
		out = append(out, m.view(r, d))
	}
	return out, nil
}

func (m *Manager) Get(ctx context.Context, id string) (Device, error) {
	r, err := m.row(ctx, id)
	if err != nil {
		return Device{}, err
	}
	d, err := m.p.Get(ctx, id)
	switch {
	case err == nil:
		return m.view(r, &d), nil
	case errors.Is(err, devices.ErrNotFound):
		return m.view(r, nil), nil
	}
	return Device{}, err
}

func (m *Manager) Counts(ctx context.Context) (total, running int) {
	n, err := m.q.CountDevices(ctx)
	if err != nil {
		return 0, 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.cache {
		if d.State == devices.Running {
			running++
		}
	}
	return int(n), min(running, int(n))
}

func (m *Manager) Create(ctx context.Context, in CreateInput) (Device, error) {
	id, err := m.newID()
	if err != nil {
		return Device{}, err
	}
	tok, err := m.newToken()
	if err != nil {
		return Device{}, err
	}
	if in.Identity == nil {
		in.Identity = map[string]string{}
	}
	spec := devices.Spec{ID: id, Name: strings.TrimSpace(in.Name), Kind: in.Kind, Resources: in.Resources, Identity: in.Identity, SidecarToken: tok}
	if err := spec.Validate(); err != nil {
		return Device{}, err
	}
	n, err := m.q.CountDevices(ctx)
	if err != nil {
		return Device{}, err
	}
	if n >= maxDevices {
		return Device{}, devices.ErrLimit
	}
	ident, _ := json.Marshal(spec.Identity)
	now := m.now().Unix()
	if err := m.q.CreateDevice(ctx, db.CreateDeviceParams{
		ID: id, Name: spec.Name, Kind: string(spec.Kind), State: desiredStopped, CpuMillis: int64(spec.Resources.CPUMillis), MemoryMib: int64(spec.Resources.MemoryMiB),
		Identity: string(ident), SidecarToken: tok, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return Device{}, err
	}
	if _, err := m.p.Create(ctx, spec); err != nil {
		_ = m.q.DeleteDevice(context.WithoutCancel(ctx), id)
		return Device{}, err
	}
	m.log.Info("device created", "device", id)
	return m.Get(ctx, id)
}

type UpdateInput struct {
	Name      *string
	Resources *devices.Resources
}

func (m *Manager) Update(ctx context.Context, id string, in UpdateInput) (Device, error) {
	if _, err := m.row(ctx, id); err != nil {
		return Device{}, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if !devices.ValidName(name) {
			return Device{}, devices.ErrInvalid
		}
		if err := m.q.RenameDevice(ctx, db.RenameDeviceParams{Name: name, UpdatedAt: m.now().Unix(), ID: id}); err != nil {
			return Device{}, err
		}
	}
	if in.Resources != nil {
		if !in.Resources.Valid() {
			return Device{}, devices.ErrInvalid
		}
		if err := m.p.Update(ctx, id, *in.Resources); err != nil {
			return Device{}, err
		}
		if err := m.q.SetDeviceResources(ctx, db.SetDeviceResourcesParams{CpuMillis: int64(in.Resources.CPUMillis), MemoryMib: int64(in.Resources.MemoryMiB), UpdatedAt: m.now().Unix(), ID: id}); err != nil {
			return Device{}, err
		}
	}
	return m.Get(ctx, id)
}

func (m *Manager) setDesired(ctx context.Context, id, state string) error {
	return m.q.SetDeviceState(ctx, db.SetDeviceStateParams{State: state, UpdatedAt: m.now().Unix(), ID: id})
}

func (m *Manager) op(id string) *sync.Mutex {
	mu, _ := m.ops.LoadOrStore(id, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

func (m *Manager) lock(id string) func() {
	mu := m.op(id)
	mu.Lock()
	return mu.Unlock
}

func (m *Manager) Start(ctx context.Context, id string) error {
	if _, err := m.row(ctx, id); err != nil {
		return err
	}
	defer m.lock(id)()
	if err := m.p.Start(ctx, id); err != nil {
		return err
	}
	if err := m.setDesired(ctx, id, desiredRunning); err != nil {
		return err
	}
	m.refresh(ctx, id)
	return nil
}

func (m *Manager) Stop(ctx context.Context, id string) error {
	if _, err := m.row(ctx, id); err != nil {
		return err
	}
	defer m.lock(id)()
	m.drop(id)
	if err := m.p.Stop(ctx, id); err != nil {
		return err
	}
	if err := m.setDesired(ctx, id, desiredStopped); err != nil {
		return err
	}
	m.refresh(ctx, id)
	return nil
}

func (m *Manager) Restart(ctx context.Context, id string) error {
	if err := m.Stop(ctx, id); err != nil {
		return err
	}
	return m.Start(ctx, id)
}

func (m *Manager) Delete(ctx context.Context, id string) error {
	if _, err := m.row(ctx, id); err != nil {
		return err
	}
	defer m.lock(id)()
	m.drop(id)
	if err := m.p.Delete(ctx, id); err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	m.mu.Lock()
	delete(m.cache, id)
	delete(m.revived, id)
	delete(m.checked, id)
	m.mu.Unlock()
	if err := m.q.DeleteDevice(ctx, id); err != nil {
		return err
	}
	m.hookMu.Lock()
	hooks := slices.Clone(m.onDelete)
	m.hookMu.Unlock()
	for _, f := range hooks {
		f(context.WithoutCancel(ctx), id)
	}
	return nil
}

func (m *Manager) OnDelete(f func(ctx context.Context, id string)) {
	m.hookMu.Lock()
	m.onDelete = append(m.onDelete, f)
	m.hookMu.Unlock()
}

func (m *Manager) Snapshots(ctx context.Context, id string) ([]devices.Snapshot, error) {
	if _, err := m.row(ctx, id); err != nil {
		return nil, err
	}
	return m.p.ListSnapshots(ctx, id)
}

func (m *Manager) CreateSnapshot(ctx context.Context, id, name string) (devices.Snapshot, error) {
	if _, err := m.row(ctx, id); err != nil {
		return devices.Snapshot{}, err
	}
	return m.p.CreateSnapshot(ctx, id, strings.TrimSpace(name))
}

func (m *Manager) RestoreSnapshot(ctx context.Context, id, snap string) error {
	if _, err := m.row(ctx, id); err != nil {
		return err
	}
	return m.p.RestoreSnapshot(ctx, id, snap)
}

func (m *Manager) DeleteSnapshot(ctx context.Context, id, snap string) error {
	if _, err := m.row(ctx, id); err != nil {
		return err
	}
	return m.p.DeleteSnapshot(ctx, id, snap)
}

func (m *Manager) refresh(ctx context.Context, id string) {
	d, err := m.p.Get(ctx, id)
	m.mu.Lock()
	switch {
	case err == nil:
		m.cache[id] = d
	case errors.Is(err, devices.ErrNotFound):
		delete(m.cache, id)
	}
	m.mu.Unlock()
	if err == nil {
		m.ensure(ctx, id, d)
	}
}

func (m *Manager) ensure(ctx context.Context, id string, d devices.Device) {
	if d.State != devices.Running || d.Endpoint == "" {
		m.drop(id)
		return
	}
	m.mu.Lock()
	c, ok := m.conns[id]
	m.mu.Unlock()
	if ok && c.endpoint == d.Endpoint {
		return
	}
	if ok {
		m.drop(id)
	}
	r, err := m.row(ctx, id)
	if err != nil {
		return
	}
	cl, err := m.dial(d.Endpoint, r.SidecarToken)
	if err != nil {
		m.log.Warn("device endpoint refused", "device", id)
		return
	}
	if r.PeerUid.Valid && r.PeerUid.Int64 >= 0 && r.PeerUid.Int64 <= math.MaxUint32 {
		cl = cl.WithPeer(uint32(r.PeerUid.Int64))
	}
	nc := newConn(id, d.Endpoint, cl, m.lim, m.log)
	nc.pinned = func(uid uint32) {
		if err := m.q.SetDevicePeerUID(context.Background(), db.SetDevicePeerUIDParams{PeerUid: sql.NullInt64{Int64: int64(uid), Valid: true}, ID: id}); err != nil {
			m.log.Warn("device peer uid not stored", "device", id)
		}
	}
	m.mu.Lock()
	if _, ok := m.conns[id]; ok {
		m.mu.Unlock()
		nc.close()
		return
	}
	m.conns[id] = nc
	m.mu.Unlock()
	nc.start()
}

func (m *Manager) drop(id string) {
	m.mu.Lock()
	c, ok := m.conns[id]
	delete(m.conns, id)
	m.mu.Unlock()
	if ok {
		c.close()
	}
}

func (m *Manager) conn(ctx context.Context, id string) (*conn, error) {
	if _, err := m.row(ctx, id); err != nil {
		return nil, err
	}
	m.mu.Lock()
	c, ok := m.conns[id]
	m.mu.Unlock()
	if ok {
		return c, nil
	}
	m.refresh(ctx, id)
	m.mu.Lock()
	c, ok = m.conns[id]
	m.mu.Unlock()
	if !ok {
		return nil, ErrNotRunning
	}
	return c, nil
}

func (m *Manager) Acquire(ctx context.Context, id string) (*deviceapi.Client, func(), error) {
	c, err := m.conn(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return c.acquire(ctx)
}

func (m *Manager) Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error {
	c, release, err := m.Acquire(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	return f(c)
}

func (m *Manager) Upload(ctx context.Context, id string, h deviceapi.UploadHeader, body io.Reader) (deviceapi.UploadResult, error) {
	c, err := m.conn(ctx, id)
	if err != nil {
		return deviceapi.UploadResult{}, err
	}
	return c.sidecar().Upload(ctx, h, body)
}

func (m *Manager) NetClient(ctx context.Context, id string) (netplan.Client, error) {
	c, err := m.conn(ctx, id)
	if err != nil {
		return nil, err
	}
	return c.sidecar(), nil
}

func (m *Manager) Socket(ctx context.Context, id, name string) (net.Conn, error) {
	c, err := m.conn(ctx, id)
	if err != nil {
		return nil, err
	}
	select {
	case c.side <- struct{}{}:
	default:
		return nil, sidecar.ErrBusy
	}
	conn, err := c.sidecar().Socket(ctx, name)
	if err != nil {
		<-c.side
		return nil, err
	}
	return &sideConn{Conn: conn, release: func() { <-c.side }}, nil
}

type sideConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (s *sideConn) Close() error {
	err := s.Conn.Close()
	s.once.Do(s.release)
	return err
}

func (m *Manager) Subscribe(ctx context.Context, id string) (<-chan deviceapi.Event, func(), error) {
	c, err := m.conn(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	ch, cancel := c.subscribe()
	if err := c.waitConnected(ctx); err != nil {
		cancel()
		return nil, nil, err
	}
	return ch, cancel, nil
}

func (m *Manager) Run(ctx context.Context) {
	events, err := m.p.Events(ctx)
	if err != nil {
		events = nil
	}
	m.resume(ctx)
	m.reconcile(ctx)
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	defer m.closeAll()
	defer m.reviving.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			m.refresh(ctx, ev.DeviceID)
		case <-t.C:
			m.reconcile(ctx)
		}
	}
}

func (m *Manager) resume(ctx context.Context) {
	rows, err := m.q.ListDevices(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.State != desiredRunning {
			continue
		}
		if d, err := m.p.Get(ctx, r.ID); err == nil && d.State == devices.Stopped {
			if err := m.p.Start(ctx, r.ID); err != nil {
				m.log.Warn("device did not resume", "device", r.ID)
			}
		}
	}
}

func (m *Manager) reconcile(ctx context.Context) {
	list, err := m.p.List(ctx)
	if err != nil {
		return
	}
	live := map[string]devices.Device{}
	for _, d := range list {
		live[d.ID] = d
	}
	m.mu.Lock()
	m.cache = maps.Clone(live)
	ids := make([]string, 0, len(m.conns))
	for id := range m.conns {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		if _, ok := live[id]; !ok {
			m.drop(id)
		}
	}
	for id, d := range live {
		m.ensure(ctx, id, d)
		m.revive(ctx, id, d)
		m.updateSidecar(ctx, id, d)
	}
}

func (m *Manager) closeAll() {
	m.mu.Lock()
	conns := m.conns
	m.conns = map[string]*conn{}
	m.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

func (m *Manager) Close() error {
	m.closeAll()
	return nil
}
