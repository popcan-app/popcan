package desk

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	followEvery = 5 * time.Second
	// followAgain is the rest after a bucket did not go over, or after the owner stopped its move.
	followAgain = time.Hour
)

// disks are those of this server.
func (d *Desk) disks(ctx context.Context) ([]rooms.DiskRoom, error) {
	if d.o.Disks == nil {
		return nil, nil
	}
	all, err := d.o.Disks(ctx)
	return slices.DeleteFunc(slices.Clone(all), func(r rooms.DiskRoom) bool { return r.Machine != "" }), err
}

// takes says whether a storage can be made on a disk of this server now, with room for what comes there.
func (d *Desk) takes(ctx context.Context, disk string, bytes int64) error {
	if !run.ValidSeat(disk) {
		return objects.ErrInvalid
	}
	if disk != "" {
		all, err := d.disks(ctx)
		if err != nil {
			return err
		}
		r, ok := rooms.Find(all, "", disk)
		switch {
		case !ok:
			return objects.ErrNotFound
		case r.Why == rooms.WhyAway:
			return objects.ErrDiskAway
		case r.Why == rooms.WhyFull:
			return objects.ErrFull
		case r.Why != "":
			return objects.ErrState
		}
	}
	free, total, err := d.o.Room(ctx, "", disk)
	switch {
	case diskGone(err):
		return errors.Join(objects.ErrDiskAway, err)
	case err != nil:
		return err
	case total > 0 && free-bytes-bytes/10 < own.FloorOf(disk):
		return objects.ErrFull
	}
	return nil
}

func (d *Desk) usedDisks() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []string{}
	for _, p := range d.places {
		if p.Kind == string(objects.Own) && !slices.Contains(out, p.Disk) {
			out = append(out, p.Disk)
		}
	}
	return out
}

func (d *Desk) diskNames(ctx context.Context) map[string]string {
	out := map[string]string{}
	for _, disk := range d.usedDisks() {
		if disk != "" {
			out[disk] = d.o.DiskName(ctx, disk)
		}
	}
	return out
}

// follower is the storage that takes the place of this one. It wants mu held.
func (d *Desk) follower(id string) *place {
	for _, p := range d.places {
		if p.Follows == id {
			return p
		}
	}
	return nil
}

func (d *Desk) followed(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.follower(id) != nil
}

// MoveStorage writes one row: a storage that follows the other. All the rest is read from the tables each time, so a stop
// at any moment changes nothing.
func (d *Desk) MoveStorage(ctx context.Context, id string, to objects.StorageTo) (objects.StorageCard, error) {
	none := objects.StorageCard{}
	if err := d.ready(ctx); err != nil {
		return none, err
	}
	done, err := d.turns.take(ctx, "places")
	if err != nil {
		return none, err
	}
	defer done()
	d.mu.Lock()
	p := d.places[id]
	if p == nil {
		d.mu.Unlock()
		return none, objects.ErrNotFound
	}
	s, free, bytes := p.whole(), p.ready() && !p.leaving && p.Follows == "", int64(0)
	next, disk := "", ""
	if f := d.follower(id); f != nil {
		next, disk = f.ID, f.Disk
	}
	for _, b := range d.buckets {
		if b.Storage == id {
			bytes += b.Bytes + b.wrote
		}
	}
	d.mu.Unlock()
	switch {
	case s.Kind != objects.Own || to.Machine != s.Machine:
		return none, objects.ErrUnsupported
	case next != "" && disk == to.Disk:
		return d.Card(ctx, next)
	case next != "" || !free:
		return none, objects.ErrState
	case to.Disk == s.Disk:
		return none, objects.ErrInvalid
	}
	if err := d.takes(ctx, to.Disk, bytes); err != nil {
		return none, err
	}
	return d.add(ctx, adding{
		Kind: objects.Own, Name: s.Name, Disk: to.Disk, AccessKey: own.AccessKey, Secret: objects.NewSecret(secretText()),
		can: "{}", state: "making", image: own.Image, follows: id,
	})
}

func (d *Desk) following(ctx context.Context) {
	t := time.NewTicker(followEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.Follow(ctx)
		}
	}
}

// Follow does the next thing for each storage that takes the place of another one. Run calls it every few seconds.
func (d *Desk) Follow(ctx context.Context) {
	if d.ready(ctx) != nil {
		return
	}
	d.mu.Lock()
	ids := []string{}
	for id, p := range d.places {
		if p.Follows != "" && p.ready() && !p.leaving {
			ids = append(ids, id)
		}
	}
	d.mu.Unlock()
	for _, id := range ids {
		err, said := d.follow(ctx, id), ""
		if err != nil {
			said = err.Error()
		}
		d.mu.Lock()
		p := d.places[id]
		fresh := p != nil && p.said != said
		if fresh {
			p.said = said
		}
		d.mu.Unlock()
		if fresh && err != nil && ctx.Err() == nil {
			d.o.Log.Warn("a storage does not take over from another one now", "storage", id, "err", err)
		}
	}
}

// follow does the next thing a storage needs to take the place of the one it follows.
func (d *Desk) follow(ctx context.Context, id string) error {
	var moves objects.MoveService
	if d.o.Moves != nil {
		moves = d.o.Moves()
	}
	d.mu.Lock()
	p := d.places[id]
	if p == nil || moves == nil || p.Follows == "" || p.leaving || p.state != objects.Works && p.state != objects.NoWrites {
		d.mu.Unlock()
		return nil
	}
	from := p.Follows
	old := d.places[from]
	first := old != nil && old.Usual == 1
	d.mu.Unlock()
	switch {
	case old == nil:
		return d.unfollow(ctx, id)
	case first:
		// What is new from now on needs no move.
		if err := d.takesFirst(ctx, id); err != nil {
			return err
		}
	}
	left := slices.DeleteFunc(d.rows(), func(b db.StorageBucket) bool { return b.Storage != from })
	if len(left) == 0 {
		return d.leaveOld(ctx, moves, id, from)
	}
	lasts := map[string]db.StorageMove{}
	for _, b := range left {
		m, err := d.o.Store.Q.StorageMoveOfBucket(ctx, b.Name)
		if errors.Is(err, errNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if lasts[b.Name] = m; m.ToStorage != id {
			continue
		}
		switch step := objects.MoveStep(m.Step); {
		case step == objects.MoveLook, step != objects.MoveOpen && moving(m.Step):
			return nil
		case step == objects.MovePlanned && planned(m):
			_, err := moves.Start(ctx, b.Name, m.ID)
			return errors.Join(err, d.rest(id, b.Name, err))
		}
	}
	var errs []error
	for _, b := range left {
		if b.State != "ready" || b.Closed != "" || d.rests(id, b.Name) || !d.goes(lasts[b.Name], id) {
			continue
		}
		_, err := moves.Look(ctx, b.Name, id)
		if err == nil {
			return errors.Join(errs...)
		}
		errs = append(errs, err, d.rest(id, b.Name, err))
	}
	return errors.Join(errs...)
}

func planned(m db.StorageMove) bool {
	var said struct{ Plan *objects.BucketMovePlan }
	return json.Unmarshal([]byte(m.Data), &said) == nil && said.Plan != nil && said.Plan.No == ""
}

// goes says whether a bucket may go over, by its last move. One the owner took back stays until they move it themselves,
// and one that can still go back to where it came from before waits until that is over.
func (d *Desk) goes(last db.StorageMove, to string) bool {
	rested := func(at int64) bool { return d.o.Now().Sub(time.Unix(at, 0)) >= followAgain }
	switch step := objects.MoveStep(last.Step); {
	case last.ID == "":
		return true
	case step == objects.MoveLook, step == objects.MovePlanned && last.ToStorage != to, moving(last.Step):
		return false
	case step == objects.MovePlanned:
		return rested(last.StepAt)
	case last.Back == 1 && last.FromStorage == to:
		return false
	case step == objects.MoveEnded && last.ToStorage == to:
		return rested(last.EndedAt)
	}
	return true
}

func (d *Desk) rests(id, bucket string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.places[id]
	return p == nil || d.o.Now().Before(p.later[bucket])
}

// rest lets a bucket that was refused wait, so that the others go on. It never fails.
func (d *Desk) rest(id, bucket string, why error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := d.places[id]; p != nil && why != nil {
		if p.later == nil {
			p.later = map[string]time.Time{}
		}
		p.later[bucket] = d.o.Now().Add(followAgain / 12)
	}
	return nil
}

func (d *Desk) takesFirst(ctx context.Context, id string) error {
	done, err := d.turns.take(ctx, "places")
	if err != nil {
		return err
	}
	defer done()
	if err := d.o.Store.Tx(ctx, func(q *db.Queries) error { return usual(ctx, q, id) }); err != nil {
		return err
	}
	return errors.Join(d.o.Store.Flush(), d.rereadPlace(ctx, id, objects.Secret{}))
}

// leaveOld removes the storage that was left once no bucket can go back to it. What the owner keeps of it, or did not decide
// about, holds it.
func (d *Desk) leaveOld(ctx context.Context, moves objects.MoveService, id, from string) error {
	rows, err := d.o.Store.Q.StorageMoves(ctx)
	if err != nil {
		return err
	}
	rows = slices.DeleteFunc(rows, func(m db.StorageMove) bool { return m.FromStorage != from && m.ToStorage != from })
	if slices.ContainsFunc(rows, func(m db.StorageMove) bool { return m.Step != string(objects.MoveOver) }) {
		return nil
	}
	for _, m := range rows {
		if m.ToStorage != id || m.Old != "there" {
			continue
		}
		if _, err := moves.Clean(ctx, m.Bucket, m.ID, true); err != nil {
			return err
		}
	}
	if len(rows) > 0 {
		return nil
	}
	if err := d.RemoveStorage(ctx, from); err != nil && !errors.Is(err, objects.ErrNotFound) {
		return err
	}
	return d.unfollow(ctx, id)
}

func (d *Desk) unfollow(ctx context.Context, id string) error {
	if _, err := d.o.Store.Q.StoragePlaceFollowed(ctx, id); err != nil {
		return err
	}
	return errors.Join(d.o.Store.Flush(), d.rereadPlace(ctx, id, objects.Secret{}))
}

// addFollows says how far each storage is that takes the place of another one.
func (d *Desk) addFollows(ctx context.Context, cards []objects.StorageCard) error {
	var moves []db.StorageMove
	rows := d.rows()
	for i := range cards {
		c := &cards[i]
		d.mu.Lock()
		p, from := d.places[c.ID], ""
		if p != nil {
			from = p.Follows
		}
		there := d.places[from] != nil
		d.mu.Unlock()
		if from == "" || !there {
			continue
		}
		if moves == nil {
			var err error
			if moves, err = d.o.Store.Q.StorageMoves(ctx); err != nil {
				return err
			}
		}
		c.Follows = followOf(c.ID, from, rows, moves)
	}
	return nil
}

func followOf(id, from string, rows []db.StorageBucket, moves []db.StorageMove) *objects.StorageFollow {
	out, until := &objects.StorageFollow{Storage: from}, int64(0)
	left, over, plan := map[string]bool{}, map[string]bool{}, ""
	for _, b := range rows {
		if b.Storage == from {
			left[b.Name] = true
		}
	}
	for _, m := range moves {
		if m.FromStorage != from {
			continue
		}
		until = max(until, m.UntilAt)
		switch step := objects.MoveStep(m.Step); {
		case m.ToStorage != id:
		case step == objects.MoveOpen, step == objects.MoveOver:
			over[m.Bucket] = over[m.Bucket] || !left[m.Bucket]
		case step == objects.MovePlanned:
			plan = m.Bucket
		default:
			out.Bucket = m.Bucket
		}
	}
	for _, is := range over {
		if is {
			out.Done++
		}
	}
	if out.All = out.Done + len(left); len(left) == 0 {
		out.Until = until
	} else if out.Bucket == "" {
		out.Bucket = plan
	}
	return out
}
