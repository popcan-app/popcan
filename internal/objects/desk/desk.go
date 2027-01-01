package desk

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type Options struct {
	Store *store.Store
	// Secrets is the part of the Stash that keeps the secrets of storages and keys.
	Secrets  secrets.Store
	Runtimes Runtimes
	// Client makes the client of one storage, s3.New in the server.
	Client func(s objects.Storage, dial func(ctx context.Context) (net.Conn, error)) objects.Client
	// Title is the name of an app as people know it.
	Title func(ctx context.Context, app string) string
	Now   func() time.Time
	Log   *slog.Logger

	// Dial opens the pipe of an app Popcan runs for itself, on the machine of that name.
	Dial func(ctx context.Context, machine, app, service string, port int) (net.Conn, error)
	// Room is what is free on a disk of a machine and how large it is, 0 when that is not known. It is objects.ErrDiskAway
	// for a disk that is not connected.
	Room func(ctx context.Context, machine, disk string) (free, total int64, err error)
	// Disks are all disks a storage could lie on. Without it there is only the one each server starts from.
	Disks func(ctx context.Context) ([]rooms.DiskRoom, error)
	// DiskName is the owner's word for a disk.
	DiskName func(ctx context.Context, disk string) string
	// Allow says which addresses an outside storage may have; nil is dialguard.Network.
	Allow func(netip.Addr) bool
	// InBackups says that a place of the backups uses this bucket.
	InBackups func(address, bucket string) bool
	// Backed is what the backups know of a bucket on this disk. Without it none has one.
	Backed func(ctx context.Context, bucket, disk string) (objects.BucketBackup, objects.Warning)
	// New is what holds for a bucket this app would get on a server of the owner. Without it none has a backup.
	New func(ctx context.Context, app string, copies spec.Copies, disk string) objects.Warning
	// Gone hears of a bucket that was deleted with its files.
	Gone func(ctx context.Context, bucket string)
	// Moves and Gate are asked for when they are needed, since both are made with the desk. Either may be nil.
	Moves func() objects.MoveService
	Gate  func() objects.Gate
}

// Runtimes gives the engine of a machine, empty for the main one.
type Runtimes interface {
	Apps(ctx context.Context, machine string) (run.Runtime, error)
}

// Flushes is what a runtime can do beside its contract: write everything the disk of its apps still owes.
type Flushes interface {
	Flush(ctx context.Context, app string, placement int64) error
}

const (
	reader     = "storage"
	settleWait = time.Second
	dialWait   = 10 * time.Second
)

var errForbidden = errors.New("objects: this address is not allowed")

// Desk keeps storages, buckets and keys. It is the Table, Storages, Dialer, Clients, Desk and ForApps of the contract and
// answers the panel about storages and buckets.
type Desk struct {
	o   Options
	out *net.Dialer

	// turns has one place for each name something is changed at.
	turns turns
	wake  chan struct{}

	mu      sync.Mutex
	loaded  bool
	places  map[string]*place
	buckets map[string]*bucket
	keys    map[string]*key
	trials  map[string]*trial
}

// place is a storage with what was last seen of it.
type place struct {
	db.StoragePlace
	secret objects.Secret
	client objects.Client
	making *trial
	state  objects.StorageState
	since  time.Time
	free   int64
	total  int64
	roomAt time.Time
	// asked, wrote are when it was last asked and when a file was last written as a test.
	asked time.Time
	tried time.Time
	busy  bool
	// leaving takes no new bucket.
	leaving bool
	// quit ends the round that looks after it.
	quit context.CancelFunc
	// stuck says that the image of this release did not work here.
	stuck bool
	// later is when a bucket that did not go over to it is tried once more, said what stood in the log about that.
	later map[string]time.Time
	said  string
	// owes says that files changed since its disk was last flushed.
	owes bool
}

type bucket struct {
	db.StorageBucket
	public  []string
	origins []string
	moving  bool
	// wrote is what came since it was measured.
	wrote int64
	// unsure says that nobody knows whether the last switch is on the disk.
	unsure  bool
	settled time.Time
	asking  bool
}

type key struct {
	db.StorageKey
	secret objects.Secret
	rights []objects.Right
	used   bool
}

var (
	_ objects.Table          = (*Desk)(nil)
	_ objects.Storages       = (*Desk)(nil)
	_ objects.Dialer         = (*Desk)(nil)
	_ objects.Clients        = (*Desk)(nil)
	_ objects.Desk           = (*Desk)(nil)
	_ objects.StorageService = (*Desk)(nil)
	_ objects.BucketService  = (*Desk)(nil)
)

// New reads the tables. When that fails, the first call that needs them tries again.
func New(o Options) *Desk {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Title == nil {
		o.Title = func(_ context.Context, app string) string { return app }
	}
	if o.Room == nil {
		o.Room = func(context.Context, string, string) (int64, int64, error) { return 0, 0, nil }
	}
	if o.DiskName == nil {
		o.DiskName = func(context.Context, string) string { return "" }
	}
	if o.Allow == nil {
		o.Allow = dialguard.Network.Allows
	}
	d := &Desk{
		o: o, out: &net.Dialer{Timeout: dialWait, Control: dialguard.Control(o.Allow, errForbidden)}, wake: make(chan struct{}, 1), trials: map[string]*trial{},
		places: map[string]*place{}, buckets: map[string]*bucket{}, keys: map[string]*key{},
	}
	if o.Store != nil {
		if err := d.ready(context.Background()); err != nil {
			o.Log.Error("the storages of server apps were not read", "err", err)
		}
	}
	return d
}

// turns lets one at a time work on a name.
type turns struct {
	mu   sync.Mutex
	held map[string]chan struct{}
}

func (t *turns) take(ctx context.Context, name string) (func(), error) {
	t.mu.Lock()
	if t.held == nil {
		t.held = map[string]chan struct{}{}
	}
	c := t.held[name]
	if c == nil {
		c = make(chan struct{}, 1)
		t.held[name] = c
	}
	t.mu.Unlock()
	select {
	case c <- struct{}{}:
		return func() { <-c }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (d *Desk) nudge() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *Desk) ready(ctx context.Context) error {
	d.mu.Lock()
	done := d.loaded
	d.mu.Unlock()
	if done {
		return nil
	}
	done2, err := d.turns.take(ctx, "")
	if err != nil {
		return err
	}
	defer done2()
	q := d.o.Store.Q
	places, err1 := q.StoragePlaces(ctx)
	buckets, err2 := q.StorageBuckets(ctx)
	keys, err3 := q.StorageKeys(ctx)
	moves, err4 := q.StorageMoves(ctx)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return err
	}
	p, b, k := map[string]*place{}, map[string]*bucket{}, map[string]*key{}
	for _, r := range places {
		p[r.ID] = &place{StoragePlace: r, secret: d.secret(ctx, r.Secret), since: d.o.Now(), state: first(r.State)}
	}
	for _, r := range buckets {
		x, err := bucketOf(r)
		if err != nil {
			return err
		}
		x.moving = slices.ContainsFunc(moves, func(m db.StorageMove) bool { return m.Bucket == r.Name && moving(m.Step) })
		b[r.Name] = x
	}
	for _, r := range keys {
		x := &key{StorageKey: r, secret: d.secret(ctx, r.Secret)}
		if err := json.Unmarshal([]byte(r.Rights), &x.rights); err != nil {
			return err
		}
		k[r.ID] = x
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.loaded {
		d.places, d.buckets, d.keys, d.loaded = p, b, k, true
	}
	return nil
}

func first(state string) objects.StorageState {
	if state == "making" {
		return objects.Making
	}
	return objects.Works
}

// moving says that a move in this step has a list of names that every write must reach.
func moving(step string) bool {
	return !slices.Contains([]string{"look", "planned", "over", "ended"}, step)
}

func bucketOf(r db.StorageBucket) (*bucket, error) {
	x := &bucket{StorageBucket: r}
	return x, errors.Join(json.Unmarshal([]byte(r.Public), &x.public), json.Unmarshal([]byte(r.Origins), &x.origins))
}

// secret is empty when the Stash does not have it, or not now. mend asks again.
func (d *Desk) secret(ctx context.Context, id string) objects.Secret {
	v, err := d.o.Secrets.Value(ctx, id, reader)
	if err != nil {
		d.o.Log.Warn("a secret of a storage or key is not in the Stash", "err", err)
		return objects.Secret{}
	}
	return objects.NewSecret(v)
}

// mend asks the Stash again for the secrets it did not give.
func (d *Desk) mend(ctx context.Context) {
	d.mu.Lock()
	lost := map[string]string{}
	for id, p := range d.places {
		if p.secret.Empty() {
			lost[id] = p.Secret
		}
	}
	for id, k := range d.keys {
		if k.secret.Empty() {
			lost[id] = k.Secret
		}
	}
	d.mu.Unlock()
	for id, at := range lost {
		v, err := d.o.Secrets.Value(ctx, at, reader)
		if err != nil {
			continue
		}
		d.mu.Lock()
		if p := d.places[id]; p != nil {
			p.secret, p.client = objects.NewSecret(v), nil
		}
		if k := d.keys[id]; k != nil {
			k.secret = objects.NewSecret(v)
		}
		d.mu.Unlock()
	}
}

func (d *Desk) Key(id string) (objects.Key, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := d.keys[id]
	if k == nil || k.secret.Empty() {
		return objects.Key{}, false
	}
	return k.whole(), true
}

func (k *key) whole() objects.Key {
	return objects.Key{ID: k.ID, Secret: k.secret, Kind: objects.KeyKind(k.Kind), App: k.App, Rights: slices.Clone(k.rights), Ends: k.EndsAt}
}

// Bucket knows no bucket while nobody can tell whether its last switch is on the disk.
func (d *Desk) Bucket(name string) (objects.Bucket, bool) {
	b, err := d.look(name)
	if err != nil {
		return objects.Bucket{}, false
	}
	return b, true
}

// look is ErrClosed beside a bucket as it was before a switch nobody knows the end of.
func (d *Desk) look(name string) (objects.Bucket, error) {
	d.mu.Lock()
	b := d.buckets[name]
	ask := b != nil && !b.asking && (b.moving || b.unsure && d.o.Now().Sub(b.settled).Abs() >= settleWait)
	if ask {
		b.asking = true
	}
	d.mu.Unlock()
	if ask {
		d.settle(name)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if b = d.buckets[name]; b == nil {
		return objects.Bucket{}, objects.ErrNotFound
	}
	if b.unsure {
		return d.whole(b), objects.ErrClosed
	}
	return d.whole(b), nil
}

// whole wants mu held.
func (d *Desk) whole(b *bucket) objects.Bucket {
	out := objects.Bucket{
		Name: b.Name, App: b.App, Slot: b.Slot, At: b.side(), Most: b.Most, Public: slices.Clone(b.public), Origins: slices.Clone(b.origins),
		Closed: b.Closed, Moving: b.moving, Asked: b.Asked == 1,
		Full: b.unsure || b.Most > 0 && b.Bytes+b.wrote >= b.Most,
	}
	if b.State == "making" {
		out.Closed = objects.ClosedMaking
	}
	if p := d.places[b.Storage]; p != nil && p.low() {
		out.Full = true
	}
	return out
}

func (b *bucket) side() objects.Side {
	return objects.Side{Storage: b.Storage, Bucket: b.Bucket, Gen: b.Gen}
}

// settle reads a bucket anew when the mover may have changed its row, or when nobody knows what the last switch did: then
// it takes no write until the database is on the disk and says where it is.
func (d *Desk) settle(name string) {
	ctx, stop := context.WithTimeout(context.Background(), dialWait)
	defer stop()
	d.mu.Lock()
	b := d.buckets[name]
	unsure := b != nil && b.unsure
	d.mu.Unlock()
	var err error
	if unsure {
		err = d.o.Store.Flush()
	}
	if err == nil {
		err = d.reread(ctx, name)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if b = d.buckets[name]; b == nil {
		return
	}
	b.asking, b.settled = false, d.o.Now()
	if err == nil && unsure {
		b.unsure = false
	}
}

// reread takes the row of a bucket and its move from the database, and forgets one that is not there.
func (d *Desk) reread(ctx context.Context, name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, err := d.o.Store.Q.StorageBucketGet(ctx, name)
	if errors.Is(err, errNoRows) {
		delete(d.buckets, name)
		return nil
	}
	if err != nil {
		return err
	}
	m, err := d.o.Store.Q.StorageMoveOfBucket(ctx, name)
	if err != nil && !errors.Is(err, errNoRows) {
		return err
	}
	x, err := bucketOf(r)
	if err != nil {
		return err
	}
	x.moving = moving(m.Step) && m.ID != ""
	if was := d.buckets[name]; was != nil {
		x.wrote, x.unsure, x.settled, x.asking = was.wrote, was.unsure, was.settled, was.asking
		if was.MeasuredAt != x.MeasuredAt {
			x.wrote = 0
		}
		x.Asked = max(x.Asked, was.Asked)
	}
	d.buckets[name] = x
	return nil
}

// owners reads anew which app a bucket and a key belong to: putting an app away and bringing it back changes that together
// with the rows of the app.
func (d *Desk) owners(ctx context.Context) error {
	if err := d.ready(ctx); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	buckets, err1 := d.o.Store.Q.StorageBuckets(ctx)
	keys, err2 := d.o.Store.Q.StorageKeys(ctx)
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	for _, r := range buckets {
		if b := d.buckets[r.Name]; b != nil {
			b.App, b.AppGoneAt = r.App, r.AppGoneAt
		}
	}
	for _, r := range keys {
		if k := d.keys[r.ID]; k != nil {
			k.App = r.App
		}
	}
	return nil
}

func (d *Desk) Used(id string, from netip.Addr) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if k := d.keys[id]; k != nil {
		k.UsedAt, k.UsedFrom, k.used = d.o.Now().Unix(), "", true
		if from.IsValid() {
			k.UsedFrom = from.Unmap().String()
		}
	}
}

func (d *Desk) Wrote(name string, bytes int64, conditional bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	b := d.buckets[name]
	if b == nil {
		return
	}
	b.wrote += max(bytes, 0)
	if p := d.places[b.Storage]; p != nil {
		p.owes = true
	}
	if conditional && b.Asked == 0 {
		b.Asked = 1
		d.nudge()
	}
}

func (d *Desk) Storage(id string) (objects.Storage, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.places[id]
	if p == nil {
		return objects.Storage{}, false
	}
	return p.whole(), true
}

func (p *place) whole() objects.Storage {
	s := objects.Storage{
		ID: p.ID, Name: p.Name, Kind: objects.Kind(p.Kind), Machine: p.Machine, Disk: p.Disk, Provider: p.Provider, Address: p.Address, Region: p.Region,
		AccessKey: p.AccessKey, Secret: p.secret, Only: p.OnlyBucket,
	}
	_ = json.Unmarshal([]byte(p.Can), &s.Can)
	if s.Kind == objects.Own {
		s.Address, s.Region, s.AccessKey = own.Address, objects.Region, own.AccessKey
	}
	return s
}

func (p *place) ready() bool { return p.State == "ready" }

// low says that nothing more is written to a disk of ours. A disk nobody could measure is not full.
func (p *place) low() bool {
	return p.Kind == string(objects.Own) && p.total > 0 && p.free < own.FloorOf(p.Disk)
}

func (d *Desk) Dial(ctx context.Context, id string) (net.Conn, error) {
	s, ok := d.Storage(id)
	if !ok {
		return nil, objects.ErrNotFound
	}
	return d.dial(ctx, s)
}

func (d *Desk) dial(ctx context.Context, s objects.Storage) (net.Conn, error) {
	ctx, stop := context.WithTimeout(ctx, dialWait)
	defer stop()
	if s.Kind == objects.Own {
		if d.o.Dial == nil {
			return nil, objects.ErrAway
		}
		c, err := d.o.Dial(ctx, s.Machine, own.App(s.ID), own.Service, own.Port)
		if err != nil {
			return nil, errors.Join(objects.ErrAway, err)
		}
		return c, nil
	}
	u, err := url.Parse(s.Address)
	if err != nil {
		return nil, objects.ErrInvalid
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	c, err := d.out.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return nil, errors.Join(objects.ErrAway, err)
	}
	return c, nil
}

func (d *Desk) made(s objects.Storage) objects.Client {
	return d.o.Client(s, func(ctx context.Context) (net.Conn, error) { return d.dial(ctx, s) })
}

func (d *Desk) Client(_ context.Context, id string) (objects.Client, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.places[id]
	if p == nil {
		return nil, objects.ErrNotFound
	}
	if p.client == nil {
		p.client = d.made(p.whole())
	}
	return p.client, nil
}
