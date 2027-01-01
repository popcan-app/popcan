package desk

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Moved is what the file objects.Mark on the side a move left says, as JSON: where the bucket went.
type Moved struct {
	Storage string `json:"storage"`
	Bucket  string `json:"bucket"`
}

const maxMoved = 4 << 10

func secretText() string { return rand.Text() + rand.Text() }

// near is where a disk counts as nearly full.
func near(disk string, total int64) int64 {
	return max(2*own.FloorOf(disk), min(total/20, 50<<30))
}

// shownState wants mu held.
func (p *place) shownState() objects.StorageState {
	switch {
	case !p.ready():
		return objects.Making
	case p.state == objects.Works && p.low():
		return objects.NoWrites
	case p.state == objects.Works && p.Kind == string(objects.Own) && p.total > 0 && p.free < near(p.Disk, p.total):
		return objects.NearlyFull
	}
	return p.state
}

func (d *Desk) backed(ctx context.Context, b db.StorageBucket) (objects.BucketBackup, objects.Warning) {
	d.mu.Lock()
	p := d.places[b.Storage]
	mine, disk := p != nil && p.Kind == string(objects.Own), ""
	if mine {
		disk = p.Disk
	}
	d.mu.Unlock()
	if !mine {
		return objects.BucketBackup{}, objects.NoBackup
	}
	out, warning := objects.BucketBackup{}, objects.NoBackup
	if d.o.Backed != nil {
		out, warning = d.o.Backed(ctx, b.Name, disk)
	}
	out.Possible, out.On = true, b.Backup == 1
	if !out.On {
		warning = objects.NoBackup
	}
	return out, warning
}

func (d *Desk) rows() []db.StorageBucket {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []db.StorageBucket{}
	for _, b := range d.buckets {
		out = append(out, b.StorageBucket)
	}
	slices.SortFunc(out, func(a, b db.StorageBucket) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func (d *Desk) Page(ctx context.Context) (objects.StoragesPage, error) {
	if err := d.owners(ctx); err != nil {
		return objects.StoragesPage{}, err
	}
	old, err := d.old(ctx)
	if err != nil {
		return objects.StoragesPage{}, err
	}
	out := objects.StoragesPage{Storages: d.cards(ctx, old), Old: old, Providers: slices.Clone(providers)}
	out.FreeHere, _, _ = d.o.Room(ctx, "", "")
	if all, err := d.disks(ctx); err != nil {
		d.o.Log.Warn("the disks for storages were not read", "err", err)
	} else {
		out.Disks = rooms.Offer(all, rooms.Files)
	}
	out.Room = d.roomier(out.Storages)
	if err := d.addFollows(ctx, out.Storages); err != nil {
		return objects.StoragesPage{}, err
	}
	return out, nil
}

func (d *Desk) moveOf(ctx context.Context, bucket string) *objects.BucketMove {
	if d.o.Moves == nil {
		return nil
	}
	s := d.o.Moves()
	if s == nil {
		return nil
	}
	m, err := s.Get(ctx, bucket)
	if err != nil {
		return nil
	}
	if m.Step == objects.MoveEnded {
		// Of a move that was stopped only this counts later: its copies stay, and nobody else says so.
		if _, there := d.Storage(m.To.Storage); !there || m.Code != "not-trusted" || m.Switched > 0 {
			return nil
		}
	}
	return &m
}

// old are the files moves left, also of a bucket that is gone. While nobody said which side of a bucket holds, none is old.
func (d *Desk) old(ctx context.Context) ([]objects.StorageOldFiles, error) {
	rows, err := d.o.Store.Q.StorageMoves(ctx)
	if err != nil {
		return nil, err
	}
	out := []objects.StorageOldFiles{}
	for _, r := range rows {
		if r.Old == "" || d.waits(r.Bucket) {
			continue
		}
		f := objects.StorageOldFiles{Move: r.ID, Bucket: r.Bucket, Storage: r.FromStorage, Since: r.SwitchedAt, Kept: r.Old == "kept"}
		var said struct{ Lossy bool }
		_ = json.Unmarshal([]byte(r.Data), &said)
		f.Lossy = said.Lossy && r.Back == 1 && r.Step == string(objects.MoveOver)
		if s, ok := d.Storage(r.FromStorage); ok {
			f.StorageName, f.Given = s.Name, s.Only != ""
		}
		if r.Step == string(objects.MoveOpen) {
			f.Until = r.UntilAt
		}
		if m := d.moveOf(ctx, r.Bucket); m != nil && m.ID == r.ID {
			f.Bytes, f.Files = m.Bytes, m.Files
		}
		out = append(out, f)
	}
	return out, nil
}

func (d *Desk) waits(bucket string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	b := d.buckets[bucket]
	return b != nil && (b.Closed == objects.ClosedUnseen || b.Closed == objects.ClosedMoved)
}

func (d *Desk) cards(ctx context.Context, old []objects.StorageOldFiles) []objects.StorageCard {
	rows, names := d.rows(), d.diskNames(ctx)
	d.mu.Lock()
	out, state := []objects.StorageCard{}, map[string]objects.StorageState{}
	created := map[string]int64{}
	for _, p := range d.places {
		s := p.whole()
		c := objects.StorageCard{
			ID: s.ID, Name: s.Name, Kind: s.Kind, Disk: s.Disk, DiskName: names[s.Disk], Provider: s.Provider, Only: s.Only, Usual: p.Usual == 1, State: p.shownState(), Since: p.since.Unix(),
			Can: objects.StorageCan(s.Can), Affected: []objects.BucketUser{},
		}
		if s.Kind == objects.Own {
			c.Free, c.Total = p.free, p.total
			if c.State == objects.DiskAway {
				c.Free = 0
			}
		} else {
			c.Address, c.Region, c.AccessKey, c.Plain = s.Address, s.Region, s.AccessKey, strings.HasPrefix(s.Address, "http://")
		}
		if p.making != nil && !p.ready() {
			t := p.making.shown()
			c.Making = &t
		}
		out, state[s.ID], created[s.ID] = append(out, c), c.State, p.CreatedAt
	}
	d.mu.Unlock()
	slices.SortFunc(out, func(a, b objects.StorageCard) int {
		return cmp.Or(cmp.Compare(created[a.ID], created[b.ID]), cmp.Compare(a.ID, b.ID))
	})
	for i := range out {
		c := &out[i]
		if c.Kind == objects.Outside {
			c.Warning = objects.NoBackup
		}
		for _, b := range rows {
			if b.Storage != c.ID {
				continue
			}
			c.Buckets, c.Used = c.Buckets+1, c.Used+b.Bytes
			if c.Measured == 0 || b.MeasuredAt < c.Measured {
				c.Measured = b.MeasuredAt
			}
			last, w := d.backed(ctx, b)
			c.Warning = worst(c.Warning, w)
			if last.On && last.Last > 0 && (c.Backup == 0 || last.Last < c.Backup) {
				c.Backup = last.Last
			}
			bad := c.State == objects.Away || c.State == objects.DiskAway || c.State == objects.Refused || c.State == objects.NoWrites
			if bad && b.App != "" && b.AppGoneAt == 0 && !slices.ContainsFunc(c.Affected, func(u objects.BucketUser) bool { return u.App == b.App }) {
				c.Affected = append(c.Affected, objects.BucketUser{App: b.App, Title: d.o.Title(ctx, b.App)})
			}
		}
		for _, f := range old {
			if f.Storage == c.ID {
				c.Used += f.Bytes
			}
		}
	}
	return out
}

func worst(a, b objects.Warning) objects.Warning {
	order := []objects.Warning{"", objects.SameAccount, objects.SameDisk, objects.NoBackup}
	if slices.Index(order, b) > slices.Index(order, a) {
		return b
	}
	return a
}

// roomier is the largest bucket of a storage that gets full which has somewhere to go.
func (d *Desk) roomier(cards []objects.StorageCard) *objects.StorageRoom {
	for _, c := range cards {
		if c.Kind != objects.Own || c.State != objects.NearlyFull && c.State != objects.NoWrites || d.followed(c.ID) {
			continue
		}
		var best *objects.StorageRoom
		for _, b := range d.rows() {
			if b.Storage != c.ID || b.Closed != "" || b.State != "ready" || b.Bytes == 0 || best != nil && best.Frees >= b.Bytes {
				continue
			}
			for _, o := range d.offers(b, 1, nil) {
				if o.ID != c.ID && o.Why == "" && (o.Kind == objects.Outside || o.Free-b.Bytes-b.Bytes/10 > near(o.disk, 0)) {
					best = &objects.StorageRoom{Bucket: b.Name, Frees: b.Bytes, To: o.ID, ToName: o.Name}
					break
				}
			}
		}
		if best != nil {
			return best
		}
	}
	return nil
}

func (d *Desk) Card(ctx context.Context, id string) (objects.StorageCard, error) {
	if err := d.ready(ctx); err != nil {
		return objects.StorageCard{}, err
	}
	old, err := d.old(ctx)
	if err != nil {
		return objects.StorageCard{}, err
	}
	all := d.cards(ctx, old)
	if i := slices.IndexFunc(all, func(c objects.StorageCard) bool { return c.ID == id }); i >= 0 {
		return all[i], d.addFollows(ctx, all[i:i+1])
	}
	return objects.StorageCard{}, objects.ErrNotFound
}

// Offers are the storages a new app with this many kinds of files can choose, the usual one first. copies is what its file
// says about its backups.
func (d *Desk) Offers(ctx context.Context, app string, copies spec.Copies, buckets int) ([]objects.StorageOffer, error) {
	if err := d.ready(ctx); err != nil {
		return nil, err
	}
	warnings := map[string]objects.Warning{}
	for _, disk := range d.usedDisks() {
		warnings[disk] = objects.NoBackup
		if d.o.New != nil {
			warnings[disk] = d.o.New(ctx, app, copies, disk)
		}
	}
	out := []objects.StorageOffer{}
	for _, o := range d.offers(db.StorageBucket{}, buckets, warnings) {
		out = append(out, o.StorageOffer)
	}
	return out, nil
}

type offer struct {
	objects.StorageOffer
	disk string
}

// offers says for each storage what is against it. For a bucket that is there, what it asked for so far counts too. warnings
// are those of a new one on each disk of the owner. A storage whose place another one takes gets nothing new.
func (d *Desk) offers(b db.StorageBucket, buckets int, warnings map[string]objects.Warning) []offer {
	d.mu.Lock()
	defer d.mu.Unlock()
	if x := d.buckets[b.Name]; x != nil {
		b = x.StorageBucket
	}
	out := []offer{}
	for _, p := range d.places {
		if !p.ready() || p.leaving || d.follower(p.ID) != nil {
			continue
		}
		s := p.whole()
		o := offer{objects.StorageOffer{ID: s.ID, Name: s.Name, Kind: s.Kind, Usual: p.Usual == 1, Provider: s.Provider}, s.Disk}
		if s.Kind == objects.Own {
			o.Free, o.Warning = p.free, warnings[s.Disk]
			if b.Name != "" && (b.Backup == 0 || d.o.Backed == nil) {
				o.Warning = objects.NoBackup
			}
		} else {
			o.Warning = objects.NoBackup
		}
		taken := false
		if s.Only != "" {
			at := d.sharing(s)
			for _, x := range d.buckets {
				taken = taken || x.Bucket == s.Only && slices.Contains(at, x.Storage)
			}
		}
		switch state := p.shownState(); {
		case state == objects.Away || state == objects.DiskAway || state == objects.Refused:
			o.Why = "away"
		case state == objects.NoWrites || s.Kind == objects.Own && p.total > 0 && p.free-b.Bytes-b.Bytes/10 < own.FloorOf(p.Disk):
			o.Why = "room"
		case s.Only != "" && (taken || buckets > 1), s.Only == "" && s.Can.MakeBuckets != objects.Yes:
			o.Why = "one-bucket"
		case b.Asked == 1 && (s.Can.IfMatch != objects.Yes || s.Can.IfNoneMatch != objects.Yes):
			o.Why = "conditions"
		case s.Can.Parts != objects.Yes:
			o.Why = "parts"
		}
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b offer) int {
		if a.Usual != b.Usual {
			if a.Usual {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (d *Desk) Cards(ctx context.Context) ([]objects.BucketCard, error) {
	if err := d.owners(ctx); err != nil {
		return nil, err
	}
	out := []objects.BucketCard{}
	for _, r := range d.rows() {
		out = append(out, d.card(ctx, r))
	}
	return out, nil
}

func (d *Desk) card(ctx context.Context, r db.StorageBucket) objects.BucketCard {
	c := objects.BucketCard{
		Name: r.Name, App: r.App, Title: r.AppTitle, Gone: r.AppGoneAt, For: r.Ask, Storage: r.Storage, Bytes: r.Bytes, Files: r.Files, Measured: r.MeasuredAt,
		State: objects.BucketWorks,
	}
	if r.App != "" && r.AppGoneAt == 0 {
		c.Title = cmp.Or(d.o.Title(ctx, r.App), r.AppTitle)
		_, c.PutAway = spec.AwayIn(r.App)
	}
	_, c.Warning = d.backed(ctx, r)
	c.Move = d.moveOf(ctx, r.Name)
	b, _ := d.look(r.Name)
	d.mu.Lock()
	defer d.mu.Unlock()
	state := objects.Away
	if p := d.places[r.Storage]; p != nil {
		c.StorageName, c.Kind, state = p.Name, objects.Kind(p.Kind), p.shownState()
	}
	switch {
	case r.State == "making":
		c.State = objects.BucketMaking
	case r.Closed == objects.ClosedGone:
		c.State = objects.BucketGone
	case r.Closed == objects.ClosedMoved:
		c.State = objects.BucketWaits
	case r.Closed == objects.ClosedUnseen, state == objects.Away, state == objects.DiskAway, state == objects.Refused:
		c.State = objects.BucketAway
	case b.Full, state == objects.NoWrites:
		c.State = objects.BucketNoWrites
	}
	return c
}

func (d *Desk) Detail(ctx context.Context, name string) (objects.BucketDetail, error) {
	if err := d.owners(ctx); err != nil {
		return objects.BucketDetail{}, err
	}
	d.mu.Lock()
	b := d.buckets[name]
	if b == nil {
		d.mu.Unlock()
		return objects.BucketDetail{}, objects.ErrNotFound
	}
	r, moves := b.StorageBucket, b.moving
	access := []objects.BucketAccess{}
	for _, k := range d.keys {
		if i := slices.IndexFunc(k.rights, func(x objects.Right) bool { return x.Bucket == name }); i >= 0 {
			access = append(access, objects.BucketAccess{Kind: objects.KeyKind(k.Kind), Name: k.Name, Write: k.rights[i].Write, Used: k.UsedAt, From: k.UsedFrom})
		}
	}
	d.mu.Unlock()
	slices.SortFunc(access, func(a, b objects.BucketAccess) int { return cmp.Compare(a.Name, b.Name) })
	out := objects.BucketDetail{BucketCard: d.card(ctx, r), Access: access, AskedOpen: r.AskedOpen == 1, CanMoveTo: []objects.StorageOffer{}}
	out.Backup, _ = d.backed(ctx, r)
	out.Removeable = (r.App == "" || r.AppGoneAt != 0) && !moves
	for _, o := range d.offers(r, 1, nil) {
		if o.ID != r.Storage {
			out.CanMoveTo = append(out.CanMoveTo, o.StorageOffer)
		}
	}
	return out, nil
}

func (d *Desk) ChangeBucket(ctx context.Context, name string, in objects.BucketChange) (objects.BucketDetail, error) {
	if err := d.ready(ctx); err != nil {
		return objects.BucketDetail{}, err
	}
	b, err := d.look(name)
	if err != nil {
		return objects.BucketDetail{}, err
	}
	if in.Backup != nil {
		s, _ := d.Storage(b.At.Storage)
		if s.Kind != objects.Own {
			return objects.BucketDetail{}, objects.ErrUnsupported
		}
		on := int64(0)
		if *in.Backup {
			on = 1
		}
		_, err := d.o.Store.Q.StorageBucketBackup(ctx, db.StorageBucketBackupParams{Backup: on, Name: name})
		if err := d.changed(ctx, name, err); err != nil {
			return objects.BucketDetail{}, err
		}
	}
	if in.Side != "" {
		if err := d.choose(ctx, b, in.Side); err != nil {
			return objects.BucketDetail{}, err
		}
	}
	return d.Detail(ctx, name)
}

// choose opens a bucket whose old side has the mark of a move. The mark goes when the owner says that the old side holds,
// or the next restore would ask again.
func (d *Desk) choose(ctx context.Context, b objects.Bucket, side string) error {
	done, err := d.Claim(ctx)
	if err != nil {
		return err
	}
	defer done()
	if b, err = d.look(b.Name); err != nil {
		return err
	}
	if b.Closed != objects.ClosedMoved {
		return objects.ErrState
	}
	c, err := d.Client(ctx, b.At.Storage)
	if err != nil {
		return err
	}
	p, err := c.List(ctx, b.At.Bucket, objects.Mark, "", "", maxPage)
	if err != nil {
		return err
	}
	marks := []string{}
	for _, o := range p.Objects {
		marks = append(marks, o.Key)
	}
	switch side {
	case "old":
		if err := d.leavesNew(ctx, c, b, p.Objects); err != nil {
			return err
		}
		if len(marks) > 0 {
			if left, err := c.Delete(ctx, b.At.Bucket, marks); err != nil || len(left) > 0 {
				return cmp.Or(err, objects.ErrStorage)
			}
		}
	case "new":
		to, err := d.went(ctx, c, b, p.Objects)
		if err != nil {
			return err
		}
		if err := d.Switch(ctx, b.Name, b.At, to, func(tx *sql.Tx) error {
			if err := d.live(ctx, tx, b.Name, to); err != nil {
				return err
			}
			return d.leaves(ctx, d.o.Store.Q.WithTx(tx), b.Name, b.At, to, lastMark(p.Objects).Changed, false)
		}); err != nil {
			return err
		}
	default:
		return objects.ErrInvalid
	}
	_, err = d.o.Store.Q.StorageBucketClosed(ctx, db.StorageBucketClosedParams{Closed: "", Name: b.Name})
	return d.changed(ctx, b.Name, err)
}

// went reads where the last move led. The storage has to be known here and the bucket there.
func (d *Desk) went(ctx context.Context, c objects.Client, b objects.Bucket, marks []objects.Object) (objects.Side, error) {
	none := objects.Side{}
	if len(marks) == 0 {
		return none, objects.ErrNotFound
	}
	to, s, err := d.marked(ctx, c, b.At.Bucket, lastMark(marks).Key)
	if err != nil {
		return none, err
	}
	used, err := d.used(ctx, s, to.Bucket, func(m db.StorageMove) bool { return left(m, b.Name) })
	if err != nil || used {
		return none, cmp.Or(err, objects.ErrInUse)
	}
	at, err := d.Client(ctx, to.Storage)
	if err != nil {
		return none, err
	}
	p, err := at.List(ctx, to.Bucket, objects.Mark, "", "", 1)
	if err != nil {
		return none, err
	}
	if len(p.Objects) > 0 {
		return none, objects.ErrChanged
	}
	return to, nil
}

// marked is the side a mark names. It is ErrNotFound when that is unreadable or its storage is not known here.
func (d *Desk) marked(ctx context.Context, c objects.Client, real, mark string) (objects.Side, objects.Storage, error) {
	f, _, err := c.Get(ctx, real, mark, objects.Range{})
	if err != nil {
		return objects.Side{}, objects.Storage{}, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxMoved))
	if err != nil {
		return objects.Side{}, objects.Storage{}, err
	}
	var to Moved
	if json.Unmarshal(raw, &to) != nil || !outsideForm.MatchString(to.Bucket) {
		return objects.Side{}, objects.Storage{}, objects.ErrNotFound
	}
	s, ok := d.Storage(to.Storage)
	if !ok {
		return objects.Side{}, objects.Storage{}, objects.ErrNotFound
	}
	return objects.Side{Storage: to.Storage, Bucket: to.Bucket}, s, nil
}

// leavesNew puts the sides the marks name among the old files before the marks go, since nothing else knows of them. The
// newest comes last: the size is shown with the last move of a bucket.
func (d *Desk) leavesNew(ctx context.Context, c objects.Client, b objects.Bucket, marks []objects.Object) error {
	marks = slices.SortedStableFunc(slices.Values(marks), func(a, b objects.Object) int { return a.Changed.Compare(b.Changed) })
	for i, m := range marks {
		at, s, err := d.marked(ctx, c, b.At.Bucket, m.Key)
		if errors.Is(err, objects.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		used, err := d.used(ctx, s, at.Bucket, nil)
		if err != nil {
			return err
		}
		if used || s.Only != "" && s.Only != at.Bucket || s.Kind == objects.Outside && d.o.InBackups != nil && d.o.InBackups(s.Address, at.Bucket) || d.missing(ctx, at) {
			continue
		}
		if err := d.o.Store.Tx(ctx, func(q *db.Queries) error {
			return d.leaves(ctx, q, b.Name, at, b.At, m.Changed, i == len(marks)-1)
		}); err != nil {
			return err
		}
	}
	return d.o.Store.Flush()
}

func (d *Desk) missing(ctx context.Context, at objects.Side) bool {
	ctx, stop := context.WithTimeout(ctx, askWait)
	defer stop()
	c, err := d.Client(ctx, at.Storage)
	if err == nil {
		_, err = isEmpty(ctx, c, at.Bucket)
	}
	return errors.Is(err, objects.ErrNotFound)
}

func lastMark(marks []objects.Object) objects.Object {
	return slices.MaxFunc(marks, func(a, b objects.Object) int { return a.Changed.Compare(b.Changed) })
}

// left says that a move of this bucket is over and its old files are not being deleted.
func left(m db.StorageMove, bucket string) bool {
	return m.Bucket == bucket && m.Step == string(objects.MoveOver) && m.Old != "removing"
}

// live ends the moves whose old files are at the side that holds from now on.
func (d *Desk) live(ctx context.Context, tx *sql.Tx, bucket string, at objects.Side) error {
	q := d.o.Store.Q.WithTx(tx)
	all, err := q.StorageMoves(ctx)
	if err != nil {
		return err
	}
	for _, m := range all {
		if m.Bucket != bucket || m.FromStorage != at.Storage || m.FromBucket != at.Bucket {
			continue
		}
		if !left(m, bucket) {
			return objects.ErrInUse
		}
		if _, err := q.StorageMoveEnd(ctx, db.StorageMoveEndParams{Now: d.o.Now().Unix(), ID: m.ID}); err != nil {
			return err
		}
	}
	return nil
}

// leaves puts a side a bucket does not use among the old files, as the move did that the database forgot. A lossy one has
// files that are nowhere else.
func (d *Desk) leaves(ctx context.Context, q *db.Queries, bucket string, from, to objects.Side, at time.Time, lossy bool) error {
	id, now := ids.New(objects.MovePrefix), d.o.Now()
	if at.IsZero() || at.After(now) {
		at = now
	}
	r, err := q.StorageBucketGet(ctx, bucket)
	if err != nil {
		return err
	}
	back := int64(0)
	if lossy {
		back = 1
	}
	data, err := json.Marshal(map[string]any{"files": r.Files, "bytes": r.Bytes, "lossy": lossy})
	if err != nil {
		return err
	}
	if err := q.StorageMoveAdd(ctx, db.StorageMoveAddParams{
		ID: id, Bucket: bucket, FromStorage: from.Storage, FromBucket: from.Bucket, ToStorage: to.Storage, ToBucket: to.Bucket, Back: back, Step: string(objects.MoveOver), Data: "{}", Now: now.Unix(),
	}); err != nil {
		return err
	}
	// The end is now, so that Popcan is backed up after it, while the files are old since the switch.
	if _, err := q.StorageMoveEnd(ctx, db.StorageMoveEndParams{Now: now.Unix(), ID: id}); err != nil {
		return err
	}
	_, err = q.StorageMoveOver(ctx, db.StorageMoveOverParams{Old: "there", Data: string(data), Now: now.Unix(), Switched: at.Unix(), ID: id})
	return err
}

// RemoveBucket deletes a bucket no app uses, with its files.
func (d *Desk) RemoveBucket(ctx context.Context, name string) error {
	if err := d.owners(ctx); err != nil {
		return err
	}
	d.mu.Lock()
	b := d.buckets[name]
	used := b != nil && b.App != "" && b.AppGoneAt == 0
	d.mu.Unlock()
	if used {
		return objects.ErrInUse
	}
	return d.Remove(ctx, name, true)
}
