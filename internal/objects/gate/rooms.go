package gate

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

const (
	uploadsAlive = 10 * time.Minute
	maxUploads   = 10000
	doubtEvery   = time.Second
)

// room is what goes on in one bucket.
type room struct {
	mu      sync.Mutex
	held    *held
	turn    chan struct{}
	running map[*write]struct{}
	watch   map[*watcher]struct{}
	uploads map[string]time.Time
}

// write is one change that runs. told are those who heard its beginning.
type write struct {
	mu   sync.Mutex
	keys []string
	told []*watcher
	over bool
}

type watcher struct {
	mu  sync.RWMutex
	j   objects.Journal
	off bool
}

// begin is false when nobody listens any more.
func (w *watcher) begin(keys []string) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.off {
		return false
	}
	for _, k := range keys {
		w.j.Begin(k)
	}
	return true
}

func (w *watcher) end(keys []string, clear bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if !w.off {
		for _, k := range keys {
			w.j.End(k, clear)
		}
	}
}

func (g *gate) room(bucket string) *room {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.rooms[bucket]
	if r == nil {
		r = &room{turn: make(chan struct{}), running: map[*write]struct{}{}, watch: map[*watcher]struct{}{}, uploads: map[string]time.Time{}}
		g.rooms[bucket] = r
	}
	return r
}

func (g *gate) met(bucket string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.rooms[bucket] != nil
}

// changed wakes whoever waits. mu is held.
func (r *room) changed() {
	close(r.turn)
	r.turn = make(chan struct{})
}

// enter waits while the bucket is held, reads where it lies and tells who watches. The side cannot change until leave.
func (g *gate) enter(ctx context.Context, bucket string, keys []string, grows bool) (*room, *write, objects.Bucket, error) {
	b, ok := g.o.Table.Bucket(bucket)
	if !ok && !g.met(bucket) {
		return nil, nil, b, objects.ErrNotFound
	}
	r, began := g.room(bucket), time.Now()
	r.mu.Lock()
	for r.held != nil {
		if r.held.doubt {
			if _, ok := g.o.Table.Bucket(bucket); ok {
				r.held = nil
				r.changed()
				break
			}
		}
		turn, left, doubt := r.turn, r.held.most-time.Since(began), r.held.doubt
		r.mu.Unlock()
		if left <= 0 {
			return nil, nil, b, objects.ErrSlow
		}
		if doubt {
			left = min(left, doubtEvery)
		}
		if g.waiting.Add(1) > maxWaiting {
			g.waiting.Add(-1)
			return nil, nil, b, objects.ErrSlow
		}
		late := time.NewTimer(left)
		var err error
		select {
		case <-turn:
		case <-late.C:
		case <-ctx.Done():
			err = objects.ErrSlow
		}
		late.Stop()
		g.waiting.Add(-1)
		if err != nil {
			return nil, nil, b, err
		}
		r.mu.Lock()
	}
	b, ok = g.o.Table.Bucket(bucket)
	var err error
	switch {
	case !ok:
		err = objects.ErrNotFound
	case b.Closed != "", b.Moving && len(r.watch) == 0:
		err = objects.ErrClosed
	case b.Full && grows:
		err = objects.ErrFull
	}
	if err != nil {
		r.mu.Unlock()
		return nil, nil, b, err
	}
	w := &write{keys: keys}
	w.mu.Lock()
	r.running[w] = struct{}{}
	for x := range r.watch {
		w.told = append(w.told, x)
	}
	r.mu.Unlock()
	heard := true
	for _, x := range w.told {
		heard = x.begin(keys) && heard
	}
	w.mu.Unlock()
	if !heard {
		// Its watch ended just now, so it asks again whether it may go on without one.
		r.leave(w, true)
		return g.enter(ctx, bucket, keys, grows)
	}
	return r, w, b, nil
}

func (r *room) leave(w *write, clear bool) {
	w.mu.Lock()
	w.over = true
	for _, x := range w.told {
		x.end(w.keys, clear)
	}
	w.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.running, w)
	r.changed()
}

// Watch also tells of the writes that run already.
func (g *gate) Watch(bucket string, j objects.Journal) func() {
	r, x := g.room(bucket), &watcher{j: j}
	r.mu.Lock()
	r.watch[x] = struct{}{}
	running := make([]*write, 0, len(r.running))
	for w := range r.running {
		running = append(running, w)
	}
	r.mu.Unlock()
	for _, w := range running {
		w.mu.Lock()
		if !w.over && !slices.Contains(w.told, x) {
			x.begin(w.keys)
			w.told = append(w.told, x)
		}
		w.mu.Unlock()
	}
	return func() {
		r.mu.Lock()
		delete(r.watch, x)
		r.mu.Unlock()
		x.mu.Lock()
		defer x.mu.Unlock()
		x.off = true
	}
}

func (g *gate) Busy(bucket string) (writes, uploads int) {
	r := g.room(bucket)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.forget(g.o.Now())
	return len(r.running), len(r.uploads)
}

func (r *room) forget(now time.Time) {
	for id, at := range r.uploads {
		if now.Sub(at) > uploadsAlive {
			delete(r.uploads, id)
		}
	}
}

func (g *gate) alive(bucket, upload string, yes bool) {
	r, now := g.room(bucket), g.o.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !yes {
		delete(r.uploads, upload)
		return
	}
	if _, there := r.uploads[upload]; !there && len(r.uploads) >= maxUploads {
		r.forget(now)
		if len(r.uploads) >= maxUploads {
			return
		}
	}
	r.uploads[upload] = now
}

type held struct {
	g      *gate
	r      *room
	bucket string
	most   time.Duration
	// doubt: nobody knows what commit did. The first who can read the table ends the hold.
	doubt bool
	used  bool
}

func (g *gate) Hold(ctx context.Context, bucket string, most time.Duration) (objects.Held, error) {
	r := g.room(bucket)
	late := time.NewTimer(most)
	defer late.Stop()
	h := &held{g: g, r: r, bucket: bucket, most: most}
	r.mu.Lock()
	if r.held != nil && r.held.doubt {
		if _, ok := g.o.Table.Bucket(bucket); ok {
			r.held = nil
		}
	}
	if r.held != nil {
		r.mu.Unlock()
		return nil, objects.ErrState
	}
	r.held = h
	for len(r.running) > 0 {
		turn := r.turn
		r.mu.Unlock()
		var err error
		select {
		case <-turn:
		case <-late.C:
			err = objects.ErrSlow
		case <-ctx.Done():
			err = ctx.Err()
		}
		if err != nil {
			h.Release()
			return nil, err
		}
		r.mu.Lock()
	}
	r.mu.Unlock()
	return h, nil
}

func (h *held) Switch(ctx context.Context, commit func(context.Context) error) error {
	h.r.mu.Lock()
	if h.used || h.r.held != h {
		h.r.mu.Unlock()
		return objects.ErrState
	}
	h.used = true
	h.r.mu.Unlock()
	was, _ := h.g.o.Table.Bucket(h.bucket)
	err := commit(ctx)
	h.r.mu.Lock()
	defer h.r.mu.Unlock()
	is, ok := h.g.o.Table.Bucket(h.bucket)
	if is.At != was.At {
		clear(h.r.uploads)
	}
	if err != nil && !ok {
		h.doubt = true
	} else {
		h.r.held = nil
	}
	h.r.changed()
	return err
}

func (h *held) Release() {
	h.r.mu.Lock()
	defer h.r.mu.Unlock()
	if h.used || h.r.held != h {
		return
	}
	h.used = true
	h.r.held = nil
	h.r.changed()
}
