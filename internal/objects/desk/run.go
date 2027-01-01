package desk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/objects/try"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	lookEvery = 30 * time.Second
	flushAt   = time.Minute
	// A provider is asked four times a day, and every 5 minutes while it does not answer.
	outsideEvery = 6 * time.Hour
	awayEvery    = 5 * time.Minute
	writeEvery   = time.Hour

	measureOwn     = 10 * time.Minute
	measureOutside = 24 * time.Hour

	askWait   = 30 * time.Second
	comeWait  = 90 * time.Second
	comeLook  = 500 * time.Millisecond
	careWait  = 20 * time.Minute
	holdWait  = time.Minute
	probeName = "popcan-health"
)

// Run makes what was cut in the making, measures and looks after the health until ctx ends.
func (d *Desk) Run(ctx context.Context) {
	var all sync.WaitGroup
	defer all.Wait()
	all.Go(func() { d.following(ctx) })
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	for {
		d.round(ctx, &all)
		select {
		case <-ctx.Done():
			d.note(context.WithoutCancel(ctx))
			return
		case <-t.C:
		case <-d.wake:
		}
	}
}

// round looks after each storage by itself, so that one that hangs keeps no other waiting.
func (d *Desk) round(ctx context.Context, all *sync.WaitGroup) {
	if err := d.ready(ctx); err != nil {
		if ctx.Err() == nil {
			d.o.Log.Error("the storages of server apps were not read", "err", err)
		}
		return
	}
	d.mend(ctx)
	d.note(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, p := range d.places {
		if p.busy || p.leaving {
			continue
		}
		p.busy = true
		all.Go(func() {
			defer func() {
				d.mu.Lock()
				defer d.mu.Unlock()
				p.busy = false
			}()
			d.care(ctx, id)
		})
	}
}

// note writes down when keys were used and which buckets were ever asked for a condition.
func (d *Desk) note(ctx context.Context) {
	d.mu.Lock()
	keys, buckets := []db.StorageKeyUsedParams{}, []string{}
	for _, k := range d.keys {
		if k.used {
			keys, k.used = append(keys, db.StorageKeyUsedParams{UsedAt: k.UsedAt, UsedFrom: k.UsedFrom, ID: k.ID}), false
		}
	}
	for _, b := range d.buckets {
		if b.Asked == 1 {
			buckets = append(buckets, b.Name)
		}
	}
	d.mu.Unlock()
	for _, k := range keys {
		if _, err := d.o.Store.Q.StorageKeyUsed(ctx, k); err != nil {
			d.o.Log.Warn("the last use of a storage key was not noted", "err", err)
			d.mu.Lock()
			if x := d.keys[k.ID]; x != nil {
				x.used = true
			}
			d.mu.Unlock()
		}
	}
	for _, b := range buckets {
		if _, err := d.o.Store.Q.StorageBucketAsked(ctx, b); err != nil {
			d.o.Log.Warn("what a bucket needs was not noted", "err", err)
		}
	}
}

// beginMaking wants mu held. Run does the work.
func (d *Desk) beginMaking(p *place) *trial {
	t := d.trying(p.whole(), ownSteps)
	t.ctx, t.stop = context.WithTimeout(context.Background(), makeWait)
	p.making = t
	d.nudge()
	return t
}

func (d *Desk) care(ctx context.Context, id string) {
	ctx, stop := context.WithTimeout(ctx, careWait)
	defer stop()
	done, err := d.turns.take(ctx, "care "+id)
	if err != nil {
		return
	}
	defer done()
	d.mu.Lock()
	p := d.places[id]
	if p == nil || p.leaving {
		d.mu.Unlock()
		return
	}
	p.quit = stop
	if !p.ready() && p.making == nil {
		d.beginMaking(p)
	}
	t := p.making
	begin := t != nil && !t.begun
	if begin {
		t.begun = true
	}
	d.mu.Unlock()
	if begin {
		d.making(ctx, id, t)
	}
	s, ok := d.Storage(id)
	d.mu.Lock()
	ok = ok && p.ready() && !p.leaving
	d.mu.Unlock()
	if !ok {
		return
	}
	if s.Kind == objects.Own {
		err := d.room(ctx, s)
		if err == nil {
			err = d.keepUp(ctx, id)
		}
		if diskGone(err) {
			d.saw(id, objects.DiskAway)
			return
		}
		if err != nil {
			d.o.Log.Warn("a storage on a server does not run", "storage", id, "err", err)
			d.saw(id, objects.Away)
			return
		}
	}
	if !d.ask(ctx, s) {
		return
	}
	d.lookAt(ctx, s)
	d.measure(ctx, s)
	d.mu.Lock()
	owes := p.owes
	d.mu.Unlock()
	if owes {
		if err := d.flushDisk(ctx, id); err != nil {
			d.o.Log.Warn("the disk of a storage was not flushed", "err", err)
		}
	}
}

func (d *Desk) saw(id string, state objects.StorageState) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := d.places[id]; p != nil && p.state != state {
		p.state, p.since = state, d.o.Now()
	}
}

func diskGone(err error) bool {
	return errors.Is(err, objects.ErrDiskAway) || errors.Is(err, run.ErrAway)
}

// room fails only for a disk that is not connected.
func (d *Desk) room(ctx context.Context, s objects.Storage) error {
	free, total, err := d.o.Room(ctx, s.Machine, s.Disk)
	if diskGone(err) {
		return err
	}
	if err != nil {
		d.o.Log.Warn("the room of a storage was not asked for", "storage", s.ID, "err", err)
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := d.places[s.ID]; p != nil {
		p.free, p.total, p.roomAt = free, total, d.o.Now()
	}
	return nil
}

func (d *Desk) making(ctx context.Context, id string, t *trial) {
	defer t.stop()
	end := context.AfterFunc(ctx, t.stop)
	defer end()
	step := func(name string) {
		d.mu.Lock()
		defer d.mu.Unlock()
		t.Step = name
	}
	can, err := d.build(t.ctx, id, t, step)
	d.mu.Lock()
	at := t.Step
	d.mu.Unlock()
	if err == nil {
		err = d.built(t.ctx, id, can)
	}
	if ctx.Err() != nil {
		// The server ends. The next one goes on with it.
		err = errors.Join(err, ctx.Err())
	}
	d.ended(t, can, ownCode(t.ctx, at, err), err)
}

func (d *Desk) build(ctx context.Context, id string, t *trial, step func(string)) (objects.Can, error) {
	slot, rt, err := d.slot(ctx, id, own.Image)
	if err != nil {
		return objects.Can{}, err
	}
	if err := rt.Pull(ctx, []spec.Image{slot.Plan.Services[0].Image}, nil); err != nil {
		return objects.Can{}, err
	}
	step("start")
	if err := rt.Prepare(ctx, slot); err != nil {
		return objects.Can{}, err
	}
	if err := rt.Start(ctx, slot.Plan.App, slot.Placement, 0); err != nil {
		return objects.Can{}, err
	}
	if err := d.answers(ctx, id); err != nil {
		return objects.Can{}, err
	}
	step("write")
	c, err := d.Client(ctx, id)
	if err != nil {
		return objects.Can{}, err
	}
	can, err := try.Outside(ctx, c, "", func(r objects.StorageTried) { d.tried(t, r) })
	can.Tried = d.o.Now().Unix()
	if err == nil {
		err = keepsWords(ctx, c)
	}
	if err != nil {
		return can, err
	}
	return can, d.flushDisk(ctx, id)
}

// keepsWords writes a file with a type and a word of its own and reads both back. The program keeps them in extended
// attributes, which not every disk has.
func keepsWords(ctx context.Context, c objects.Client) error {
	if err := c.MakeBucket(ctx, probeName); err != nil && !errors.Is(err, objects.ErrExists) {
		return err
	}
	name, is := objects.TryFolder+"words/"+strings.ToLower(secretText()[:12]), objects.Object{Type: "text/x-popcan", Meta: map[string]string{"made-by": "popcan"}}
	if _, err := c.Put(ctx, probeName, name, strings.NewReader("popcan"), 6, is, objects.Condition{}); err != nil {
		return err
	}
	got, err := c.Head(ctx, probeName, name)
	if err == nil && (got.Type != is.Type || got.Meta["made-by"] != "popcan") {
		err = fmt.Errorf("%w: what a file says about itself is lost on this disk", objects.ErrStorage)
	}
	_, gone := c.Delete(ctx, probeName, []string{name})
	return errors.Join(err, gone)
}

func (d *Desk) built(ctx context.Context, id string, can objects.Can) error {
	raw, err := json.Marshal(can)
	if err != nil {
		return err
	}
	if _, err := d.o.Store.Q.StoragePlaceReady(ctx, db.StoragePlaceReadyParams{Can: string(raw), ID: id}); err != nil {
		return err
	}
	if err := errors.Join(d.o.Store.Flush(), d.rereadPlace(ctx, id, objects.Secret{})); err != nil {
		return err
	}
	d.saw(id, objects.Works)
	return nil
}

func (d *Desk) slot(ctx context.Context, id, image string) (run.Slot, run.Runtime, error) {
	s, ok := d.Storage(id)
	if !ok {
		return run.Slot{}, nil, objects.ErrNotFound
	}
	if s.Secret.Empty() {
		var err error
		if s.Secret, err = d.reroot(ctx, id); err != nil {
			return run.Slot{}, nil, err
		}
	}
	d.mu.Lock()
	placement := d.places[id].Placement
	d.mu.Unlock()
	p, err := own.PlanOf(s, image)
	if err != nil {
		return run.Slot{}, nil, err
	}
	rt, err := d.o.Runtimes.Apps(ctx, s.Machine)
	return run.Slot{Plan: p, Placement: placement, Seat: s.Disk, Secrets: map[string]string{own.SecretRef: s.Secret.Open()}}, rt, err
}

// reroot makes another root key when the Stash lost the old one. Nobody but Popcan knew it, and no file depends on it.
func (d *Desk) reroot(ctx context.Context, id string) (objects.Secret, error) {
	d.mu.Lock()
	row := d.places[id].StoragePlace
	d.mu.Unlock()
	v, err := d.o.Secrets.Value(ctx, row.Secret, reader)
	secret := objects.NewSecret(v)
	switch {
	case errors.Is(err, secrets.ErrNotFound):
		secret = objects.NewSecret(secretText())
		at, err := d.o.Secrets.Put(ctx, "", stashed(row.Name+" storage", own.AccessKey, secret))
		if err != nil {
			return secret, err
		}
		if _, err := d.o.Store.Q.StoragePlaceSecret(ctx, db.StoragePlaceSecretParams{Secret: at, ID: id}); err != nil {
			return secret, err
		}
		if err := d.o.Store.Flush(); err != nil {
			return secret, err
		}
	case err != nil:
		return secret, err
	}
	return secret, d.rereadPlace(ctx, id, secret)
}

// answers waits until a storage that was started lists its buckets.
func (d *Desk) answers(ctx context.Context, id string) error {
	ctx, stop := context.WithTimeout(ctx, comeWait)
	defer stop()
	c, err := d.Client(ctx, id)
	if err != nil {
		return err
	}
	t := time.NewTicker(comeLook)
	defer t.Stop()
	for {
		if _, err = c.Buckets(ctx); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.Join(objects.ErrAway, err)
		case <-t.C:
		}
	}
}

// keepUp starts the program of a storage that does not run, and brings the image of this release.
func (d *Desk) keepUp(ctx context.Context, id string) error {
	d.mu.Lock()
	p := d.places[id]
	image, stuck, lost := p.Image, p.stuck, p.secret.Empty()
	d.mu.Unlock()
	slot, rt, err := d.slot(ctx, id, image)
	if err != nil {
		return err
	}
	all, err := rt.State(ctx)
	if err != nil {
		return err
	}
	app := slot.Plan.App
	i := slices.IndexFunc(all, func(a run.AppState) bool { return a.App == app })
	hash, err := spec.Hash(slot.Plan)
	if err != nil {
		return err
	}
	if i >= 0 && all[i].Why == run.WhyAway {
		return run.ErrAway
	}
	runs := i >= 0 && !lost && all[i].Plan == hash && (all[i].State == run.Healthy || all[i].State == run.Starting)
	if !runs {
		if err := d.start(ctx, id, slot, rt); err != nil {
			return err
		}
	}
	if image == own.Image || stuck {
		return nil
	}
	if err := d.update(ctx, id, slot, rt); err != nil {
		d.mu.Lock()
		defer d.mu.Unlock()
		p.stuck = true
		d.o.Log.Error("the new version of a storage did not work, so the old one goes on", "storage", id, "err", err)
	}
	return nil
}

func (d *Desk) start(ctx context.Context, id string, slot run.Slot, rt run.Runtime) error {
	app := slot.Plan.App
	err := rt.Prepare(ctx, slot)
	if errors.Is(err, run.ErrMissing) {
		if err = rt.Pull(ctx, []spec.Image{slot.Plan.Services[0].Image}, nil); err == nil {
			err = rt.Prepare(ctx, slot)
		}
	}
	if err != nil {
		return err
	}
	err = rt.Start(ctx, app, slot.Placement, 0)
	if errors.Is(err, run.ErrState) {
		if err = rt.Stop(ctx, app, slot.Placement); err == nil {
			err = rt.Start(ctx, app, slot.Placement, 0)
		}
	}
	if err != nil {
		return err
	}
	return d.answers(ctx, id)
}

// update holds the writes of every bucket there while the new version starts and is tried.
func (d *Desk) update(ctx context.Context, id string, old run.Slot, rt run.Runtime) error {
	next, _, err := d.slot(ctx, id, own.Image)
	if err != nil {
		return err
	}
	if err := rt.Pull(ctx, []spec.Image{next.Plan.Services[0].Image}, nil); err != nil {
		return err
	}
	free, err := d.hold(ctx, id)
	if err != nil {
		return err
	}
	defer free()
	err = d.start(ctx, id, next, rt)
	if err == nil {
		c, cerr := d.Client(ctx, id)
		if err = cerr; err == nil {
			err = probe(ctx, c, probeName)
		}
	}
	if err != nil {
		return errors.Join(err, d.start(context.WithoutCancel(ctx), id, old, rt))
	}
	if _, err := d.o.Store.Q.StoragePlaceImage(ctx, db.StoragePlaceImageParams{Image: own.Image, ID: id}); err != nil {
		return err
	}
	return errors.Join(d.o.Store.Flush(), d.rereadPlace(ctx, id, objects.Secret{}))
}

func (d *Desk) hold(ctx context.Context, id string) (func(), error) {
	held := []objects.Held{}
	free := func() {
		for _, h := range held {
			h.Release()
		}
	}
	var g objects.Gate
	if d.o.Gate != nil {
		g = d.o.Gate()
	}
	if g == nil {
		return free, nil
	}
	d.mu.Lock()
	names := []string{}
	for _, b := range d.buckets {
		if b.Storage == id {
			names = append(names, b.Name)
		}
	}
	d.mu.Unlock()
	for _, n := range names {
		h, err := g.Hold(ctx, n, holdWait)
		if err != nil {
			free()
			return nil, err
		}
		held = append(held, h)
	}
	return free, nil
}

// ask looks whether a storage answers as it should, and is false when it does not.
func (d *Desk) ask(ctx context.Context, s objects.Storage) bool {
	d.mu.Lock()
	p := d.places[s.ID]
	if p == nil {
		d.mu.Unlock()
		return false
	}
	now, mine := d.o.Now(), s.Kind == objects.Own
	every := outsideEvery
	if p.state != objects.Works {
		every = awayEvery
	}
	due := mine || now.Sub(p.asked).Abs() >= every
	write := now.Sub(p.tried).Abs() >= writeEvery && mine && !p.low() || !mine && due
	at := ""
	for _, b := range d.buckets {
		if b.Storage == s.ID && b.State == "ready" && b.Closed == "" && !b.moving {
			at = b.Bucket
		}
	}
	works := p.state == objects.Works
	d.mu.Unlock()
	if !due {
		return works
	}
	ask, stop := context.WithTimeout(ctx, askWait)
	defer stop()
	c, err := d.Client(ask, s.ID)
	if err == nil && (mine || s.Can.ListBuckets == objects.Yes) {
		_, err = c.Buckets(ask)
	}
	if err == nil && write {
		switch {
		case mine:
			err = probe(ask, c, probeName)
		case at != "":
			err = touch(ask, c, at)
		case s.Only != "":
			_, err = isEmpty(ask, c, s.Only)
		}
	}
	if ctx.Err() != nil {
		return false
	}
	state := objects.Works
	switch {
	case err == nil:
	case errors.Is(err, objects.ErrDenied), errors.Is(err, objects.ErrClock):
		state = objects.Refused
	case errors.Is(err, objects.ErrFull):
		state = objects.NoWrites
	default:
		state = objects.Away
	}
	if err != nil {
		d.o.Log.Warn("a storage does not answer as it should", "storage", s.ID, "err", err)
	}
	d.saw(s.ID, state)
	d.mu.Lock()
	defer d.mu.Unlock()
	p.asked = now
	if write && err == nil {
		p.tried = now
	}
	return state == objects.Works || state == objects.NoWrites
}

// probe writes a file in a bucket of its own, where no app sees it.
func probe(ctx context.Context, c objects.Client, bucket string) error {
	if err := c.MakeBucket(ctx, bucket); err != nil && !errors.Is(err, objects.ErrExists) {
		return err
	}
	return touch(ctx, c, bucket)
}

func touch(ctx context.Context, c objects.Client, bucket string) error {
	name, text := objects.TryFolder+"health/"+strings.ToLower(secretText()[:12]), "popcan"
	_, err := c.Put(ctx, bucket, name, strings.NewReader(text), int64(len(text)), objects.Object{Type: "text/plain"}, objects.Condition{})
	if err != nil {
		return err
	}
	o, err := c.Head(ctx, bucket, name)
	if err == nil && o.Size != int64(len(text)) {
		err = objects.ErrStorage
	}
	_, gone := c.Delete(ctx, bucket, []string{name})
	return errors.Join(err, gone)
}

// lookAt goes on with buckets that were cut in the making, looks for the mark of a move after a restore, and closes a
// bucket that is gone. One that is gone is never made again by itself: an empty one would hide the loss.
func (d *Desk) lookAt(ctx context.Context, s objects.Storage) {
	c, err := d.Client(ctx, s.ID)
	if err != nil {
		return
	}
	d.mu.Lock()
	rows := []db.StorageBucket{}
	for _, b := range d.buckets {
		if b.Storage == s.ID {
			rows = append(rows, b.StorageBucket)
		}
	}
	d.mu.Unlock()
	for _, r := range rows {
		if ctx.Err() != nil {
			return
		}
		if r.State == "making" {
			_, err := d.Make(ctx, objects.Bucket{Name: r.Name, App: r.App, Slot: r.Slot, At: objects.Side{Storage: r.Storage}})
			if err != nil {
				d.o.Log.Warn("a bucket is not made yet", "err", err)
			}
			continue
		}
		closed := r.Closed
		p, err := c.List(ctx, r.Bucket, objects.Mark, "", "", 1)
		switch {
		case errors.Is(err, objects.ErrNotFound):
			closed = objects.ClosedGone
		case err != nil:
			continue
		case r.Closed == objects.ClosedUnseen && len(p.Objects) > 0:
			closed = objects.ClosedMoved
		case r.Closed == objects.ClosedUnseen:
			closed = ""
		case r.Closed == objects.ClosedGone:
			if empty, err := isEmpty(ctx, c, r.Bucket); err == nil && !empty {
				closed = ""
			}
		}
		if closed != r.Closed {
			d.close(ctx, r, closed)
		}
	}
}

func (d *Desk) close(ctx context.Context, r db.StorageBucket, why string) {
	done, err := d.turns.take(ctx, "bucket "+r.Name)
	if err != nil {
		return
	}
	defer done()
	b, ok := d.Bucket(r.Name)
	if !ok || b.At != (objects.Side{Storage: r.Storage, Bucket: r.Bucket, Gen: r.Gen}) || b.Closed != r.Closed {
		return
	}
	_, err = d.o.Store.Q.StorageBucketClosed(ctx, db.StorageBucketClosedParams{Closed: why, Name: r.Name})
	if err := d.changed(ctx, r.Name, err); err != nil {
		d.o.Log.Error("a bucket was not closed or opened", "err", err)
	}
}

// measure counts the files of the buckets that changed.
func (d *Desk) measure(ctx context.Context, s objects.Storage) {
	every := measureOutside
	if s.Kind == objects.Own {
		every = measureOwn
	}
	now := d.o.Now()
	d.mu.Lock()
	rows := []db.StorageBucket{}
	for _, b := range d.buckets {
		old := now.Sub(time.Unix(b.MeasuredAt, 0)).Abs()
		due := b.MeasuredAt == 0 || old >= measureOutside || old >= every && b.wrote > 0
		if b.Storage == s.ID && b.State == "ready" && b.Closed == "" && due {
			rows = append(rows, b.StorageBucket)
		}
	}
	d.mu.Unlock()
	for _, r := range rows {
		if err := d.count(ctx, r); err != nil {
			d.o.Log.Warn("a bucket was not measured", "err", err)
		}
	}
}

func (d *Desk) count(ctx context.Context, r db.StorageBucket) error {
	c, err := d.Client(ctx, r.Storage)
	if err != nil {
		return err
	}
	d.mu.Lock()
	b := d.buckets[r.Name]
	if b == nil {
		d.mu.Unlock()
		return nil
	}
	before := b.wrote
	d.mu.Unlock()
	next, bytes, files := "", int64(0), int64(0)
	for {
		p, err := c.List(ctx, r.Bucket, "", "", next, maxPage)
		if err != nil {
			return err
		}
		for _, o := range p.Objects {
			if !strings.HasPrefix(o.Key, objects.Mark) {
				bytes, files = bytes+max(o.Size, 0), files+1
			}
		}
		if p.Next == "" || p.Next == next {
			break
		}
		next = p.Next
	}
	at := d.o.Now().Unix()
	if _, err := d.o.Store.Q.StorageBucketMeasured(ctx, db.StorageBucketMeasuredParams{Bytes: bytes, Files: files, MeasuredAt: at, Name: r.Name}); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if b := d.buckets[r.Name]; b != nil && b.Bucket == r.Bucket && b.Storage == r.Storage {
		b.Bytes, b.Files, b.MeasuredAt, b.wrote = bytes, files, at, max(b.wrote-before, 0)
	}
	return nil
}
