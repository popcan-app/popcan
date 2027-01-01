package move

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type Options struct {
	Store    *store.Store
	Gate     objects.Gate
	Clients  objects.Clients
	Storages objects.Storages
	Desk     objects.Desk
	// Dir is the folder of the lists of names, one file for each move. It is in no backup.
	Dir string
	// Changed is called when a bucket begins to move, so that the table shows it.
	Changed func(ctx context.Context, bucket string) error
	// Flush writes what the disk of a storage of the owner still owes.
	Flush func(ctx context.Context, storage string) error
	// Free is the room of a storage of the owner, Room that of the folder of the lists. 0 is not known.
	Free func(ctx context.Context, storage string) int64
	Room func() int64
	// InBackups says that a place of the backups uses this bucket.
	InBackups func(address, bucket string) bool
	Now       func() time.Time
	Log       *slog.Logger
}

// times are the waits of a move. Tests have shorter ones.
type times struct {
	// settle is how long a write nobody answered may still happen, and how long after a start nothing is switched.
	settle time.Duration
	quiet  time.Duration
	hold   time.Duration
	// now is how long the owner lets the app wait.
	now   time.Duration
	tick  time.Duration
	again time.Duration
	late  time.Duration
	keeps time.Duration
	plan  time.Duration
	look  time.Duration
}

var usual = times{
	settle: 10 * time.Minute, quiet: 5 * time.Second, hold: 20 * time.Second, now: 5 * time.Minute, tick: time.Second, again: 30 * time.Second,
	late: time.Hour, keeps: 7 * 24 * time.Hour, plan: 24 * time.Hour, look: 30 * time.Second,
}

const (
	// few is how many names may be left for the switch.
	few     = 100
	askWait = 15 * time.Second
	reload  = 5 * time.Second
	perName = 700
)

// Mover moves buckets while their apps go on.
type Mover struct {
	o     Options
	times times
	// step is called before each step of a move. An error there ends the work as a stop of the server would.
	step func(name string) error
	// torn leaves the lists as a server that was killed does.
	torn   bool
	single int64
	part   int64

	mu    sync.Mutex
	ctx   context.Context
	begun time.Time
	locks map[string]*sync.Mutex
	jobs  map[string]*job
	dead  map[string]int64
}

var _ objects.MoveService = (*Mover)(nil)

func New(o Options) *Mover {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Changed == nil {
		o.Changed = func(context.Context, string) error { return nil }
	}
	if o.Flush == nil {
		o.Flush = func(context.Context, string) error { return nil }
	}
	if o.Free == nil {
		o.Free = func(context.Context, string) int64 { return 0 }
	}
	if o.Room == nil {
		o.Room = func() int64 { return 0 }
	}
	return &Mover{
		o: o, times: usual, single: single, part: partSize, locks: map[string]*sync.Mutex{}, jobs: map[string]*job{}, dead: map[string]int64{},
	}
}

// moves says that every write of the bucket has to reach the list of a move in this step.
func moves(step objects.MoveStep) bool {
	switch step {
	case objects.MoveCopy, objects.MoveCompare, objects.MoveWait, objects.MoveSwitch, objects.MoveOpen:
		return true
	}
	return false
}

// Run takes up what a stop of Popcan cut and works until ctx ends.
func (m *Mover) Run(ctx context.Context) {
	m.mu.Lock()
	m.ctx, m.begun = ctx, m.o.Now()
	m.mu.Unlock()
	defer m.stopAll()
	for {
		err := m.takeUp(ctx)
		if err == nil || ctx.Err() != nil {
			break
		}
		m.o.Log.Error("the moves of buckets were not read", "err", err)
		if !pause(ctx, reload) {
			break
		}
	}
	<-ctx.Done()
}

func (m *Mover) takeUp(ctx context.Context) error {
	rows, err := m.o.Store.Q.StorageMoves(ctx)
	if err != nil {
		return err
	}
	left, err := m.o.Store.Q.StorageMovesLeft(ctx)
	if err != nil {
		return err
	}
	// The apps cannot write until their buckets are watched, so that comes before any work.
	for _, r := range append(rows, left...) {
		m.take(ctx, r)
	}
	return nil
}

func (m *Mover) take(ctx context.Context, r db.StorageMove) {
	defer m.lock(r.Bucket)()
	r, err := m.o.Store.Q.StorageMoveGet(ctx, r.ID)
	if err != nil || m.find(r.ID) != nil {
		return
	}
	m.launch(m.job(r))
}

func (m *Mover) stopAll() {
	m.mu.Lock()
	m.ctx = nil
	all := []*job{}
	for _, j := range m.jobs {
		all = append(all, j)
	}
	m.mu.Unlock()
	for _, j := range all {
		func() {
			defer m.lock(j.bucket)()
			m.forget(j)
		}()
	}
}

func (m *Mover) lock(bucket string) func() {
	m.mu.Lock()
	l := m.locks[bucket]
	if l == nil {
		l = &sync.Mutex{}
		m.locks[bucket] = l
	}
	m.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func (m *Mover) runs() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ctx != nil && m.ctx.Err() == nil
}

// job is that of a move, made when it is not there. The bucket is locked.
func (m *Mover) job(r db.StorageMove) *job {
	m.mu.Lock()
	j := m.jobs[r.ID]
	if j == nil {
		j = &job{m: m, id: r.ID, bucket: r.Bucket}
		m.jobs[r.ID] = j
	}
	m.mu.Unlock()
	j.set(r)
	return j
}

func (m *Mover) forget(j *job) {
	j.halt()
	j.unwatch(!m.torn)
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.jobs, j.id)
}

// launch lets a job work. The bucket is locked and the job stands.
func (m *Mover) launch(j *job) {
	m.mu.Lock()
	ctx := m.ctx
	m.mu.Unlock()
	if ctx == nil || ctx.Err() != nil {
		return
	}
	if moves(j.now()) {
		j.watch(ctx, false)
	}
	ctx, stop := context.WithCancel(ctx)
	ended := make(chan struct{})
	j.mu.Lock()
	j.stop, j.ended = stop, ended
	j.mu.Unlock()
	go func() {
		defer close(ended)
		defer stop()
		j.work(ctx)
	}()
}

func (m *Mover) find(id string) *job {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.jobs[id]
}

// change stops the work on the newest move of a bucket, lets do change it and goes on.
func (m *Mover) change(ctx context.Context, bucket string, do func(j *job) error) (objects.BucketMove, error) {
	unlock := m.lock(bucket)
	r, err := m.o.Store.Q.StorageMoveOfBucket(ctx, bucket)
	if err == nil {
		err = m.with(ctx, r, do)
	}
	unlock()
	if errors.Is(err, sql.ErrNoRows) {
		return objects.BucketMove{}, objects.ErrNotFound
	}
	if err != nil {
		return objects.BucketMove{}, err
	}
	return m.Get(ctx, bucket)
}

func (m *Mover) with(ctx context.Context, r db.StorageMove, do func(j *job) error) error {
	if !m.runs() {
		return objects.ErrState
	}
	if j := m.find(r.ID); j != nil {
		j.halt()
	}
	r, err := m.o.Store.Q.StorageMoveGet(ctx, r.ID)
	if err != nil {
		return err
	}
	j := m.job(r)
	err = do(j)
	if r, e := m.o.Store.Q.StorageMoveGet(context.WithoutCancel(ctx), r.ID); e == nil {
		j.set(r)
	}
	m.launch(j)
	return err
}

func ending() string { return "-" + strings.ToLower(rand.Text()[:6]) }

// Look tests, counts and measures. The move it answers is planned once that is over.
func (m *Mover) Look(ctx context.Context, bucket, to string) (objects.BucketMove, error) {
	if !m.runs() {
		return objects.BucketMove{}, objects.ErrState
	}
	unlock := m.lock(bucket)
	err := m.look(ctx, bucket, to)
	unlock()
	if err != nil {
		return objects.BucketMove{}, err
	}
	return m.Get(ctx, bucket)
}

func (m *Mover) look(ctx context.Context, bucket, to string) error {
	b, err := m.side(ctx, bucket)
	if err != nil {
		return err
	}
	s, ok := m.o.Storages.Storage(to)
	switch {
	case !ok:
		return objects.ErrNotFound
	case b.Closed != "":
		return objects.ErrClosed
	case to == b.At.Storage:
		return objects.ErrInvalid
	case s.Only == "" && s.Can.MakeBuckets != objects.Yes:
		return objects.ErrUnsupported
	}
	last, err := m.o.Store.Q.StorageMoveOfBucket(ctx, bucket)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		switch step := objects.MoveStep(last.Step); {
		case moves(step):
			return objects.ErrState
		case step == objects.MoveLook || step == objects.MovePlanned:
			if err := m.with(ctx, last, func(j *job) error { return j.leave(ctx) }); err != nil {
				return err
			}
		}
	}
	real := s.Only
	if real == "" {
		real = strings.TrimRight(bucket[:min(len(bucket), 56)], "-") + ending()
	}
	done, err := m.o.Desk.Claim(ctx)
	if err != nil {
		return err
	}
	defer done()
	if used, err := m.used(ctx, to, real); err != nil || used {
		return cmp.Or(err, objects.ErrInUse)
	}
	if s.Kind == objects.Outside && m.o.InBackups != nil && m.o.InBackups(s.Address, real) {
		return objects.ErrInUse
	}
	id := ids.New(objects.MovePrefix)
	err = m.o.Store.Q.StorageMoveAdd(ctx, db.StorageMoveAddParams{
		ID: id, Bucket: bucket, FromStorage: b.At.Storage, FromBucket: b.At.Bucket, ToStorage: to, ToBucket: real, Step: string(objects.MoveLook), Data: "{}", Now: m.o.Now().Unix(),
	})
	if err = errors.Join(err, m.o.Store.Flush()); err != nil {
		return err
	}
	r, err := m.o.Store.Q.StorageMoveGet(ctx, id)
	if err != nil {
		return err
	}
	m.launch(m.job(r))
	return nil
}

// side is a bucket as the desk has it now.
func (m *Mover) side(ctx context.Context, bucket string) (objects.Bucket, error) {
	all, err := m.o.Desk.Buckets(ctx)
	if err != nil {
		return objects.Bucket{}, err
	}
	for _, b := range all {
		if b.Name == bucket {
			return b, nil
		}
	}
	return objects.Bucket{}, objects.ErrNotFound
}

// same says that both are one real bucket, also when two storages lead to it.
func (m *Mover) same(storage, real, other, theirs string) bool {
	if real != theirs || storage == other {
		return real == theirs
	}
	a, _ := m.o.Storages.Storage(storage)
	b, _ := m.o.Storages.Storage(other)
	return objects.SamePlace(a, b)
}

// used says that a bucket of a storage belongs to somebody, or that a move still deletes in it.
func (m *Mover) used(ctx context.Context, storage, real string) (bool, error) {
	rows, err := m.o.Store.Q.StorageBuckets(ctx)
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		if m.same(storage, real, r.Storage, r.Bucket) {
			return true, nil
		}
	}
	all, err := m.o.Store.Q.StorageMoves(ctx)
	if err != nil {
		return false, err
	}
	left, err := m.o.Store.Q.StorageMovesLeft(ctx)
	if err != nil {
		return false, err
	}
	for _, r := range append(all, left...) {
		if m.same(storage, real, r.FromStorage, r.FromBucket) || m.same(storage, real, r.ToStorage, r.ToBucket) {
			return true, nil
		}
	}
	return false, nil
}

// Start begins a move that was planned.
func (m *Mover) Start(ctx context.Context, bucket, move string) (objects.BucketMove, error) {
	return m.change(ctx, bucket, func(j *job) error {
		if j.id != move || j.now() != objects.MovePlanned || j.data.Plan == nil || j.data.Plan.No != "" {
			return objects.ErrState
		}
		b, err := m.side(ctx, bucket)
		if err != nil {
			return err
		}
		if b.At.Storage != j.row.FromStorage || b.At.Bucket != j.row.FromBucket {
			return objects.ErrChanged
		}
		ask, stop := context.WithTimeout(ctx, askWait)
		defer stop()
		if err := j.empty(ask); err != nil {
			return err
		}
		if err := removeTable(j.path()); err != nil {
			return err
		}
		// The bucket is watched before anything is listed, and before the table asks for that.
		m.mu.Lock()
		run := m.ctx
		m.mu.Unlock()
		if run == nil {
			return objects.ErrState
		}
		// The list of an outside storage may come late. It is believed once it was read long after the start.
		from, _ := m.o.Storages.Storage(j.row.FromStorage)
		j.watch(run, from.Kind == objects.Own)
		j.data.Files, j.data.Bytes, j.data.Began = j.data.Plan.Files, j.data.Plan.Bytes, true
		if err = j.list.setFact(ctx, factFirst, 1); err == nil {
			err = j.save(ctx, objects.MoveCopy, "")
		}
		if err = errors.Join(err, m.o.Store.Flush()); err == nil {
			err = m.o.Changed(context.WithoutCancel(ctx), bucket)
		}
		if err != nil {
			j.data.Began = false
			err = errors.Join(err, j.save(context.WithoutCancel(ctx), objects.MovePlanned, ""), m.o.Changed(context.WithoutCancel(ctx), bucket))
			j.unwatch(true)
		}
		return err
	})
}

func (m *Mover) Pause(ctx context.Context, bucket string, paused bool) (objects.BucketMove, error) {
	return m.change(ctx, bucket, func(j *job) error {
		if s := j.now(); !moves(s) || s == objects.MoveOpen {
			return objects.ErrState
		}
		n := int64(0)
		if paused {
			n = 1
		}
		_, err := m.o.Store.Q.StorageMovePaused(ctx, db.StorageMovePausedParams{Paused: n, ID: j.id})
		return err
	})
}

// Now switches although the app is not quiet.
func (m *Mover) Now(ctx context.Context, bucket string) (objects.BucketMove, error) {
	return m.change(ctx, bucket, func(j *job) error {
		if j.now() != objects.MoveWait || !j.canNow() {
			return objects.ErrState
		}
		j.force = true
		return nil
	})
}

// Stop ends a move before its switch, or a way back.
func (m *Mover) Stop(ctx context.Context, bucket string) (objects.BucketMove, error) {
	return m.change(ctx, bucket, func(j *job) error {
		switch s := j.now(); {
		case s == objects.MoveLook || s == objects.MovePlanned:
			return j.leave(ctx)
		case !moves(s) || s == objects.MoveOpen:
			return objects.ErrState
		}
		if j.back() {
			return j.stay(ctx)
		}
		return j.leave(ctx)
	})
}

// Clean deletes the old files of a move, or keeps them and does not ask again. Either ends the way back.
func (m *Mover) Clean(ctx context.Context, bucket, move string, remove bool) (objects.BucketMove, error) {
	unlock := m.lock(bucket)
	r, err := m.o.Store.Q.StorageMoveGet(ctx, move)
	if errors.Is(err, sql.ErrNoRows) || err == nil && r.Bucket != bucket {
		err = objects.ErrNotFound
	}
	if err == nil {
		err = m.with(ctx, r, func(j *job) error { return j.clean(ctx, remove) })
	}
	unlock()
	if err != nil {
		return objects.BucketMove{}, err
	}
	r, err = m.o.Store.Q.StorageMoveGet(ctx, move)
	if err != nil {
		return objects.BucketMove{}, err
	}
	return m.shown(r), nil
}

func (m *Mover) Get(ctx context.Context, bucket string) (objects.BucketMove, error) {
	r, err := m.o.Store.Q.StorageMoveOfBucket(ctx, bucket)
	if errors.Is(err, sql.ErrNoRows) {
		return objects.BucketMove{}, objects.ErrNotFound
	}
	if err != nil {
		return objects.BucketMove{}, err
	}
	return m.shown(r), nil
}

func (m *Mover) shownSide(storage string) objects.BucketMoveSide {
	s, ok := m.o.Storages.Storage(storage)
	m.mu.Lock()
	defer m.mu.Unlock()
	return objects.BucketMoveSide{Storage: storage, Name: s.Name, Kind: cmp.Or(s.Kind, objects.Outside), Dead: !ok || m.dead[storage] != 0, Given: s.Only != ""}
}

func (m *Mover) shown(r db.StorageMove) objects.BucketMove {
	var d data
	_ = json.Unmarshal([]byte(r.Data), &d)
	out := objects.BucketMove{
		ID: r.ID, Bucket: r.Bucket, From: m.shownSide(r.FromStorage), To: m.shownSide(r.ToStorage), Uses: sideFrom, Back: r.Back == 1, Step: objects.MoveStep(r.Step),
		Paused: r.Paused == 1, Code: r.Code, Since: r.StepAt, Plan: d.Plan, Files: d.Files, Bytes: d.Bytes, Switched: r.SwitchedAt, Waited: d.Waited, Until: r.UntilAt,
		OldFiles: r.Old == "there" || r.Old == "kept", OldRemoves: r.Old == "removing" && r.Step == string(objects.MoveOver),
	}
	if r.Step == string(objects.MoveEnded) && r.Old == "removing" {
		out.Code = ""
	}
	if out.Code != "" {
		out.Side, out.File, out.Since = d.Side, d.File, d.Since
	}
	switch out.Step {
	case objects.MoveLook:
		out.Look = cmp.Or(d.Look, "test")
	case objects.MoveOpen:
		out.Uses, out.DoneFiles, out.DoneBytes = sideTo, d.Files, d.Bytes
		out.NoBackup = d.NoBackup
		if out.To.Dead {
			m.mu.Lock()
			out.Since = m.dead[r.ToStorage]
			m.mu.Unlock()
		}
	case objects.MoveOver:
		out.Uses, out.NoBackup = sideTo, d.NoBackup && r.Back == 0
		out.Lossy = d.Lossy && r.Back == 1
	case objects.MoveCopy, objects.MoveCompare, objects.MoveWait, objects.MoveSwitch:
		if j := m.find(r.ID); j != nil {
			j.show(&out)
		}
	}
	return out
}

// free is the room of a storage for more files, above what always stays free. It is negative when nobody knows it.
func (m *Mover) free(ctx context.Context, s objects.Storage) int64 {
	if s.Kind != objects.Own {
		return -1
	}
	n := m.o.Free(ctx, s.ID)
	if n <= 0 {
		return -1
	}
	return max(n-own.FloorOf(s.Disk), 0)
}

func (j *job) path() string { return filepath.Join(j.m.o.Dir, j.id+".db") }

func (m *Mover) died(storage string, dead bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case !dead:
		delete(m.dead, storage)
	case m.dead[storage] == 0:
		m.dead[storage] = m.o.Now().Unix()
	}
}
