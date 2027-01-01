package desk

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/objects/try"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	running = "running"
	passed  = "done"
	failed  = "failed"
	stopped = "stopped"

	// tryWait is the longest a test may take, trialKeeps how long its result can be used.
	tryWait    = 5 * time.Minute
	makeWait   = 30 * time.Minute
	trialKeeps = time.Hour
	maxTrials  = 20
	maxPlaces  = 20
)

var (
	outsideSteps = []string{"reach", "write", "change", "large"}
	ownSteps     = []string{"pull", "start", "write"}
	stepOf       = map[string]string{
		try.Reach: "reach", try.Clock: "reach", try.List: "reach", try.Make: "write", try.Write: "write", try.Delete: "write",
		try.Changes: "change", try.IfNoneMatch: "change", try.IfMatch: "change", try.Tags: "change",
		try.Half: "large", try.Parts: "large", try.CopyParts: "large",
	}
)

// trial is a test that runs or ran, or the making of a storage. All but the channel and the storage is guarded by Desk.mu.
type trial struct {
	objects.StorageTry
	storage objects.Storage
	ctx     context.Context
	stop    context.CancelFunc
	begun   bool
	ended   chan struct{}
	at      time.Time
	used    bool
}

func (t *trial) shown() objects.StorageTry {
	out := t.StorageTry
	out.Results, out.Left, out.Buckets = slices.Clone(t.Results), slices.Clone(t.Left), slices.Clone(t.Buckets)
	return out
}

// trying wants mu held.
func (d *Desk) trying(s objects.Storage, steps []string) *trial {
	t := &trial{
		ID: ids.New(objects.TrialPrefix), Storage: s.ID, Steps: steps, Step: steps[0], Status: running, Results: []objects.StorageTried{}, Left: []string{}, Buckets: []string{}, storage: s, stop: func() {}, ended: make(chan struct{}), at: d.o.Now(),
	}
	for _, w := range try.Whats {
		if s.Kind == objects.Outside {
			t.Results = append(t.Results, objects.StorageTried{What: w, Answer: try.Open})
		}
	}
	for id, x := range d.trials {
		if x.Status != running && d.o.Now().Sub(x.at).Abs() > trialKeeps {
			delete(d.trials, id)
		}
	}
	d.trials[t.ID] = t
	return t
}

func (d *Desk) tried(t *trial, r objects.StorageTried) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if t.storage.Kind == objects.Outside {
		t.Step = stepOf[r.What]
	}
	i := slices.IndexFunc(t.Results, func(x objects.StorageTried) bool { return x.What == r.What })
	if i < 0 {
		t.Results = append(t.Results, r)
		return
	}
	t.Results[i] = r
}

// Try begins a test of what the owner typed. With the id of a storage that is there, the secret may stay away while the
// address and the key are the same.
func (d *Desk) Try(ctx context.Context, in objects.StorageAsk) (objects.StorageTry, error) {
	if err := d.ready(ctx); err != nil {
		return objects.StorageTry{}, err
	}
	was, there := d.Storage(in.ID)
	if in.ID != "" && !there {
		return objects.StorageTry{}, objects.ErrNotFound
	}
	if in.Kind == objects.Own {
		return d.tryOwn(was, there)
	}
	if there && was.Kind != objects.Outside {
		return objects.StorageTry{}, objects.ErrInvalid
	}
	if there && in.Address == "" && in.Region == "" && in.Account == "" {
		in.Provider, in.Address, in.Region = other, was.Address, was.Region
	}
	if there {
		in.Key, in.Bucket = cmp.Or(in.Key, was.AccessKey), cmp.Or(in.Bucket, was.Only)
	}
	s, err := d.outside(in)
	if err != nil {
		return objects.StorageTry{}, err
	}
	s.ID = was.ID
	if there {
		s.Provider = was.Provider
	}
	if s.Secret.Empty() && there && s.Address == was.Address && s.AccessKey == was.AccessKey {
		s.Secret = was.Secret
	}
	if !keyForm.MatchString(s.Secret.Open()) {
		return objects.StorageTry{}, objects.ErrInvalid
	}
	d.mu.Lock()
	n := 0
	for _, t := range d.trials {
		if t.Status == running {
			n++
		}
	}
	if n >= maxTrials {
		d.mu.Unlock()
		return objects.StorageTry{}, objects.ErrSlow
	}
	t := d.trying(s, outsideSteps)
	run, stop := context.WithTimeout(context.WithoutCancel(ctx), tryWait)
	t.stop = stop
	out := t.shown()
	d.mu.Unlock()
	go func() {
		defer stop()
		d.outsideTry(run, t)
	}()
	return out, nil
}

// tryOwn tries a storage of ours again, or goes on with one whose making failed.
func (d *Desk) tryOwn(s objects.Storage, there bool) (objects.StorageTry, error) {
	if !there || s.Kind != objects.Own {
		return objects.StorageTry{}, objects.ErrInvalid
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.places[s.ID]
	if p == nil {
		return objects.StorageTry{}, objects.ErrNotFound
	}
	if p.making != nil && p.making.Status == running {
		return p.making.shown(), nil
	}
	return d.beginMaking(p).shown(), nil
}

func (d *Desk) ended(t *trial, can objects.Can, code string, err error) {
	left := []string{}
	if f, ok := errors.AsType[*try.Failure](err); ok {
		left = f.Left
	}
	if err != nil {
		d.o.Log.Info("a test of a storage ended", "code", code, "err", err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	t.Can, t.Left, t.Code, t.Status, t.at = objects.StorageCan(can), left, code, passed, d.o.Now()
	switch {
	case code == stopped:
		t.Status = stopped
	case code != "":
		t.Status = failed
	}
	close(t.ended)
}

func (d *Desk) outsideTry(ctx context.Context, t *trial) {
	s := t.storage
	c := d.made(s)
	if s.Only != "" && d.o.InBackups != nil && d.o.InBackups(s.Address, s.Only) {
		d.ended(t, objects.Can{}, "backups", nil)
		return
	}
	can, err := try.Outside(ctx, c, s.Only, func(r objects.StorageTried) { d.tried(t, r) })
	can.Tried = d.o.Now().Unix()
	if at := c.Clock(); !at.IsZero() {
		if apart := d.o.Now().Sub(at); apart.Abs() > try.Skew {
			d.mu.Lock()
			t.Minutes = int(apart.Round(time.Minute) / time.Minute)
			d.mu.Unlock()
		}
	}
	code := codeOf(ctx, err)
	if err == nil && s.Only != "" {
		if empty, look := isEmpty(ctx, c, s.Only); look != nil {
			code, err = "other", look
		} else if others, look := d.others(ctx, s); look != nil {
			code, err = "other", look
		} else if others[s.Only] || !empty && !d.ours(s.ID, s.Only) {
			code = "not-empty"
		}
	}
	if err == nil && s.Only == "" && can.MakeBuckets != objects.Yes {
		all, _ := c.Buckets(ctx)
		d.mu.Lock()
		at := d.sharing(s)
		d.mu.Unlock()
		taken, look := d.taken(ctx, at, nil)
		all = slices.DeleteFunc(all, func(n string) bool {
			return look != nil || taken[n] || d.o.InBackups != nil && d.o.InBackups(s.Address, n)
		})
		empty := try.Empty(ctx, c, all)
		d.mu.Lock()
		t.Buckets = empty
		d.mu.Unlock()
	}
	if err == nil && code == "" && s.ID != "" {
		d.again(ctx, s, can)
	}
	d.ended(t, can, code, err)
}

func (d *Desk) ours(id, real string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, b := range d.buckets {
		if id != "" && b.Storage == id && b.Bucket == real {
			return true
		}
	}
	return false
}

// again keeps what a new test of a storage with the keys it has now said.
func (d *Desk) again(ctx context.Context, s objects.Storage, can objects.Can) {
	is, ok := d.Storage(s.ID)
	if !ok || is.Address != s.Address || is.AccessKey != s.AccessKey || is.Secret.Open() != s.Secret.Open() || is.Only != s.Only {
		return
	}
	d.keepCan(ctx, s.ID, can)
	d.saw(s.ID, objects.Works)
}

func (d *Desk) keepCan(ctx context.Context, id string, can objects.Can) {
	raw, err := json.Marshal(can)
	if err == nil {
		_, err = d.o.Store.Q.StoragePlaceCan(ctx, db.StoragePlaceCanParams{Can: string(raw), ID: id})
	}
	if err != nil {
		d.o.Log.Warn("what a storage can do was not kept", "err", err)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := d.places[id]; p != nil {
		p.Can = string(raw)
	}
}

// codeOf says why a test failed, in the words of the panel.
func codeOf(ctx context.Context, err error) string {
	what := ""
	if f, ok := errors.AsType[*try.Failure](err); ok {
		what = f.What
	}
	switch {
	case err == nil:
		return ""
	case errors.Is(ctx.Err(), context.Canceled):
		return stopped
	case errors.Is(err, objects.ErrClock):
		return "clock"
	case errors.Is(err, objects.ErrFull):
		return "disk"
	case errors.Is(err, errForbidden):
		return "address"
	case errors.Is(err, objects.ErrAway), errors.Is(err, objects.ErrUnclear), errors.Is(err, context.DeadlineExceeded):
		return "unreachable"
	case errors.Is(err, try.ErrKey):
		return "unknown-key"
	case errors.Is(err, try.ErrList):
		return "may-not-list"
	case errors.Is(err, try.ErrEmpty):
		return "not-empty"
	case errors.Is(err, try.ErrWrong) && what == try.Changes:
		return "late"
	case what == try.List && errors.Is(err, objects.ErrDenied):
		return "may-not-list"
	case what == try.Reach || what == try.List && errors.Is(err, objects.ErrNotFound):
		return "address"
	case what == try.Delete:
		return "may-not-delete"
	case (what == try.Write || what == try.Make || what == try.Changes) && errors.Is(err, objects.ErrDenied):
		return "may-not-write"
	}
	return "other"
}

func (d *Desk) Tried(_ context.Context, id string) (objects.StorageTry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.trials[id]
	if t == nil {
		return objects.StorageTry{}, objects.ErrNotFound
	}
	return t.shown(), nil
}

// StopTry answers when what the test wrote is gone again. The making of a storage of ours ends with the storage.
func (d *Desk) StopTry(ctx context.Context, id string) (objects.StorageTry, error) {
	d.mu.Lock()
	t := d.trials[id]
	if t == nil {
		d.mu.Unlock()
		return objects.StorageTry{}, objects.ErrNotFound
	}
	making := false
	if p := d.places[t.Storage]; p != nil {
		making = p.making == t && !p.ready()
	}
	d.mu.Unlock()
	if err := d.quitTrial(ctx, t); err != nil {
		return objects.StorageTry{}, err
	}
	if making {
		if err := d.RemoveStorage(ctx, t.Storage); err != nil && !errors.Is(err, objects.ErrNotFound) {
			return objects.StorageTry{}, err
		}
	}
	return d.Tried(ctx, id)
}

// quitTrial answers when a test ended and took away what it wrote.
func (d *Desk) quitTrial(ctx context.Context, t *trial) error {
	t.stop()
	d.mu.Lock()
	waits := t.storage.Kind == objects.Own && !t.begun
	t.begun = true
	d.mu.Unlock()
	if waits {
		d.ended(t, objects.Can{}, stopped, nil)
	}
	select {
	case <-t.ended:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func named(name string) (string, bool) {
	name = strings.TrimSpace(name)
	return name, name != "" && textcap.Line(name, 60) == name
}

// Add keeps a storage whose test passed, or begins to make one here.
func (d *Desk) Add(ctx context.Context, in objects.StorageAdd) (objects.StorageCard, error) {
	if err := d.ready(ctx); err != nil {
		return objects.StorageCard{}, err
	}
	name, ok := named(in.Name)
	if !ok {
		return objects.StorageCard{}, objects.ErrInvalid
	}
	done, err := d.turns.take(ctx, "places")
	if err != nil {
		return objects.StorageCard{}, err
	}
	defer done()
	s := objects.Storage{Kind: objects.Own, Name: name, AccessKey: own.AccessKey, Secret: objects.NewSecret(secretText())}
	can, state, image := "{}", "making", own.Image
	var t *trial
	switch {
	case in.Try != "":
		d.mu.Lock()
		if t = d.trials[in.Try]; t == nil || t.used || t.Status != passed || t.storage.ID != "" || t.storage.Kind != objects.Outside || d.o.Now().Sub(t.at).Abs() > trialKeeps {
			d.mu.Unlock()
			return objects.StorageCard{}, objects.ErrState
		}
		s = t.storage
		raw, err := json.Marshal(t.Can)
		d.mu.Unlock()
		if err != nil {
			return objects.StorageCard{}, err
		}
		s.Name, can, state, image = name, string(raw), "ready", ""
		if err := d.unused(ctx, s); err != nil {
			return objects.StorageCard{}, err
		}
	case in.Machine != "":
		return objects.StorageCard{}, objects.ErrUnsupported
	case in.Disk != "":
		if err := d.takes(ctx, in.Disk, 0); err != nil {
			return objects.StorageCard{}, err
		}
		s.Disk = in.Disk
	}
	return d.add(ctx, adding{Storage: s, can: can, state: state, image: image, usual: in.Usual, trial: t})
}

// adding is a storage that gets its row.
type adding struct {
	objects.Storage
	can, state, image string
	usual             bool
	// follows is the storage whose place it takes, trial the test it passed.
	follows string
	trial   *trial
}

// add wants the turn of the places.
func (d *Desk) add(ctx context.Context, in adding) (objects.StorageCard, error) {
	s := in.Storage
	s.ID = ids.New(objects.StoragePrefix)
	if err := d.fits(s, in.follows); err != nil {
		return objects.StorageCard{}, err
	}
	at, err := d.o.Secrets.Put(ctx, "", stashed(s.Name+" storage", s.AccessKey, s.Secret))
	if err != nil {
		return objects.StorageCard{}, err
	}
	err = d.o.Store.Tx(ctx, func(q *db.Queries) error {
		err := q.StoragePlaceAdd(ctx, db.StoragePlaceAddParams{
			ID: s.ID, Name: s.Name, Kind: string(s.Kind), State: in.state, Disk: s.Disk, Follows: in.follows, Image: in.image, Provider: s.Provider, Address: s.Address, Region: s.Region,
			AccessKey: s.AccessKey, Secret: at, OnlyBucket: s.Only, Can: in.can, CreatedAt: d.o.Now().Unix(),
		})
		if err != nil || !in.usual {
			return err
		}
		return usual(ctx, q, s.ID)
	})
	if err != nil {
		return objects.StorageCard{}, errors.Join(err, d.o.Secrets.Delete(context.WithoutCancel(ctx), at))
	}
	if err := errors.Join(d.o.Store.Flush(), d.rereadPlace(ctx, s.ID, s.Secret)); err != nil {
		return objects.StorageCard{}, err
	}
	d.mu.Lock()
	if in.trial != nil {
		in.trial.used = true
	}
	if p := d.places[s.ID]; p != nil && !p.ready() {
		d.beginMaking(p)
	}
	d.mu.Unlock()
	d.nudge()
	return d.Card(ctx, s.ID)
}

// unused refuses the one bucket of a storage that an app has through another one, or the backups.
func (d *Desk) unused(ctx context.Context, s objects.Storage) error {
	if s.Only == "" {
		return nil
	}
	if d.o.InBackups != nil && d.o.InBackups(s.Address, s.Only) {
		return objects.ErrInUse
	}
	others, err := d.others(ctx, s)
	if err == nil && others[s.Only] {
		err = objects.ErrInUse
	}
	return err
}

// fits refuses a second storage of one name or one place. One that follows another has its name.
func (d *Desk) fits(s objects.Storage, follows string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.places) >= maxPlaces {
		return objects.ErrInvalid
	}
	for _, p := range d.places {
		if p.ID != follows && strings.EqualFold(p.Name, s.Name) {
			return objects.ErrExists
		}
	}
	if d.twice(s) {
		return objects.ErrExists
	}
	return nil
}

// twice says that another storage opens the same one bucket, or all of them with the same key. It wants mu held.
func (d *Desk) twice(s objects.Storage) bool {
	return s.Kind == objects.Outside && slices.ContainsFunc(d.sharing(s), func(id string) bool {
		p := d.places[id]
		return id != s.ID && p.OnlyBucket == s.Only && (s.Only != "" || p.AccessKey == s.AccessKey)
	})
}

func usual(ctx context.Context, q *db.Queries, id string) error {
	if err := q.StoragePlaceNotUsual(ctx); err != nil {
		return err
	}
	_, err := q.StoragePlaceUsual(ctx, id)
	return err
}

// rereadPlace takes the rows of all storages anew, since a usual one ends another.
func (d *Desk) rereadPlace(ctx context.Context, id string, secret objects.Secret) error {
	rows, err := d.o.Store.Q.StoragePlaces(context.WithoutCancel(ctx))
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, r := range rows {
		p := d.places[r.ID]
		if p == nil {
			p = &place{since: d.o.Now(), state: first(r.State)}
			d.places[r.ID] = p
		}
		p.StoragePlace = r
		if r.ID == id && !secret.Empty() {
			p.secret, p.client = secret, nil
		}
	}
	return nil
}

func (d *Desk) Change(ctx context.Context, id string, in objects.StorageChange) (objects.StorageCard, error) {
	if err := d.ready(ctx); err != nil {
		return objects.StorageCard{}, err
	}
	done, err := d.turns.take(ctx, "places")
	if err != nil {
		return objects.StorageCard{}, err
	}
	defer done()
	was, ok := d.Storage(id)
	if !ok {
		return objects.StorageCard{}, objects.ErrNotFound
	}
	q, secret := d.o.Store.Q, objects.Secret{}
	if in.Name != nil {
		name, ok := named(*in.Name)
		if !ok {
			return objects.StorageCard{}, objects.ErrInvalid
		}
		d.mu.Lock()
		for _, p := range d.places {
			ok = ok && (p.ID == id || p.Follows == id || p.ID == d.places[id].Follows || !strings.EqualFold(p.Name, name))
		}
		d.mu.Unlock()
		if !ok {
			return objects.StorageCard{}, objects.ErrExists
		}
		if _, err := q.StoragePlaceName(ctx, db.StoragePlaceNameParams{Name: name, ID: id}); err != nil {
			return objects.StorageCard{}, err
		}
	}
	if in.Try != "" {
		if secret, err = d.rekey(ctx, was, in.Try); err != nil {
			return objects.StorageCard{}, err
		}
	}
	if in.Usual != nil {
		err := d.o.Store.Tx(ctx, func(q *db.Queries) error {
			if *in.Usual {
				return usual(ctx, q, id)
			}
			d.mu.Lock()
			is := d.places[id].Usual == 1
			d.mu.Unlock()
			if !is {
				return nil
			}
			return q.StoragePlaceNotUsual(ctx)
		})
		if err != nil {
			return objects.StorageCard{}, err
		}
	}
	if err := errors.Join(d.o.Store.Flush(), d.rereadPlace(ctx, id, secret)); err != nil {
		return objects.StorageCard{}, err
	}
	return d.Card(ctx, id)
}

// rekey gives a storage the keys of a test that passed. They have to open every bucket that is in it, and while one is
// in it the address stays.
func (d *Desk) rekey(ctx context.Context, was objects.Storage, id string) (objects.Secret, error) {
	none := objects.Secret{}
	d.mu.Lock()
	t := d.trials[id]
	if t == nil || t.used || t.Status != passed || t.storage.ID != was.ID || t.storage.Kind != objects.Outside || d.o.Now().Sub(t.at).Abs() > trialKeeps {
		d.mu.Unlock()
		return none, objects.ErrState
	}
	s, can := t.storage, t.Can
	reals := []string{}
	for _, b := range d.buckets {
		if b.Storage == was.ID && b.State == "ready" {
			reals = append(reals, b.Bucket)
		}
	}
	at, twice := d.places[was.ID].Secret, s.Address != was.Address && d.twice(s)
	d.mu.Unlock()
	if s.Only != was.Only || len(reals) > 0 && s.Address != was.Address {
		return none, objects.ErrInUse
	}
	if twice {
		return none, objects.ErrExists
	}
	if err := d.unused(ctx, s); err != nil {
		return none, err
	}
	c := d.made(s)
	for _, real := range reals {
		if _, err := isEmpty(ctx, c, real); err != nil {
			return none, err
		}
	}
	raw, err := json.Marshal(can)
	if err != nil {
		return none, err
	}
	now, err := d.o.Secrets.Put(ctx, "", stashed(was.Name+" storage", s.AccessKey, s.Secret))
	if err != nil {
		return none, err
	}
	err = d.o.Store.Tx(ctx, func(q *db.Queries) error {
		_, err := q.StoragePlaceKeys(ctx, db.StoragePlaceKeysParams{Address: s.Address, Region: s.Region, AccessKey: s.AccessKey, Secret: now, Can: string(raw), ID: was.ID})
		return err
	})
	if err != nil {
		return none, errors.Join(err, d.o.Secrets.Delete(context.WithoutCancel(ctx), now))
	}
	d.mu.Lock()
	t.used = true
	if p := d.places[was.ID]; p != nil {
		p.asked = time.Time{}
	}
	d.mu.Unlock()
	d.saw(was.ID, objects.Works)
	d.nudge()
	if err := d.o.Secrets.Delete(ctx, at); err != nil {
		d.o.Log.Warn("the old key of a storage stayed in the Stash", "err", err)
	}
	return s.Secret, nil
}

// RemoveStorage forgets an outside storage, and deletes one of ours with everything in it. Neither goes while a bucket or
// old files are in it.
func (d *Desk) RemoveStorage(ctx context.Context, id string) error {
	if err := d.ready(ctx); err != nil {
		return err
	}
	done, err := d.turns.take(ctx, "places")
	if err != nil {
		return err
	}
	defer done()
	moves, err := d.o.Store.Q.StorageMoves(ctx)
	if err != nil {
		return err
	}
	d.mu.Lock()
	p := d.places[id]
	if p == nil {
		d.mu.Unlock()
		return objects.ErrNotFound
	}
	inUse := slices.ContainsFunc(moves, func(m db.StorageMove) bool { return m.FromStorage == id || m.ToStorage == id })
	for _, b := range d.buckets {
		inUse = inUse || b.Storage == id
	}
	if inUse {
		d.mu.Unlock()
		return objects.ErrInUse
	}
	p.leaving = true
	making, row, quit := p.making, p.StoragePlace, p.quit
	d.mu.Unlock()
	stay := func(err error) error {
		d.mu.Lock()
		defer d.mu.Unlock()
		p.leaving = false
		return err
	}
	if quit != nil {
		quit()
	}
	if making != nil {
		if err := d.quitTrial(ctx, making); err != nil {
			return stay(err)
		}
	}
	idle, err := d.turns.take(ctx, "care "+id)
	if err != nil {
		return stay(err)
	}
	defer idle()
	if row.Kind == string(objects.Own) {
		if err := d.erase(ctx, row); err != nil {
			return stay(err)
		}
	}
	n, err := d.o.Store.Q.StoragePlaceDelete(ctx, id)
	if err == nil && n == 0 {
		err = objects.ErrInUse
	}
	if err != nil {
		return stay(err)
	}
	if err := d.o.Store.Flush(); err != nil {
		return stay(err)
	}
	d.mu.Lock()
	delete(d.places, id)
	d.mu.Unlock()
	return d.o.Secrets.Delete(ctx, row.Secret)
}

func (d *Desk) erase(ctx context.Context, row db.StoragePlace) error {
	rt, err := d.o.Runtimes.Apps(ctx, row.Machine)
	if err != nil {
		return errors.Join(objects.ErrAway, err)
	}
	app := own.App(row.ID)
	away := func(err error) error {
		if diskGone(err) {
			return errors.Join(objects.ErrDiskAway, err)
		}
		return errors.Join(objects.ErrAway, err)
	}
	if err := rt.Stop(ctx, app, row.Placement); err != nil && !errors.Is(err, run.ErrNotFound) {
		return away(err)
	}
	err = rt.Remove(ctx, app, row.Placement, true)
	if errors.Is(err, run.ErrAway) {
		// Of a disk the owner took off the list nothing can be deleted any more.
		if _, known := d.o.Store.Q.DiskGet(ctx, row.Disk); errors.Is(known, errNoRows) {
			err = rt.Remove(ctx, app, row.Placement, false)
		}
	}
	if err != nil && !errors.Is(err, run.ErrNotFound) {
		return away(err)
	}
	return nil
}

func ownCode(ctx context.Context, step string, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(ctx.Err(), context.Canceled):
		return stopped
	case diskGone(err):
		return string(objects.DiskAway)
	case errors.Is(err, run.ErrDisk), errors.Is(err, objects.ErrFull):
		return "disk"
	case step == "pull", errors.Is(err, devices.ErrDownload), errors.Is(err, run.ErrRegistry), errors.Is(err, run.ErrRegistryLimit):
		return "download"
	case step == "start", errors.Is(err, objects.ErrAway):
		return "no-start"
	}
	return "other"
}
