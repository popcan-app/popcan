package move

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/store/db"
)

// data is what the row of a move keeps besides its columns. Files and Bytes are those to copy, and after the switch
// those that stay behind; Whole and WholeBytes keep the latter during a way back.
type data struct {
	Plan       *objects.BucketMovePlan `json:"plan,omitempty"`
	Look       string                  `json:"look,omitempty"`
	Side       string                  `json:"side,omitempty"`
	File       string                  `json:"file,omitempty"`
	Since      int64                   `json:"since,omitempty"`
	Files      int64                   `json:"files,omitempty"`
	Bytes      int64                   `json:"bytes,omitempty"`
	Whole      int64                   `json:"whole,omitempty"`
	WholeBytes int64                   `json:"wholeBytes,omitempty"`
	Waits      int64                   `json:"waits,omitempty"`
	Waited     int64                   `json:"waited,omitempty"`
	NoBackup   bool                    `json:"noBackup,omitempty"`
	// Made says that Popcan made the bucket of the new side, Began that copying began, and Cleaned that nothing is left to
	// delete.
	Made    bool `json:"made,omitempty"`
	Began   bool `json:"began,omitempty"`
	Cleaned bool `json:"cleaned,omitempty"`

	Lossy bool `json:"lossy,omitempty"`
	// Mark and Unmark are the marks of a switch that a side did not take yet.
	Mark   bool `json:"mark,omitempty"`
	Unmark bool `json:"unmark,omitempty"`
}

// job is the work on one move. Whoever changes the row holds the lock of the bucket and has stopped the work.
type job struct {
	m      *Mover
	id     string
	bucket string
	force  bool

	row  db.StorageMove
	data data
	list *table
	off  func()

	// Of this run of the work.
	tries    int
	nextTry  time.Time
	holdOff  time.Duration
	dropped  bool
	rechecks bool

	bytes atomic.Int64
	files atomic.Int64

	mu       sync.Mutex
	stop     context.CancelFunc
	ended    chan struct{}
	progress progress
}

type progress struct {
	began     time.Time
	total     amounts
	compared  int64
	busy      *objects.BucketMoveBusy
	uploadsAt time.Time
}

func (j *job) set(r db.StorageMove) {
	j.row, j.data = r, data{}
	_ = json.Unmarshal([]byte(r.Data), &j.data)
}

func (j *job) now() objects.MoveStep { return objects.MoveStep(j.row.Step) }
func (j *job) back() bool            { return j.row.Back == 1 }

func (j *job) halt() {
	j.mu.Lock()
	stop, ended := j.stop, j.ended
	j.mu.Unlock()
	if stop != nil {
		stop()
		<-ended
	}
}

func (j *job) watch(ctx context.Context, fresh bool) {
	if j.list != nil {
		return
	}
	if err := os.MkdirAll(j.m.o.Dir, 0o700); err != nil {
		j.m.o.Log.Error("the folder of the lists of moves was not made", "err", err)
	}
	list := openTable(ctx, j.path(), fresh, j.m.times.settle, j.m.o.Now, j.m.o.Log)
	j.off = j.m.o.Gate.Watch(j.bucket, list)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.list = list
}

func (j *job) unwatch(clean bool) {
	if j.list == nil {
		return
	}
	j.off()
	if err := j.list.close(clean); err != nil {
		j.m.o.Log.Warn("the list of a move was not closed", "err", err)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.list, j.off = nil, nil
}

func (j *job) text() string {
	raw, err := json.Marshal(j.data)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func (j *job) save(ctx context.Context, step objects.MoveStep, code string) error {
	at := j.m.o.Now().Unix()
	n, err := j.m.o.Store.Q.StorageMoveStep(ctx, db.StorageMoveStepParams{Step: string(step), Now: at, Code: code, Data: j.text(), ID: j.id})
	if err != nil {
		return err
	}
	if n == 0 {
		return errOver
	}
	if j.row.Step != string(step) {
		j.row.StepAt = at
	}
	j.row.Step, j.row.Code = string(step), code
	return nil
}

func (j *job) reread(ctx context.Context) error {
	r, err := j.m.o.Store.Q.StorageMoveGet(ctx, j.id)
	if err != nil {
		return err
	}
	j.set(r)
	return nil
}

var (
	// errOver ends the work on a move.
	errOver = errors.New("objects: this move is over")
	// errStop is a stop a test asked for.
	errStop = errors.New("objects: the server stops here")
	errRoom = errors.New("objects: the disk of the new side gets full")
	errAsks = errors.New("objects: the new side does not pass the test")
)

func (j *job) at(name string) error {
	if j.m.step == nil {
		return nil
	}
	if err := j.m.step(name); err != nil {
		return errors.Join(errStop, err)
	}
	return nil
}

func (j *job) work(ctx context.Context) {
	j.tries, j.nextTry, j.holdOff, j.dropped, j.rechecks = 0, time.Time{}, 0, false, false
	j.mu.Lock()
	j.progress = progress{began: j.m.o.Now()}
	j.mu.Unlock()
	j.bytes.Store(0)
	j.files.Store(0)
	for ctx.Err() == nil {
		err := j.reread(ctx)
		if err == nil {
			err = j.once(ctx)
		}
		switch {
		case errors.Is(err, errOver), errors.Is(err, errStop):
			return
		case ctx.Err() != nil:
			return
		case err == nil, errors.Is(err, errAgain):
			continue
		}
		j.stand(ctx, err)
		j.tries++
		if !pause(ctx, min(j.m.times.again*time.Duration(1<<min(j.tries-1, 4)), 10*j.m.times.again)) {
			return
		}
	}
}

func codeOf(err error) string {
	for _, x := range []struct {
		is   error
		code string
	}{
		{errTable, "not-trusted"},
		{errForeign, "not-trusted"},
		{errRoom, "room"},
		{errAsks, "test"},
		{objects.ErrFull, "full"},
		{objects.ErrDenied, "refused"},
		{objects.ErrClock, "refused"},
		{objects.ErrInvalid, "names"},
		{objects.ErrAway, "away"},
		{objects.ErrUnclear, "away"},
		{objects.ErrSlow, "away"},
	} {
		if errors.Is(err, x.is) {
			return x.code
		}
	}
	return "other"
}

// stand says why the move does not go on. The app goes on in any case.
func (j *job) stand(ctx context.Context, err error) {
	j.m.o.Log.Warn("the move of a bucket stands still", "move", j.id, "step", j.row.Step, "err", err)
	code, side, file := codeOf(err), "", ""
	if e, ok := errors.AsType[*sideError](err); ok {
		side = e.side
	}
	if e, ok := errors.AsType[*stranger](err); ok {
		file = e.name
	}
	if j.row.Code == code && j.data.Side == side && j.data.File == file {
		return
	}
	if j.row.Code == "" {
		j.data.Since = j.m.o.Now().Unix()
	}
	j.data.Side, j.data.File = side, file
	if err := j.save(ctx, j.now(), code); err != nil {
		j.m.o.Log.Warn("why a move stands still was not noted", "err", err)
	}
}

// fine says that it goes on again.
func (j *job) fine(ctx context.Context) error {
	j.tries = 0
	if j.row.Code == "" {
		return nil
	}
	j.data.Side, j.data.File, j.data.Since = "", "", 0
	return j.save(ctx, j.now(), "")
}

func (j *job) once(ctx context.Context) error {
	switch j.now() {
	case objects.MoveLook:
		return j.look(ctx)
	case objects.MovePlanned:
		return j.planned(ctx)
	case objects.MoveCopy, objects.MoveCompare, objects.MoveWait, objects.MoveSwitch:
		return j.moving(ctx)
	case objects.MoveOpen:
		return j.open(ctx)
	}
	return j.after(ctx)
}

func (j *job) end(ctx context.Context, storage, bucket string) (end, error) {
	s, ok := j.m.o.Storages.Storage(storage)
	if !ok {
		return end{}, objects.ErrNotFound
	}
	c, err := j.m.o.Clients.Client(ctx, storage)
	return end{c, s, bucket}, err
}

func (j *job) copier(ctx context.Context) (*copier, error) {
	from, err := j.end(ctx, j.row.FromStorage, j.row.FromBucket)
	if err != nil {
		return nil, of(sideFrom, err)
	}
	to, err := j.end(ctx, j.row.ToStorage, j.row.ToBucket)
	if err != nil {
		return nil, of(sideTo, err)
	}
	c := &copier{from: from, to: to, tags: from.storage.Can.Tags == objects.Yes && to.storage.Can.Tags == objects.Yes, single: j.m.single, part: j.m.part}
	if !j.back() {
		c.list = j.list
	}
	return c, nil
}

// moving copies, compares and switches. Its first step after a stop is always one that can be done again.
func (j *job) moving(ctx context.Context) error {
	if j.row.Paused == 1 {
		if !pause(ctx, time.Hour) {
			return ctx.Err()
		}
		return nil
	}
	if err := j.at(j.row.Step); err != nil {
		return err
	}
	b, err := j.m.side(ctx, j.bucket)
	if err != nil {
		return err
	}
	if b.At.Storage != j.row.FromStorage || b.At.Bucket != j.row.FromBucket {
		return objects.ErrChanged
	}
	if err := j.list.mend(ctx); err != nil {
		return err
	}
	c, err := j.copier(ctx)
	if err != nil {
		return err
	}
	if j.data.Lossy {
		return j.lossy(ctx, c)
	}
	if free := j.m.free(ctx, c.to.storage); free == 0 {
		return of(sideTo, errRoom)
	}
	if !j.dropped {
		drop := j.drop
		if !j.back() {
			drop = j.dropOwn
		}
		if err := drop(ctx, c.to); err != nil {
			return of(sideTo, err)
		}
		j.dropped = true
	}
	switch j.now() {
	case objects.MoveCopy:
		err = j.fill(ctx, c)
	case objects.MoveCompare:
		err = j.compared(ctx, c)
	default:
		err = j.wait(ctx, c)
	}
	return err
}

// fill lists the old side once and copies what is on the list.
func (j *job) fill(ctx context.Context, c *copier) error {
	listed, err := j.list.fact(ctx, factListed)
	if err != nil {
		return err
	}
	if listed == 0 {
		if err := j.each(ctx, c.from, sideFrom, func(all []objects.Object) error { return j.list.found(ctx, all) }); err != nil {
			return err
		}
		if err := j.list.setFact(ctx, factListed, 1); err != nil {
			return err
		}
	}
	if err := j.at("listed"); err != nil {
		return err
	}
	if err := j.sum(ctx); err != nil {
		return err
	}
	if err := j.rounds(ctx, c); err != nil {
		return err
	}
	return j.save(ctx, objects.MoveCompare, "")
}

// drop ends the uploads in parts on a side no app writes to: they are of the app, from before the switch.
func (*job) drop(ctx context.Context, at end) error {
	all, err := at.Uploads(ctx, at.bucket)
	if errors.Is(err, objects.ErrUnsupported) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, u := range all {
		if err := at.Abort(ctx, u); err != nil && !errors.Is(err, objects.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (j *job) each(ctx context.Context, at end, side string, do func(all []objects.Object) error) error {
	next := ""
	for {
		p, err := at.List(ctx, at.bucket, "", "", next, s3Page)
		if err != nil {
			return of(side, err)
		}
		if err := do(p.Objects); err != nil {
			return err
		}
		if p.Next == "" || p.Next == next {
			return nil
		}
		next = p.Next
		if err := j.fine(ctx); err != nil {
			return err
		}
	}
}

const s3Page = 1000

// rounds copies the list until few names are left. An app that writes all the time never lets it be empty.
func (j *job) rounds(ctx context.Context, c *copier) error {
	for quietly := 0; ; {
		n, err := j.round(ctx, c, false)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		foreign := errors.Is(err, errForeign)
		if n > 0 && !foreign {
			if e := j.fine(ctx); e != nil {
				return e
			}
		}
		if err != nil && (n == 0 || foreign || errors.Is(err, errTable)) {
			if quietly++; quietly > 2 || !passes(err) {
				return err
			}
			if !pause(ctx, j.m.times.tick) {
				return ctx.Err()
			}
			continue
		}
		quietly = 0
		left, err := j.list.left(ctx)
		if err != nil {
			return err
		}
		if left.todo <= few {
			return nil
		}
		if n == 0 && !pause(ctx, j.m.times.tick) {
			return ctx.Err()
		}
		if err := j.sum(ctx); err != nil {
			return err
		}
		if free := j.m.free(ctx, c.to.storage); free == 0 {
			return of(sideTo, errRoom)
		}
	}
}

func passes(err error) bool {
	return errors.Is(err, objects.ErrAway) || errors.Is(err, objects.ErrUnclear) || errors.Is(err, objects.ErrSlow) || errors.Is(err, objects.ErrStorage)
}

// compared lists both sides and asks for each name whether the old side is still what was copied and the new one what was
// written. A list may come late, so what it says is only a reason to ask for the file itself.
func (j *job) compared(ctx context.Context, c *copier) error {
	if err := j.compare(ctx, c, j.back(), true); err != nil {
		return err
	}
	if err := j.at("compared"); err != nil {
		return err
	}
	// A file in the way is waited for in the next step, so that nothing is compared again for it.
	if err := j.rounds(ctx, c); err != nil && !errors.Is(err, errForeign) {
		return err
	}
	if j.data.Waits == 0 {
		j.data.Waits = j.m.o.Now().Unix()
	}
	return j.save(ctx, objects.MoveWait, "")
}

func (j *job) compare(ctx context.Context, c *copier, back, to bool) error {
	began := j.m.o.Now()
	_, _, losses := j.list.state()
	round, err := j.list.fact(ctx, factRound)
	if err != nil {
		return err
	}
	round++
	if err := j.list.setFact(ctx, factRound, round); err != nil {
		return err
	}
	if to {
		if err := j.sum(ctx); err != nil {
			return err
		}
	}
	compared := int64(0)
	err = j.each(ctx, c.from, sideFrom, func(all []objects.Object) error {
		compared += int64(len(all))
		j.mu.Lock()
		j.progress.compared = compared
		j.mu.Unlock()
		return j.list.seen(ctx, round, true, all)
	})
	if err != nil {
		return err
	}
	if to {
		if err := j.each(ctx, c.to, sideTo, func(all []objects.Object) error { return j.list.seen(ctx, round, false, all) }); err != nil {
			return err
		}
	}
	if err := j.at("lists"); err != nil {
		return err
	}
	after := ""
	for {
		odd, err := j.list.strange(ctx, back, round, to, after, batch)
		if err != nil {
			return err
		}
		if len(odd) == 0 {
			break
		}
		if err := j.ask(ctx, c, to, odd); err != nil {
			return err
		}
		after = odd[len(odd)-1].name
	}
	if !to {
		return nil
	}
	return j.list.trust(ctx, began, losses)
}

// ask puts the names back on the list whose files are not what the table says.
func (j *job) ask(ctx context.Context, c *copier, to bool, odd []row) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var (
		all   sync.WaitGroup
		mu    sync.Mutex
		first error
	)
	work := make(chan row)
	for range workers {
		all.Go(func() {
			for r := range work {
				same, err := c.same(ctx, r, to)
				if err == nil && !same {
					err = j.list.again(ctx, r.name)
				}
				if err != nil {
					mu.Lock()
					if first == nil {
						first = err
					}
					mu.Unlock()
					stop()
				}
			}
		})
	}
	for _, r := range odd {
		work <- r
	}
	close(work)
	all.Wait()
	return first
}

func (c *copier) same(ctx context.Context, r row, to bool) (bool, error) {
	o, err := c.from.Head(ctx, c.from.bucket, r.name)
	switch {
	case errors.Is(err, objects.ErrNotFound):
		if r.srcTag != "" {
			return false, nil
		}
	case err != nil:
		return false, of(sideFrom, err)
	case o.ETag != r.srcTag, o.Size != r.size, r.srcAt != 0 && unix(o.Changed) != r.srcAt:
		return false, nil
	}
	if !to {
		return true, nil
	}
	o, err = c.to.Head(ctx, c.to.bucket, r.name)
	switch {
	case errors.Is(err, objects.ErrNotFound):
		return r.dstTag == "", nil
	case err != nil:
		return false, of(sideTo, err)
	}
	return o.ETag == r.dstTag && o.Size == r.size, nil
}

func (j *job) sum(ctx context.Context) error {
	a, err := j.list.amounts(ctx)
	if err != nil {
		return err
	}
	j.mu.Lock()
	j.progress.total = a
	j.mu.Unlock()
	if !j.back() {
		j.data.Files, j.data.Bytes = a.files, a.bytes
	}
	return nil
}

func (j *job) did(size int64) {
	j.files.Add(1)
	j.bytes.Add(size)
}

func (j *job) canNow() bool {
	return j.data.Waits > 0 && j.m.o.Now().Sub(time.Unix(j.data.Waits, 0)) >= j.m.times.late
}

// show adds what only the work knows. It runs beside the work.
func (j *job) show(out *objects.BucketMove) {
	j.mu.Lock()
	p := j.progress
	j.mu.Unlock()
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	list := j.watched()
	if list == nil {
		return
	}
	a, err := list.left(ctx)
	if err != nil {
		return
	}
	if !out.Back && p.total.files > 0 {
		out.Files, out.Bytes = p.total.files, p.total.bytes
	}
	out.Again = a.again
	out.DoneFiles, out.DoneBytes = min(max(out.Files-a.todo, 0), out.Files), min(max(out.Bytes-a.todoBytes, 0), out.Bytes)
	if out.Back {
		out.Again = 0
	}
	if out.Step == objects.MoveCompare {
		out.DoneFiles = min(p.compared, out.Files)
	}
	if n, b, t := j.files.Load(), j.bytes.Load(), j.m.o.Now().Sub(p.began).Seconds(); out.Step == objects.MoveCopy && n > 0 && t >= 3 {
		out.Left = int64(max(float64(a.todo)/float64(n), float64(a.todoBytes)/float64(max(b, 1))) * t)
	}
	if out.Step == objects.MoveWait {
		var d data
		out.Busy = p.busy
		if r, err := j.m.o.Store.Q.StorageMoveGet(ctx, j.id); err == nil && json.Unmarshal([]byte(r.Data), &d) == nil {
			out.CanNow = d.Waits > 0 && j.m.o.Now().Sub(time.Unix(d.Waits, 0)) >= j.m.times.late
		}
	}
}

func (j *job) watched() *table {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.list
}
