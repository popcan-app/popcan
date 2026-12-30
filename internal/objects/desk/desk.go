package desk

import (
	"context"
	"database/sql"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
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
}

// Runtimes gives the engine of a machine, empty for the main one.
type Runtimes interface {
	Apps(ctx context.Context, machine string) (run.Runtime, error)
}

// Desk keeps storages, buckets and keys. It is the Table, Storages, Dialer, Clients, Desk and ForApps of the contract and
// answers the panel about storages and buckets.
type Desk struct{}

var (
	_ objects.Table          = (*Desk)(nil)
	_ objects.Storages       = (*Desk)(nil)
	_ objects.Dialer         = (*Desk)(nil)
	_ objects.Clients        = (*Desk)(nil)
	_ objects.Desk           = (*Desk)(nil)
	_ objects.StorageService = (*Desk)(nil)
	_ objects.BucketService  = (*Desk)(nil)
)

func New(Options) *Desk { return &Desk{} }

// Run makes what was cut in the making, measures and looks after the health until ctx ends.
func (*Desk) Run(context.Context) {}

// ForApps is apart because Desk.Give gives a key and this one what an app needs.
func (*Desk) ForApps() objects.ForApps { return forApps{} }

type forApps struct{}

func (forApps) Give(context.Context, string, []spec.Storage, string) (objects.Values, error) {
	return objects.Values{}, objects.ErrNotBuilt
}
func (forApps) End(context.Context, string, bool) error { return objects.ErrNotBuilt }

func (*Desk) Key(string) (objects.Key, bool)         { return objects.Key{}, false }
func (*Desk) Bucket(string) (objects.Bucket, bool)   { return objects.Bucket{}, false }
func (*Desk) Used(string, netip.Addr)                {}
func (*Desk) Wrote(string, int64, bool)              {}
func (*Desk) Storage(string) (objects.Storage, bool) { return objects.Storage{}, false }

func (*Desk) Dial(context.Context, string) (net.Conn, error) { return nil, objects.ErrNotBuilt }

func (*Desk) Client(context.Context, string) (objects.Client, error) { return nil, objects.ErrNotBuilt }

func (*Desk) Buckets(context.Context) ([]objects.Bucket, error) { return nil, objects.ErrNotBuilt }

func (*Desk) Make(context.Context, objects.Bucket) (objects.Bucket, error) {
	return objects.Bucket{}, objects.ErrNotBuilt
}
func (*Desk) Remove(context.Context, string, bool) error { return objects.ErrNotBuilt }
func (*Desk) Give(context.Context, objects.Key) (objects.Key, error) {
	return objects.Key{}, objects.ErrNotBuilt
}
func (*Desk) Take(context.Context, string) error { return objects.ErrNotBuilt }
func (*Desk) Switch(context.Context, string, objects.Side, objects.Side, func(tx *sql.Tx) error) error {
	return objects.ErrNotBuilt
}

func (*Desk) Page(context.Context) (objects.StoragesPage, error) {
	return objects.StoragesPage{}, objects.ErrNotBuilt
}

func (*Desk) Card(context.Context, string) (objects.StorageCard, error) {
	return objects.StorageCard{}, objects.ErrNotBuilt
}

func (*Desk) Try(context.Context, objects.StorageAsk) (objects.StorageTry, error) {
	return objects.StorageTry{}, objects.ErrNotBuilt
}

func (*Desk) Tried(context.Context, string) (objects.StorageTry, error) {
	return objects.StorageTry{}, objects.ErrNotBuilt
}

func (*Desk) StopTry(context.Context, string) (objects.StorageTry, error) {
	return objects.StorageTry{}, objects.ErrNotBuilt
}

func (*Desk) Add(context.Context, objects.StorageAdd) (objects.StorageCard, error) {
	return objects.StorageCard{}, objects.ErrNotBuilt
}

func (*Desk) Change(context.Context, string, objects.StorageChange) (objects.StorageCard, error) {
	return objects.StorageCard{}, objects.ErrNotBuilt
}
func (*Desk) RemoveStorage(context.Context, string) error         { return objects.ErrNotBuilt }
func (*Desk) Cards(context.Context) ([]objects.BucketCard, error) { return nil, objects.ErrNotBuilt }

func (*Desk) Detail(context.Context, string) (objects.BucketDetail, error) {
	return objects.BucketDetail{}, objects.ErrNotBuilt
}

func (*Desk) ChangeBucket(context.Context, string, objects.BucketChange) (objects.BucketDetail, error) {
	return objects.BucketDetail{}, objects.ErrNotBuilt
}
func (*Desk) RemoveBucket(context.Context, string) error { return objects.ErrNotBuilt }
