package objectstest

import (
	"context"
	"database/sql"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"sync"

	"github.com/popcan-app/popcan/internal/objects"
)

// World knows storages, buckets and keys.
type World struct {
	mu       sync.Mutex
	storages map[string]objects.Storage
	stores   map[string]*Store
	buckets  map[string]objects.Bucket
	keys     map[string]objects.Key
	next     int
	claim    chan struct{}
	// Refuse, when it is set, is what Switch answers instead of its work.
	Refuse error
}

var (
	_ objects.Table    = (*World)(nil)
	_ objects.Storages = (*World)(nil)
	_ objects.Clients  = (*World)(nil)
	_ objects.Desk     = (*World)(nil)
)

func NewWorld() *World {
	return &World{storages: map[string]objects.Storage{}, stores: map[string]*Store{}, buckets: map[string]objects.Bucket{}, keys: map[string]objects.Key{}, claim: make(chan struct{}, 1)}
}

// Add puts a storage in and gives its files.
func (w *World) Add(s objects.Storage, buckets ...string) *Store {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.storages[s.ID], w.stores[s.ID] = s, NewStore(buckets...)
	return w.stores[s.ID]
}

// Set puts a bucket as it is given.
func (w *World) Set(b objects.Bucket) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buckets[b.Name] = b
}

func (w *World) Key(id string) (objects.Key, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	k, ok := w.keys[id]
	return k, ok
}

func (w *World) Bucket(name string) (objects.Bucket, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.buckets[name]
	return b, ok
}

func (*World) Used(string, netip.Addr) {}

func (w *World) Wrote(bucket string, _ int64, conditional bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if b, ok := w.buckets[bucket]; ok && conditional {
		b.Asked = true
		w.buckets[bucket] = b
	}
}

func (w *World) Storage(id string) (objects.Storage, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.storages[id]
	return s, ok
}

func (w *World) Client(_ context.Context, storage string) (objects.Client, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if s := w.stores[storage]; s != nil {
		return s, nil
	}
	return nil, objects.ErrNotFound
}

func (w *World) Buckets(context.Context) ([]objects.Bucket, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []objects.Bucket{}
	for _, name := range slices.Sorted(maps.Keys(w.buckets)) {
		out = append(out, w.buckets[name])
	}
	return out, nil
}

func (w *World) Make(ctx context.Context, b objects.Bucket) (objects.Bucket, error) {
	c, err := w.Client(ctx, b.At.Storage)
	if err != nil {
		return b, err
	}
	if _, there := w.Bucket(b.Name); there {
		return b, objects.ErrExists
	}
	if b.At.Bucket == "" {
		b.At.Bucket = b.Name
	}
	b.At.Gen = max(b.At.Gen, 1)
	if err := c.MakeBucket(ctx, b.At.Bucket); err != nil {
		return b, err
	}
	w.Set(b)
	return b, nil
}

func (w *World) Remove(ctx context.Context, name string, files bool) error {
	b, ok := w.Bucket(name)
	if !ok {
		return objects.ErrNotFound
	}
	if files {
		c, err := w.Client(ctx, b.At.Storage)
		if err != nil {
			return err
		}
		for {
			p, err := c.List(ctx, b.At.Bucket, "", "", "", 1000)
			if err != nil {
				return err
			}
			if len(p.Objects) == 0 {
				break
			}
			keys := []string{}
			for _, o := range p.Objects {
				keys = append(keys, o.Key)
			}
			if _, err := c.Delete(ctx, b.At.Bucket, keys); err != nil {
				return err
			}
		}
		if err := c.RemoveBucket(ctx, b.At.Bucket); err != nil {
			return err
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.buckets, name)
	return nil
}

func (w *World) Give(_ context.Context, k objects.Key) (objects.Key, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if k.ID == "" {
		w.next++
		k.ID, k.Secret = objects.KeyPrefix+strconv.Itoa(w.next), objects.NewSecret("secret-"+strconv.Itoa(w.next))
	}
	w.keys[k.ID] = k
	return k, nil
}

func (w *World) Take(_ context.Context, key string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.keys[key]; !ok {
		return objects.ErrNotFound
	}
	delete(w.keys, key)
	return nil
}

func (w *World) Claim(ctx context.Context) (func(), error) {
	select {
	case w.claim <- struct{}{}:
		return func() { <-w.claim }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Switch calls also with no transaction.
func (w *World) Switch(_ context.Context, bucket string, from, to objects.Side, also func(tx *sql.Tx) error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.buckets[bucket]
	switch {
	case w.Refuse != nil:
		return w.Refuse
	case !ok:
		return objects.ErrNotFound
	case b.At != from:
		return objects.ErrChanged
	}
	if also != nil {
		if err := also(nil); err != nil {
			return err
		}
	}
	to.Gen = from.Gen + 1
	b.At = to
	w.buckets[bucket] = b
	return nil
}
