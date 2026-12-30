package objectstest

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

// Gate holds and watches the writes of Inside. It serves no requests.
type Gate struct {
	world *World
	mu    sync.Mutex
	rooms map[string]*room
}

type room struct {
	writes  int
	uploads int
	held    bool
	turn    chan struct{}
	watch   map[int]objects.Journal
	next    int
}

var _ objects.Gate = (*Gate)(nil)

func NewGate(w *World) *Gate { return &Gate{world: w, rooms: map[string]*room{}} }

// room is that of a bucket. mu is held.
func (g *Gate) room(bucket string) *room {
	r := g.rooms[bucket]
	if r == nil {
		r = &room{turn: make(chan struct{}), watch: map[int]objects.Journal{}}
		g.rooms[bucket] = r
	}
	return r
}

func (r *room) changed() {
	close(r.turn)
	r.turn = make(chan struct{})
}

func (*Gate) Serve(_ objects.From, w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "a fake serves nothing", http.StatusNotImplemented)
}

func (g *Gate) Watch(bucket string, j objects.Journal) func() {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.room(bucket)
	r.next++
	id := r.next
	r.watch[id] = j
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(r.watch, id)
	}
}

func (g *Gate) Busy(bucket string) (int, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.room(bucket)
	return r.writes, r.uploads
}

// SetUploads says how many uploads in parts Busy counts.
func (g *Gate) SetUploads(bucket string, n int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.room(bucket).uploads = n
}

func (g *Gate) Hold(ctx context.Context, bucket string, most time.Duration) (objects.Held, error) {
	late := time.NewTimer(most)
	defer late.Stop()
	g.mu.Lock()
	r := g.room(bucket)
	if r.held {
		g.mu.Unlock()
		return nil, objects.ErrState
	}
	r.held = true
	for r.writes > 0 {
		turn := r.turn
		g.mu.Unlock()
		var err error
		select {
		case <-turn:
		case <-late.C:
			err = objects.ErrSlow
		case <-ctx.Done():
			err = ctx.Err()
		}
		g.mu.Lock()
		if err != nil {
			r.held = false
			r.changed()
			g.mu.Unlock()
			return nil, err
		}
	}
	g.mu.Unlock()
	return &held{g: g, r: r}, nil
}

type held struct {
	g    *Gate
	r    *room
	once sync.Once
}

// Switch lets writes go on also when commit failed, as the bucket is then where it was. The real gate asks the table first.
func (h *held) Switch(ctx context.Context, commit func(context.Context) error) error {
	defer h.Release()
	return commit(ctx)
}

func (h *held) Release() {
	h.once.Do(func() {
		h.g.mu.Lock()
		defer h.g.mu.Unlock()
		h.r.held = false
		h.r.changed()
	})
}

// Write does a change of files as the gate does it: it waits while the bucket is held, tells who watches and leads to the
// side of the bucket.
func (g *Gate) Write(ctx context.Context, bucket string, keys []string, do func(c objects.Client, real string) error) error {
	g.mu.Lock()
	r := g.room(bucket)
	for r.held {
		turn := r.turn
		g.mu.Unlock()
		select {
		case <-turn:
		case <-ctx.Done():
			return objects.ErrSlow
		}
		g.mu.Lock()
	}
	b, ok := g.world.Bucket(bucket)
	switch {
	case !ok:
		g.mu.Unlock()
		return objects.ErrNotFound
	case b.Closed != "", b.Moving && len(r.watch) == 0:
		g.mu.Unlock()
		return objects.ErrClosed
	case b.Full:
		g.mu.Unlock()
		return objects.ErrFull
	}
	r.writes++
	watch := []objects.Journal{}
	for _, j := range r.watch {
		watch = append(watch, j)
	}
	g.mu.Unlock()
	for _, j := range watch {
		for _, k := range keys {
			j.Begin(k)
		}
	}
	c, err := g.world.Client(ctx, b.At.Storage)
	if err == nil {
		err = do(c, b.At.Bucket)
	}
	for _, j := range watch {
		for _, k := range keys {
			j.End(k, !unclear(err))
		}
	}
	g.mu.Lock()
	r.writes--
	r.changed()
	g.mu.Unlock()
	return err
}

func (g *Gate) Inside() objects.Client { return inside{g} }

type inside struct{ g *Gate }

func (i inside) at(ctx context.Context, bucket string) (objects.Client, string, error) {
	b, ok := i.g.world.Bucket(bucket)
	switch {
	case !ok:
		return nil, "", objects.ErrNotFound
	case b.Closed != "":
		return nil, "", objects.ErrClosed
	}
	c, err := i.g.world.Client(ctx, b.At.Storage)
	return c, b.At.Bucket, err
}

func (i inside) List(ctx context.Context, bucket, prefix, delimiter, next string, most int) (objects.Page, error) {
	c, name, err := i.at(ctx, bucket)
	if err != nil {
		return objects.Page{}, err
	}
	return c.List(ctx, name, prefix, delimiter, next, most)
}

func (i inside) Head(ctx context.Context, bucket, key string) (objects.Object, error) {
	c, name, err := i.at(ctx, bucket)
	if err != nil {
		return objects.Object{}, err
	}
	return c.Head(ctx, name, key)
}

func (i inside) Get(ctx context.Context, bucket, key string, r objects.Range) (io.ReadCloser, objects.Object, error) {
	c, name, err := i.at(ctx, bucket)
	if err != nil {
		return nil, objects.Object{}, err
	}
	return c.Get(ctx, name, key, r)
}

func (i inside) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o objects.Object, cond objects.Condition) (tag string, err error) {
	err = i.g.Write(ctx, bucket, []string{key}, func(c objects.Client, name string) error {
		tag, err = c.Put(ctx, name, key, body, size, o, cond)
		return err
	})
	return tag, err
}

func (i inside) Delete(ctx context.Context, bucket string, keys []string) (failed []string, err error) {
	err = i.g.Write(ctx, bucket, keys, func(c objects.Client, name string) error {
		failed, err = c.Delete(ctx, name, keys)
		return err
	})
	return failed, err
}

func (i inside) Tags(ctx context.Context, bucket, key string) (map[string]string, error) {
	c, name, err := i.at(ctx, bucket)
	if err != nil {
		return nil, err
	}
	return c.Tags(ctx, name, key)
}

func (i inside) Upload(ctx context.Context, bucket, key string, o objects.Object) (objects.Upload, error) {
	c, name, err := i.at(ctx, bucket)
	if err != nil {
		return objects.Upload{}, err
	}
	u, err := c.Upload(ctx, name, key, o)
	u.Bucket = bucket
	return u, err
}

func (i inside) Uploads(ctx context.Context, bucket string) ([]objects.Upload, error) {
	c, name, err := i.at(ctx, bucket)
	if err != nil {
		return nil, err
	}
	all, err := c.Uploads(ctx, name)
	for n := range all {
		all[n].Bucket = bucket
	}
	return all, err
}

func (i inside) PutPart(ctx context.Context, u objects.Upload, number int, body io.Reader, size int64) (p objects.Part, err error) {
	err = i.g.Write(ctx, u.Bucket, nil, func(c objects.Client, name string) error {
		u.Bucket = name
		p, err = c.PutPart(ctx, u, number, body, size)
		return err
	})
	return p, err
}

func (i inside) CopyPart(ctx context.Context, u objects.Upload, number int, bucket, key string, r objects.Range) (p objects.Part, err error) {
	_, from, err := i.at(ctx, bucket)
	if err != nil {
		return p, err
	}
	err = i.g.Write(ctx, u.Bucket, nil, func(c objects.Client, name string) error {
		u.Bucket = name
		p, err = c.CopyPart(ctx, u, number, from, key, r)
		return err
	})
	return p, err
}

func (i inside) Parts(ctx context.Context, u objects.Upload) ([]objects.Part, error) {
	c, name, err := i.at(ctx, u.Bucket)
	if err != nil {
		return nil, err
	}
	u.Bucket = name
	return c.Parts(ctx, u)
}

func (i inside) Complete(ctx context.Context, u objects.Upload, parts []objects.Part, cond objects.Condition) (tag string, err error) {
	err = i.g.Write(ctx, u.Bucket, []string{u.Key}, func(c objects.Client, name string) error {
		u.Bucket = name
		tag, err = c.Complete(ctx, u, parts, cond)
		return err
	})
	return tag, err
}

func (i inside) Abort(ctx context.Context, u objects.Upload) error {
	return i.g.Write(ctx, u.Bucket, nil, func(c objects.Client, name string) error {
		u.Bucket = name
		return c.Abort(ctx, u)
	})
}

func (inside) MakeBucket(context.Context, string) error   { return objects.ErrUnsupported }
func (inside) RemoveBucket(context.Context, string) error { return objects.ErrUnsupported }

func (i inside) Buckets(ctx context.Context) ([]string, error) {
	all, err := i.g.world.Buckets(ctx)
	out := []string{}
	for _, b := range all {
		out = append(out, b.Name)
	}
	return out, err
}

func (i inside) Keeps(ctx context.Context, bucket string) (objects.Keeps, error) {
	c, name, err := i.at(ctx, bucket)
	if err != nil {
		return objects.Keeps{}, err
	}
	return c.Keeps(ctx, name)
}

func (inside) Clock() time.Time { return time.Now() }
