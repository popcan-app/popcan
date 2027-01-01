package move

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/desk"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/objects/s3"
	"github.com/popcan-app/popcan/internal/objects/try"
)

const (
	// maxBad is how many names a plan shows.
	maxBad = 100
	// samples are copied to see how fast it goes, none larger than sampleMost.
	samples    = 200
	sampleMost = 32 << 20
	sampleTime = 15 * time.Second
	// longPart is how long a part of a path may be on a disk, in bytes.
	longPart = 255
)

func (j *job) looks(ctx context.Context, at string) error {
	if err := j.at("look " + at); err != nil {
		return err
	}
	if j.data.Look == at {
		return nil
	}
	j.data.Look = at
	return j.save(ctx, objects.MoveLook, "")
}

// look begins anew after a stop. Nothing of the app is touched.
func (j *job) look(ctx context.Context) error {
	b, err := j.m.side(ctx, j.bucket)
	if errors.Is(err, objects.ErrNotFound) {
		return j.gone(ctx)
	}
	if err != nil {
		return err
	}
	c, err := j.copier(ctx)
	if err != nil {
		return err
	}
	p := &objects.BucketMovePlan{Bad: []objects.BucketMoveBad{}, Prices: desk.Prices(c.to.storage.Provider)}
	if c.from.storage.Kind == objects.Own && c.to.storage.Kind == objects.Outside {
		r, err := j.m.o.Store.Q.StorageBucketGet(ctx, j.bucket)
		if err != nil {
			return err
		}
		p.EndsBackup = r.Backup == 1
	}
	if err := j.looks(ctx, "test"); err != nil {
		return err
	}
	if err := j.try(ctx, c, b, p); err != nil {
		return err
	}
	sample := []objects.Object{}
	if p.No == "" {
		if sample, err = j.count(ctx, c, p); err != nil {
			return err
		}
	}
	if p.No == "" {
		if err := j.measure(ctx, c, sample, p); err != nil {
			return err
		}
	}
	j.data.Plan, j.data.Look = p, ""
	if err := j.at("plan"); err != nil {
		return err
	}
	return j.save(ctx, objects.MovePlanned, "")
}

// try asks both sides whether a move can be trusted to them.
func (j *job) try(ctx context.Context, c *copier, b objects.Bucket, p *objects.BucketMovePlan) error {
	keeps, err := c.from.Keeps(ctx, c.from.bucket)
	if err != nil && !errors.Is(err, objects.ErrUnsupported) {
		return of(sideFrom, err)
	}
	p.Older = keeps.Older
	if keeps.Locked {
		p.No = "locked"
		return nil
	}
	can, err := try.Outside(ctx, c.to, c.to.storage.Only, nil)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, objects.ErrAway) || errors.Is(err, objects.ErrUnclear) || errors.Is(err, objects.ErrSlow) || errors.Is(err, objects.ErrFull) {
			return of(sideTo, err)
		}
		j.m.o.Log.Info("the new side of a move did not pass the test", "err", err)
		p.No = "test"
		return nil
	}
	was := c.to.storage.Can
	lost := func(before, now objects.Answer) bool { return before == objects.Yes && now != objects.Yes }
	switch {
	case b.Asked && (can.IfMatch != objects.Yes || can.IfNoneMatch != objects.Yes || was.IfMatch != objects.Yes || was.IfNoneMatch != objects.Yes):
		p.No = "conditions"
	case can.Parts != objects.Yes, lost(was.IfMatch, can.IfMatch), lost(was.IfNoneMatch, can.IfNoneMatch), lost(was.Tags, can.Tags), lost(was.RefusesHalf, can.RefusesHalf),
		lost(was.CopyParts, can.CopyParts):
		p.No = "test"
	}
	return nil
}

func bad(p *objects.BucketMovePlan, name, why string) {
	p.BadCount++
	if len(p.Bad) < maxBad {
		p.Bad = append(p.Bad, objects.BucketMoveBad{Name: name, Why: why})
	}
}

// unfit says why a storage on a disk cannot hold a name, whatever else is there.
func unfit(name string, disk bool) string {
	if !s3.Name(name) {
		return "slashes"
	}
	if !disk {
		return ""
	}
	for part := range strings.SplitSeq(strings.TrimSuffix(name, "/"), "/") {
		if len(part) > longPart {
			return "long"
		}
	}
	return ""
}

// count lists the old side into a list of its own, which goes with the look.
func (j *job) count(ctx context.Context, c *copier, p *objects.BucketMovePlan) ([]objects.Object, error) {
	if err := j.looks(ctx, "count"); err != nil {
		return nil, err
	}
	path := j.path() + ".look"
	if err := removeTable(path); err != nil {
		return nil, err
	}
	list := openTable(ctx, path, true, j.m.times.settle, j.m.o.Now, j.m.o.Log)
	defer func() { _ = list.close(false); _ = removeTable(path) }()
	disk := c.to.storage.Kind == objects.Own
	sample, cold := []objects.Object{}, false
	err := j.each(ctx, c.from, sideFrom, func(all []objects.Object) error {
		for _, o := range all {
			if strings.HasPrefix(o.Key, objects.Mark) {
				continue
			}
			p.Files, p.Bytes, p.Largest = p.Files+1, p.Bytes+o.Size, max(p.Largest, o.Size)
			if !md5Form.MatchString(o.ETag) || o.Size > c.single {
				p.Marks++
			}
			if p.Requests++; o.Size > c.single {
				p.Requests += o.Size/max(c.part, o.Size/maxParts+1) + 2
			}
			switch why := unfit(o.Key, disk); {
			case o.Cold:
				cold = true
				bad(p, o.Key, "cold")
			case why != "":
				bad(p, o.Key, why)
			case len(sample) < samples && o.Size <= sampleMost:
				sample = append(sample, o)
			}
		}
		return list.found(ctx, all)
	})
	if err != nil {
		return nil, err
	}
	p.Requests += 2 * (p.Files/s3Page + 1)
	p.Reads = p.Bytes
	if err := j.looks(ctx, "names"); err != nil {
		return nil, err
	}
	if disk {
		if err := list.folders(ctx, func(name string) { bad(p, name, "folder") }); err != nil {
			return nil, err
		}
	}
	p.Needs = p.Bytes + p.Bytes/10
	if disk {
		floor := own.FloorOf(c.to.storage.Disk)
		p.Needs += floor
		if free := j.m.free(ctx, c.to.storage); free >= 0 {
			p.Free = free + floor
		}
	}
	room := j.m.o.Room()
	switch {
	case cold:
		p.No = "cold"
	case p.BadCount > 0:
		p.No = "names"
	case p.Free > 0 && p.Needs > p.Free, disk && j.m.free(ctx, c.to.storage) == 0, room > 0 && p.Files*perName > room/2:
		p.No = "room"
	}
	return sample, nil
}

// folders finds files that have the name of a folder. A disk cannot hold both.
func (t *table) folders(ctx context.Context, bad func(name string)) error {
	db, err := t.reader()
	if err != nil {
		return err
	}
	after, asked, said := "", "", map[string]bool{}
	for {
		rows, err := t.read(ctx, false, "name > ?1 ORDER BY name LIMIT ?2", after, s3Page)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		for _, r := range rows {
			after = r.name
			dir := r.name[:strings.LastIndex(r.name, "/")+1]
			if dir == "" || dir == asked {
				continue
			}
			asked = dir
			for i := range len(dir) {
				if dir[i] != '/' {
					continue
				}
				var there int
				if err := db.QueryRowContext(ctx, "SELECT count(*) FROM names WHERE name = ?1 OR name = ?2 AND size > 0", dir[:i], dir[:i+1]).Scan(&there); err != nil {
					return failed(ctx, err)
				}
				if there > 0 && !said[dir[:i]] {
					said[dir[:i]] = true
					bad(dir[:i])
				}
			}
		}
	}
}

// ready makes the bucket of the new side. Its name is in the row already.
func (j *job) ready(ctx context.Context, c *copier) error {
	if c.to.storage.Only == "" {
		if err := j.make(ctx, c.to); err != nil {
			return err
		}
	}
	return j.empty(ctx)
}

// make notes that the bucket is ours before it asks for it, since the answer may be lost.
func (j *job) make(ctx context.Context, to end) error {
	was := j.data.Made
	if !was {
		j.data.Made = true
		if err := j.save(ctx, objects.MoveLook, ""); err != nil {
			return err
		}
	}
	err := to.MakeBucket(ctx, to.bucket)
	if err != nil && !was && ctx.Err() == nil && !errors.Is(err, objects.ErrUnclear) {
		j.data.Made = false
		if err := j.save(ctx, objects.MoveLook, ""); err != nil {
			return err
		}
	}
	if errors.Is(err, objects.ErrExists) {
		return nil
	}
	return of(sideTo, err)
}

// empty deletes what a look left and fails with ErrInUse when more is there.
func (j *job) empty(ctx context.Context) error {
	to, err := j.end(ctx, j.row.ToStorage, j.row.ToBucket)
	if err != nil {
		return err
	}
	if err := tried(ctx, to); err != nil {
		return of(sideTo, err)
	}
	p, err := to.List(ctx, to.bucket, "", "", "", 1)
	if err != nil {
		return of(sideTo, err)
	}
	if len(p.Objects) > 0 {
		return of(sideTo, objects.ErrInUse)
	}
	return nil
}

// tried deletes what tests and looks left.
func tried(ctx context.Context, at end) error {
	for range 2 {
		p, err := at.List(ctx, at.bucket, objects.TryFolder, "", "", s3Page)
		if err != nil || len(p.Objects) == 0 {
			return err
		}
		names := []string{}
		for _, o := range p.Objects {
			names = append(names, o.Key)
		}
		if _, err := at.Delete(ctx, at.bucket, names); err != nil {
			return err
		}
	}
	return nil
}

// measure copies some files into the folder of tests and deletes them again.
func (j *job) measure(ctx context.Context, c *copier, sample []objects.Object, p *objects.BucketMovePlan) error {
	if err := j.looks(ctx, "speed"); err != nil {
		return err
	}
	if err := j.ready(ctx, c); err != nil {
		if errors.Is(err, objects.ErrInUse) {
			p.No = "not-empty"
			return nil
		}
		return err
	}
	if len(sample) == 0 {
		return nil
	}
	run, stop := context.WithTimeout(ctx, sampleTime)
	defer stop()
	var (
		all           sync.WaitGroup
		files, copied atomic.Int64
		tags          atomic.Bool
		mu            sync.Mutex
		first         error
	)
	began := time.Now()
	work := make(chan int)
	for range workers {
		all.Go(func() {
			for i := range work {
				n, tagged, err := c.sample(run, sample[i].Key, objects.TryFolder+"speed/"+strconv.Itoa(i))
				switch {
				case err == nil:
					files.Add(1)
					copied.Add(n)
					if tagged {
						tags.Store(true)
					}
				case run.Err() == nil && !errors.Is(err, objects.ErrNotFound):
					mu.Lock()
					first = err
					mu.Unlock()
					stop()
				}
			}
		})
	}
	for i := range sample {
		if run.Err() != nil {
			break
		}
		work <- i
	}
	close(work)
	all.Wait()
	took := time.Since(began).Seconds()
	if err := j.empty(ctx); err != nil {
		return err
	}
	if first != nil {
		return first
	}
	p.Tags = tags.Load() && c.to.storage.Can.Tags != objects.Yes
	if n, b := files.Load(), copied.Load(); n > 0 {
		p.Seconds = int64(took*max(float64(p.Files)/float64(n), float64(p.Bytes)/float64(max(b, 1)))) + 1
	}
	return nil
}

func (c *copier) sample(ctx context.Context, name, as string) (size int64, tagged bool, err error) {
	if c.from.storage.Can.Tags == objects.Yes {
		if t, err := c.from.Tags(ctx, c.from.bucket, name); err == nil {
			tagged = len(t) > 0
		}
	}
	body, o, err := c.from.Get(ctx, c.from.bucket, name, objects.Range{})
	if err != nil {
		return 0, tagged, of(sideFrom, err)
	}
	defer func() { _ = body.Close() }()
	if o.Size > sampleMost {
		return 0, tagged, objects.ErrNotFound
	}
	_, err = c.to.Put(ctx, c.to.bucket, as, body, o.Size, o, objects.Condition{})
	return o.Size, tagged, of(sideTo, err)
}

// planned waits for the owner. A plan nobody starts ends after a day.
func (j *job) planned(ctx context.Context) error {
	left := time.Unix(j.row.StepAt, 0).Add(j.m.times.plan).Sub(j.m.o.Now())
	if left <= 0 {
		return j.gone(ctx)
	}
	if !pause(ctx, min(left, time.Hour)) {
		return ctx.Err()
	}
	if _, err := j.m.side(ctx, j.bucket); errors.Is(err, objects.ErrNotFound) {
		return j.gone(ctx)
	}
	return nil
}

func (j *job) gone(ctx context.Context) error {
	if err := j.leave(ctx); err != nil {
		return err
	}
	return errAgain
}
