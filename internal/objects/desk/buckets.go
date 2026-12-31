package desk

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	errNoRows  = sql.ErrNoRows
	bucketForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
)

const (
	maxBuckets = 500
	maxTries   = 5
	maxPage    = 1000
)

func ending() string { return "-" + strings.ToLower(rand.Text()[:6]) }

func with(name, end string) string {
	return strings.TrimRight(name[:min(len(name), 63-len(end))], "-") + end
}

func (d *Desk) Buckets(ctx context.Context) ([]objects.Bucket, error) {
	if err := d.ready(ctx); err != nil {
		return nil, err
	}
	d.mu.Lock()
	names := slices.Sorted(maps.Keys(d.buckets))
	d.mu.Unlock()
	out := []objects.Bucket{}
	for _, n := range names {
		if b, err := d.look(n); !errors.Is(err, objects.ErrNotFound) {
			out = append(out, b)
		}
	}
	return out, nil
}

// Make makes a bucket, or goes on with one that was cut in the making. An empty name there is chosen here: where names are
// taken worldwide it gets a random ending, and a storage whose key opens one bucket has only that.
func (d *Desk) Make(ctx context.Context, in objects.Bucket) (objects.Bucket, error) {
	return d.make(ctx, in, "")
}

func (d *Desk) make(ctx context.Context, in objects.Bucket, ask string) (objects.Bucket, error) {
	if err := d.ready(ctx); err != nil {
		return in, err
	}
	if !bucketForm.MatchString(in.Name) || in.At.Bucket != "" && !bucketForm.MatchString(in.At.Bucket) {
		return in, objects.ErrInvalid
	}
	done, err := d.turns.take(ctx, "bucket "+in.Name)
	if err != nil {
		return in, err
	}
	defer done()
	d.mu.Lock()
	b, p, n := d.buckets[in.Name], d.places[in.At.Storage], len(d.buckets)
	var is objects.Storage
	usable := p != nil && p.ready() && !p.leaving
	if usable {
		is = p.whole()
	}
	var was db.StorageBucket
	if b != nil {
		was = b.StorageBucket
	}
	d.mu.Unlock()
	switch {
	case b != nil && (was.State != "making" || was.App != in.App || was.Slot != in.Slot || was.Storage != in.At.Storage):
		return in, objects.ErrExists
	case p == nil:
		return in, objects.ErrNotFound
	case !usable:
		return in, objects.ErrState
	case b == nil && n >= maxBuckets:
		return in, objects.ErrInvalid
	}
	if b == nil {
		if was, err = d.begin(ctx, is, in, ask); err != nil {
			return in, err
		}
	}
	if err := d.finish(ctx, is, was); err != nil {
		return in, err
	}
	out, ok := d.Bucket(in.Name)
	if !ok {
		return in, objects.ErrChanged
	}
	return out, nil
}

func (d *Desk) Claim(ctx context.Context) (done func(), err error) { return d.turns.take(ctx, "begin") }

// begin writes down that a bucket is made, before it is.
func (d *Desk) begin(ctx context.Context, s objects.Storage, in objects.Bucket, ask string) (db.StorageBucket, error) {
	done, err := d.Claim(ctx)
	if err != nil {
		return db.StorageBucket{}, err
	}
	defer done()
	if d.kept(in.Name) {
		return db.StorageBucket{}, objects.ErrExists
	}
	real := in.At.Bucket
	switch {
	case s.Only != "" && real != "" && real != s.Only:
		return db.StorageBucket{}, objects.ErrInvalid
	case s.Only != "":
		real = s.Only
	case real != "":
	case s.Kind == objects.Outside:
		real = with(in.Name, ending())
	default:
		real = in.Name
	}
	if s.Only == "" && s.Can.MakeBuckets != objects.Yes {
		return db.StorageBucket{}, objects.ErrUnsupported
	}
	if used, err := d.used(ctx, s, real, nil); err != nil {
		return db.StorageBucket{}, err
	} else if used {
		if s.Only != "" || in.At.Bucket != "" {
			return db.StorageBucket{}, objects.ErrInUse
		}
		real = with(in.Name, ending())
	}
	if s.Kind == objects.Outside && d.o.InBackups != nil && d.o.InBackups(s.Address, real) {
		return db.StorageBucket{}, objects.ErrInUse
	}
	title := ""
	if in.App != "" {
		title = textcap.Line(d.o.Title(ctx, in.App), 80)
	}
	backup := int64(0)
	if s.Kind == objects.Own {
		backup = 1
	}
	err = d.o.Store.Q.StorageBucketAdd(ctx, db.StorageBucketAddParams{
		Name: in.Name, App: in.App, AppTitle: title, Slot: in.Slot, Ask: textcap.Line(ask, 200), Storage: s.ID, Bucket: real, Backup: backup, CreatedAt: d.o.Now().Unix(),
	})
	if err := d.changed(ctx, in.Name, err); err != nil {
		return db.StorageBucket{}, err
	}
	return d.o.Store.Q.StorageBucketGet(ctx, in.Name)
}

// kept says that the backups of a bucket would lie among those of another.
func (d *Desk) kept(name string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for n := range d.buckets {
		if n != name && spec.BucketOf(n) == spec.BucketOf(name) {
			return true
		}
	}
	return false
}

// changed puts a change of a bucket on the disk and into memory.
func (d *Desk) changed(ctx context.Context, name string, err error) error {
	if err != nil {
		return err
	}
	if err := d.o.Store.Flush(); err != nil {
		return err
	}
	return d.reread(context.WithoutCancel(ctx), name)
}

// sharing are the storages with the same buckets as this one. It wants mu held.
func (d *Desk) sharing(s objects.Storage) []string {
	out := []string{}
	for id, p := range d.places {
		if objects.SamePlace(s, objects.Storage{ID: id, Kind: objects.Kind(p.Kind), Address: p.Address}) {
			out = append(out, id)
		}
	}
	return out
}

// taken are the real buckets of these storages that are a side of a bucket, of a move that is not over, or of one that still
// deletes in it. The moves skip names do not count.
func (d *Desk) taken(ctx context.Context, at []string, skip func(m db.StorageMove) bool) (map[string]bool, error) {
	moves, err := d.o.Store.Q.StorageMoves(ctx)
	if err != nil {
		return nil, err
	}
	left, err := d.o.Store.Q.StorageMovesLeft(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, m := range append(moves, left...) {
		if skip != nil && skip(m) {
			continue
		}
		if slices.Contains(at, m.FromStorage) {
			out[m.FromBucket] = true
		}
		if slices.Contains(at, m.ToStorage) {
			out[m.ToBucket] = true
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, b := range d.buckets {
		if slices.Contains(at, b.Storage) {
			out[b.Bucket] = true
		}
	}
	return out, nil
}

func (d *Desk) used(ctx context.Context, s objects.Storage, real string, skip func(m db.StorageMove) bool) (bool, error) {
	d.mu.Lock()
	at := d.sharing(s)
	d.mu.Unlock()
	all, err := d.taken(ctx, at, skip)
	return all[real], err
}

// others are the real buckets an app has at the place of a storage through another one.
func (d *Desk) others(ctx context.Context, s objects.Storage) (map[string]bool, error) {
	d.mu.Lock()
	at := slices.DeleteFunc(d.sharing(s), func(id string) bool { return id == s.ID })
	d.mu.Unlock()
	return d.taken(ctx, at, nil)
}

// HasBucket says that apps keep files in a bucket at this address, or may. No backup may go there.
func (d *Desk) HasBucket(address, name string) bool {
	ctx, stop := context.WithTimeout(context.Background(), dialWait)
	defer stop()
	if d.ready(ctx) != nil {
		return true
	}
	s := objects.Storage{Kind: objects.Outside, Address: address}
	d.mu.Lock()
	only := slices.ContainsFunc(d.sharing(s), func(id string) bool { return d.places[id].OnlyBucket == name })
	d.mu.Unlock()
	if only {
		return true
	}
	is, err := d.used(ctx, s, name, nil)
	return is || err != nil
}

func isEmpty(ctx context.Context, c objects.Client, name string) (bool, error) {
	p, err := c.List(ctx, name, "", "", "", 1)
	return len(p.Objects) == 0, err
}

// finish makes the bucket of a row that says making. A bucket of that name with files in it is somebody else's.
func (d *Desk) finish(ctx context.Context, s objects.Storage, r db.StorageBucket) error {
	c, err := d.Client(ctx, s.ID)
	if err != nil {
		return err
	}
	for range maxTries {
		if s.Only == "" {
			err = c.MakeBucket(ctx, r.Bucket)
		}
		if err != nil && !errors.Is(err, objects.ErrExists) {
			break
		}
		// Some storages answer yes for a bucket that was there, so it is looked at in either case.
		var empty bool
		if empty, err = isEmpty(ctx, c, r.Bucket); err == nil && empty {
			break
		}
		if s.Only != "" {
			err = cmp.Or(err, objects.ErrInUse)
			break
		}
		if err != nil && !errors.Is(err, objects.ErrDenied) {
			break
		}
		if r, err = d.rename(ctx, r); err != nil {
			return err
		}
		err = objects.ErrExists
	}
	if err != nil {
		return errors.Join(err, d.unmake(ctx, r.Name, err))
	}
	if err := d.flushDisk(ctx, s.ID); err != nil {
		return err
	}
	_, err = d.o.Store.Q.StorageBucketReady(ctx, r.Name)
	return d.changed(ctx, r.Name, err)
}

// unmake forgets a bucket that will never be made. After an error that may pass the row stays and is gone on with.
func (d *Desk) unmake(ctx context.Context, name string, why error) error {
	for _, passes := range []error{objects.ErrAway, objects.ErrUnclear, objects.ErrSlow, objects.ErrClock, objects.ErrFull, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(why, passes) {
			return nil
		}
	}
	_, err := d.o.Store.Q.StorageBucketDelete(ctx, name)
	return d.changed(ctx, name, err)
}

func (d *Desk) rename(ctx context.Context, r db.StorageBucket) (db.StorageBucket, error) {
	r.Bucket = with(r.Name, ending())
	_, err := d.o.Store.Q.StorageBucketRename(ctx, db.StorageBucketRenameParams{Bucket: r.Bucket, Name: r.Name})
	return r, d.changed(ctx, r.Name, err)
}

// flushDisk writes what the disk of a storage of ours still owes. A provider does that itself.
func (d *Desk) flushDisk(ctx context.Context, id string) error {
	d.mu.Lock()
	p := d.places[id]
	if p == nil || p.Kind != string(objects.Own) {
		d.mu.Unlock()
		return nil
	}
	machine, placement, owed := p.Machine, p.Placement, p.owes
	p.owes = false
	d.mu.Unlock()
	rt, err := d.o.Runtimes.Apps(ctx, machine)
	if err == nil {
		if f, ok := rt.(Flushes); ok {
			err = f.Flush(ctx, own.App(id), placement)
		} else {
			err = errors.ErrUnsupported
		}
	}
	if err == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p.owes = p.owes || owed
	if errors.Is(err, errors.ErrUnsupported) {
		return fmt.Errorf("%w: its engine cannot flush the disk", objects.ErrUnsupported)
	}
	return errors.Join(objects.ErrAway, err)
}

// Remove forgets a bucket, with files after everything in it is deleted. Its key has to go first, or an app writes on.
// One that is still being made has no file of an app, so what is in it stays.
func (d *Desk) Remove(ctx context.Context, name string, files bool) error {
	if err := d.ready(ctx); err != nil {
		return err
	}
	done, err := d.turns.take(ctx, "bucket "+name)
	if err != nil {
		return err
	}
	defer done()
	b, err := d.look(name)
	if err != nil {
		return err
	}
	if b.Moving {
		return objects.ErrInUse
	}
	s, ok := d.Storage(b.At.Storage)
	if files && ok && b.Closed != objects.ClosedGone {
		clear := d.empty
		if b.Closed == objects.ClosedMaking {
			clear = d.unbegin
		}
		if err := clear(ctx, s, b.At.Bucket); err != nil {
			return err
		}
	}
	_, err = d.o.Store.Q.StorageBucketDelete(ctx, name)
	if err := d.changed(ctx, name, err); err != nil {
		return err
	}
	if files && d.o.Gone != nil {
		d.o.Gone(ctx, name)
	}
	return nil
}

// unbegin takes away a bucket that was being made, unless there is something in it or it is not ours.
func (d *Desk) unbegin(ctx context.Context, s objects.Storage, real string) error {
	if s.Only != "" || s.Can.MakeBuckets != objects.Yes {
		return nil
	}
	c, err := d.Client(ctx, s.ID)
	if err != nil {
		return err
	}
	err = c.RemoveBucket(ctx, real)
	for _, stays := range []error{objects.ErrNotFound, objects.ErrInUse, objects.ErrDenied} {
		if errors.Is(err, stays) {
			return nil
		}
	}
	return err
}

// empty deletes every file of a bucket and, where Popcan makes buckets, the bucket.
func (d *Desk) empty(ctx context.Context, s objects.Storage, real string) error {
	c, err := d.Client(ctx, s.ID)
	if err != nil {
		return err
	}
	for {
		p, err := c.List(ctx, real, "", "", "", maxPage)
		if errors.Is(err, objects.ErrNotFound) {
			return nil
		}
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
		failed, err := c.Delete(ctx, real, keys)
		if err != nil {
			return err
		}
		if len(failed) == len(keys) {
			return objects.ErrDenied
		}
	}
	all, err := c.Uploads(ctx, real)
	if err != nil && !errors.Is(err, objects.ErrUnsupported) {
		return err
	}
	for _, u := range all {
		if err := c.Abort(ctx, u); err != nil && !errors.Is(err, objects.ErrNotFound) {
			return err
		}
	}
	if s.Only != "" || s.Can.MakeBuckets != objects.Yes {
		return nil
	}
	if err := c.RemoveBucket(ctx, real); err != nil && !errors.Is(err, objects.ErrNotFound) {
		return err
	}
	return nil
}

// Give makes a key, or gives the one with this id other rights.
func (d *Desk) Give(ctx context.Context, k objects.Key) (objects.Key, error) {
	if err := d.ready(ctx); err != nil {
		return k, err
	}
	rights, err := json.Marshal(k.Rights)
	if err != nil || len(k.Rights) == 0 || !d.rightsOK(k.Rights) {
		return k, errors.Join(objects.ErrInvalid, err)
	}
	done, err := d.turns.take(ctx, "keys")
	if err != nil {
		return k, err
	}
	defer done()
	if k.ID != "" {
		return d.regive(ctx, k, string(rights))
	}
	k.ID, k.Secret = objects.KeyPrefix+rand.Text()[:18], objects.NewSecret(rand.Text()+rand.Text())
	title := string(k.Kind)
	if k.App != "" {
		title = textcap.Line(d.o.Title(ctx, k.App), 80)
	}
	at, err := d.o.Secrets.Put(ctx, "", stashed(title+" storage key", k.ID, k.Secret))
	if err != nil {
		return k, err
	}
	err = d.o.Store.Q.StorageKeyAdd(ctx, db.StorageKeyAddParams{
		ID: k.ID, Secret: at, Kind: string(k.Kind), Name: title, App: k.App, Rights: string(rights), EndsAt: k.Ends, CreatedAt: d.o.Now().Unix(),
	})
	if err != nil {
		return k, errors.Join(err, d.o.Secrets.Delete(context.WithoutCancel(ctx), at))
	}
	if err := d.o.Store.Flush(); err != nil {
		return k, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.keys[k.ID] = &key{
		ID: k.ID, Secret: at, Kind: string(k.Kind), Name: title, App: k.App, Rights: string(rights), EndsAt: k.Ends, CreatedAt: d.o.Now().Unix(), secret: k.Secret, rights: slices.Clone(k.Rights),
	}
	return k, nil
}

func stashed(name, user string, secret objects.Secret) secrets.Secret {
	return secrets.Secret{Kind: secrets.KindPassword, Name: name, Username: user, Value: secret.Open(), Private: true}
}

func (d *Desk) rightsOK(rights []objects.Right) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !slices.ContainsFunc(rights, func(r objects.Right) bool {
		return d.buckets[r.Bucket] == nil || r.Folder != "" && !strings.HasSuffix(r.Folder, "/")
	})
}

func (d *Desk) regive(ctx context.Context, k objects.Key, rights string) (objects.Key, error) {
	n, err := d.o.Store.Q.StorageKeyRights(ctx, db.StorageKeyRightsParams{Rights: rights, ID: k.ID})
	if err == nil && n == 0 {
		err = objects.ErrNotFound
	}
	if err = errors.Join(err, d.o.Store.Flush()); err != nil {
		return k, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	x := d.keys[k.ID]
	if x == nil {
		return k, objects.ErrNotFound
	}
	x.Rights, x.rights = rights, slices.Clone(k.Rights)
	return x.whole(), nil
}

func (d *Desk) Take(ctx context.Context, id string) error {
	if err := d.ready(ctx); err != nil {
		return err
	}
	done, err := d.turns.take(ctx, "keys")
	if err != nil {
		return err
	}
	defer done()
	d.mu.Lock()
	k := d.keys[id]
	d.mu.Unlock()
	if k == nil {
		return objects.ErrNotFound
	}
	if _, err := d.o.Store.Q.StorageKeyDelete(ctx, id); err != nil {
		return err
	}
	if err := d.o.Store.Flush(); err != nil {
		return err
	}
	d.mu.Lock()
	delete(d.keys, id)
	d.mu.Unlock()
	return d.o.Secrets.Delete(ctx, k.Secret)
}

// Switch answers without an error only when the new side is on the disk. When that failed nobody finds the bucket until the
// database can be read and flushed, and then it lies where that says. The caller holds the writes meanwhile.
func (d *Desk) Switch(ctx context.Context, name string, from, to objects.Side, also func(tx *sql.Tx) error) error {
	if err := d.ready(ctx); err != nil {
		return err
	}
	d.mu.Lock()
	b, p := d.buckets[name], d.places[to.Storage]
	switch {
	case b == nil || p == nil:
		d.mu.Unlock()
		return objects.ErrNotFound
	case b.side() != from:
		d.mu.Unlock()
		return objects.ErrChanged
	}
	d.mu.Unlock()
	tx, err := d.o.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	n, err := d.o.Store.Q.WithTx(tx).StorageBucketSwitch(ctx, db.StorageBucketSwitchParams{
		ToStorage: to.Storage, ToBucket: to.Bucket, Name: name, FromStorage: from.Storage, FromBucket: from.Bucket, Gen: from.Gen,
	})
	if err == nil && n == 0 {
		err = objects.ErrChanged
	}
	if err == nil && also != nil {
		err = also(tx)
	}
	if err != nil {
		return errors.Join(err, tx.Rollback())
	}
	err = tx.Commit()
	if err = errors.Join(err, d.o.Store.Flush()); err == nil {
		err = d.reread(context.WithoutCancel(ctx), name)
	}
	if err != nil {
		d.doubt(name)
	}
	return err
}

// Reread shows a bucket as its row and its move say now. The mover calls it when a move begins or ends.
func (d *Desk) Reread(ctx context.Context, name string) error {
	if err := d.ready(ctx); err != nil {
		return err
	}
	return d.reread(ctx, name)
}

// Flush writes what the disk of a storage of the owner still owes.
func (d *Desk) Flush(ctx context.Context, storage string) error { return d.flushDisk(ctx, storage) }

func (d *Desk) doubt(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if b := d.buckets[name]; b != nil {
		b.unsure, b.settled = true, d.o.Now()
	}
}

// ForApps is apart because Desk.Give gives a key and this one what an app needs.
func (d *Desk) ForApps() objects.ForApps { return forApps{d} }

type forApps struct{ d *Desk }

// Give takes at only for buckets that are not there yet. Without it that is the usual storage.
func (f forApps) Give(ctx context.Context, app string, want []spec.Storage, at string) (objects.Values, error) {
	d := f.d
	if err := d.owners(ctx); err != nil {
		return objects.Values{}, err
	}
	want = slices.DeleteFunc(slices.Clone(want), func(s spec.Storage) bool { return !s.Use })
	if app == "" || len(want) == 0 || len(want) > spec.MaxStorage {
		return objects.Values{}, objects.ErrInvalid
	}
	if slices.ContainsFunc(want, func(s spec.Storage) bool { return s.Browser }) {
		return objects.Values{}, objects.ErrUnsupported
	}
	done, err := d.turns.take(ctx, "app "+app)
	if err != nil {
		return objects.Values{}, err
	}
	defer done()
	v := objects.Values{
		Address: fmt.Sprintf("http://%s:%d", spec.PopcanHost, port()), Host: spec.PopcanHost, Port: strconv.Itoa(port()), Region: objects.Region, Buckets: map[string]string{},
	}
	rights := []objects.Right{}
	for _, w := range want {
		name, err := d.give(ctx, app, w, at)
		if err != nil {
			return objects.Values{}, err
		}
		v.Buckets[w.Name] = name
	}
	have, _ := d.ofApp(app)
	for _, b := range have {
		rights = append(rights, objects.Right{Bucket: b.Name, Write: true})
	}
	k, err := d.keyOf(ctx, app, rights)
	if err != nil {
		return objects.Values{}, err
	}
	v.Key, v.Secret = k.ID, k.Secret
	return v, nil
}

func port() int {
	for _, w := range spec.AllWays() {
		if w.Name == spec.WayStorage {
			return w.Port
		}
	}
	return 0
}

// ofApp are the buckets of an app that is there, and the key it has.
func (d *Desk) ofApp(app string) ([]db.StorageBucket, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out, id := []db.StorageBucket{}, ""
	for _, name := range slices.Sorted(maps.Keys(d.buckets)) {
		if b := d.buckets[name]; b.App == app && b.AppGoneAt == 0 {
			out = append(out, b.StorageBucket)
		}
	}
	for _, k := range d.keys {
		if k.App == app && k.Kind == string(objects.KeyApp) {
			id = k.ID
		}
	}
	return out, id
}

func (d *Desk) give(ctx context.Context, app string, w spec.Storage, at string) (string, error) {
	if !spec.ValidSlot(w.Name) {
		return "", objects.ErrInvalid
	}
	have, _ := d.ofApp(app)
	if i := slices.IndexFunc(have, func(b db.StorageBucket) bool { return b.Slot == w.Name }); i >= 0 {
		if have[i].State == "making" {
			_, err := d.Make(ctx, objects.Bucket{Name: have[i].Name, App: app, Slot: w.Name, At: objects.Side{Storage: have[i].Storage}})
			return have[i].Name, err
		}
		return have[i].Name, nil
	}
	if at == "" {
		at = d.usual()
	}
	name := with(strings.ReplaceAll(app+"-"+w.Name, "_", "-"), "")
	for range maxTries {
		_, err := d.make(ctx, objects.Bucket{Name: name, App: app, Slot: w.Name, At: objects.Side{Storage: at}}, w.Ask)
		if !errors.Is(err, objects.ErrExists) {
			return name, err
		}
		name = with(name, ending())
	}
	return "", objects.ErrExists
}

func (d *Desk) usual() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, p := range d.places {
		if p.Usual == 1 {
			return id
		}
	}
	return ""
}

func (d *Desk) keyOf(ctx context.Context, app string, rights []objects.Right) (objects.Key, error) {
	_, id := d.ofApp(app)
	if id == "" {
		return d.Give(ctx, objects.Key{Kind: objects.KeyApp, App: app, Rights: rights})
	}
	d.mu.Lock()
	k := d.keys[id].whole()
	d.mu.Unlock()
	if k.Secret.Empty() {
		// Somebody deleted it in the Stash, or the Stash does not answer now.
		if err := d.renew(ctx, id); err != nil {
			return k, err
		}
	} else if slices.Equal(k.Rights, rights) {
		return k, nil
	}
	return d.Give(ctx, objects.Key{ID: id, Rights: rights})
}

// renew gives a key whose secret is gone from the Stash another one.
func (d *Desk) renew(ctx context.Context, id string) error {
	d.mu.Lock()
	k := *d.keys[id]
	d.mu.Unlock()
	v, err := d.o.Secrets.Value(ctx, k.Secret, reader)
	secret := objects.NewSecret(v)
	switch {
	case errors.Is(err, secrets.ErrNotFound):
		secret = objects.NewSecret(rand.Text() + rand.Text())
		if k.Secret, err = d.o.Secrets.Put(ctx, "", stashed(k.Name+" storage key", id, secret)); err != nil {
			return err
		}
		if _, err := d.o.Store.Q.StorageKeySecret(ctx, db.StorageKeySecretParams{Secret: k.Secret, ID: id}); err != nil {
			return err
		}
		if err := d.o.Store.Flush(); err != nil {
			return err
		}
	case err != nil:
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if x := d.keys[id]; x != nil {
		x.Secret, x.secret = k.Secret, secret
	}
	return nil
}

// End takes the key of an app that goes and its buckets on servers of the owner. Those outside go with outside, or stay in the
// list.
func (f forApps) End(ctx context.Context, app string, outside bool) error {
	d := f.d
	if err := d.owners(ctx); err != nil {
		return err
	}
	done, err := d.turns.take(ctx, "app "+app)
	if err != nil {
		return err
	}
	defer done()
	have, id := d.ofApp(app)
	if id != "" {
		if err := d.Take(ctx, id); err != nil {
			return err
		}
	}
	left := []string{}
	for _, b := range have {
		if err := d.stopMove(ctx, b.Name); err != nil {
			return err
		}
		is, err := d.look(b.Name)
		if err != nil && !errors.Is(err, objects.ErrNotFound) {
			return err
		}
		if s, _ := d.Storage(is.At.Storage); !outside && s.Kind == objects.Outside {
			left = append(left, b.Name)
		} else {
			if err := d.Remove(ctx, b.Name, true); err != nil && !errors.Is(err, objects.ErrNotFound) {
				return err
			}
		}
	}
	if len(left) == 0 {
		return nil
	}
	if _, err := d.o.Store.Q.StorageBucketsLeft(ctx, db.StorageBucketsLeftParams{Now: d.o.Now().Unix(), App: app}); err != nil {
		return err
	}
	for _, name := range left {
		if err := d.changed(ctx, name, nil); err != nil {
			return err
		}
	}
	return nil
}

// stopMove ends a move of a bucket whose app goes, and a plan of one, which has a bucket at the other side already. After
// the switch only the way back ends, and the old files stay in the list until the owner says what becomes of them.
func (d *Desk) stopMove(ctx context.Context, name string) error {
	b, err := d.look(name)
	if errors.Is(err, objects.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var moves objects.MoveService
	if d.o.Moves != nil {
		moves = d.o.Moves()
	}
	if moves == nil {
		if b.Moving {
			return objects.ErrInUse
		}
		return nil
	}
	m, err := moves.Get(ctx, name)
	switch {
	case errors.Is(err, objects.ErrNotFound) && !b.Moving:
		return nil
	case err != nil:
	case m.Step == objects.MoveOpen:
		_, err = moves.Clean(ctx, name, m.ID, false)
	case b.Moving || m.Step == objects.MoveLook || m.Step == objects.MovePlanned:
		_, err = moves.Stop(ctx, name)
	}
	return err
}
