package copies

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	// keyName is on the keys that open the area for one run.
	keyName  = "popcan-run"
	areaName = "phone-bring"
	// tidyWait is for what has to be put right after a run, also when the caller has left.
	tidyWait = 5 * time.Minute
)

// Machine is the one the phone is on.
type Machine interface {
	Address() netip.Addr
	Save(ctx context.Context, id, snap string, b wire.Backup, said func(devices.Fetched)) (wire.Saved, error)
	Bring(ctx context.Context, id, snap string, b wire.Backup, said func(devices.Fetched)) error
}

var _ Machine = (*remote.Provider)(nil)

// Engine is another engine for all but the volumes on the machine of the phone.
type Engine struct {
	engine.Engine
	Door *Door
	// Phone is the machine the phone is on, or an error while it is this one.
	Phone func(ctx context.Context) (Machine, error)
	// Scratch is a folder of its own for backups that lie in a place elsewhere, while they are put back.
	Scratch string
	Now     func() time.Time
}

func elsewhere(err error) error { return errors.Join(engine.ErrElsewhere, err) }

// there is what an error of the other machine means here. What it says about the area is only its word.
func there(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("%w: %w", engine.ErrInterrupted, context.Cause(ctx))
	case errors.Is(err, engine.ErrNoSpace), errors.Is(err, devices.ErrDiskFull):
		return elsewhere(engine.ErrNoSpace)
	case errors.Is(err, engine.ErrDamaged):
		return elsewhere(engine.ErrDamaged)
	case errors.Is(err, engine.ErrSource):
		return elsewhere(engine.ErrSource)
	case errors.Is(err, wire.ErrAway), errors.Is(err, wire.ErrUnknown), errors.Is(err, engine.ErrInterrupted), errors.Is(err, engine.ErrPlaceGone):
		return elsewhere(engine.ErrInterrupted)
	}
	return elsewhere(engine.ErrFailed)
}

func (e *Engine) machine(ctx context.Context, v remote.Volume) (Machine, error) {
	m, err := e.Phone(ctx)
	if err != nil || m.Address() != v.Machine {
		return nil, elsewhere(engine.ErrInterrupted)
	}
	return m, nil
}

// open gives the area a key of its own for one run and lets the machine in. close takes both back.
func (e *Engine) open(ctx context.Context, a engine.Area, m Machine, write bool) (b wire.Backup, r *Run, closed func(), err error) {
	keys, err := e.Keys(ctx, a)
	if err != nil {
		return b, nil, nil, err
	}
	for _, k := range keys {
		if k.Name == keyName && !k.Current {
			// It opens nothing without a run, so one that has to stay for a reader of the area is no reason to stop.
			if err := e.RemoveKey(ctx, a, k.ID); err != nil && !errors.Is(err, engine.ErrLocked) {
				return b, nil, nil, err
			}
		}
	}
	password := engine.NewSecret(rand.Text() + rand.Text())
	hint, err := e.AddKey(ctx, a, password, keyName)
	if err != nil {
		return b, nil, nil, err
	}
	drop := func() {
		ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), tidyWait)
		defer stop()
		// One that stays is removed before the next run.
		_ = e.RemoveKey(ctx, a, hint)
	}
	if r, err = e.Door.Open(m.Address(), a.Reach.Folder, write); err != nil {
		drop()
		return b, nil, nil, errors.Join(engine.ErrRefused, err)
	}
	return wire.Backup{Run: r.ID(), Password: password.Open(), Hint: hint}, r, func() { r.Close(); drop() }, nil
}

func progress(said func(engine.Progress)) func(devices.Fetched) {
	return func(f devices.Fetched) {
		if said != nil {
			said(engine.Progress{Bytes: f.Bytes, TotalBytes: f.Total})
		}
	}
}

func (e *Engine) Backup(ctx context.Context, a engine.Area, src engine.Source, tags []string, said func(engine.Progress)) (engine.Snapshot, error) {
	v, ok := remote.ParseVolume(src.Volume)
	if !ok {
		return e.Engine.Backup(ctx, a, src, tags, said)
	}
	if err := errors.Join(a.Check(), src.Check(), engine.CheckTags(tags)); err != nil {
		return engine.Snapshot{}, err
	}
	if a.Reach.Folder == "" {
		return engine.Snapshot{}, engine.ErrInvalid
	}
	m, err := e.machine(ctx, v)
	if err != nil {
		return engine.Snapshot{}, err
	}
	b, run, closed, err := e.open(ctx, a, m, true)
	if err != nil {
		return engine.Snapshot{}, err
	}
	b.Tags, b.At = tags, e.Now().UTC().Truncate(time.Second)
	saved, err := m.Save(ctx, v.ID, v.Copy, b, progress(said))
	closed()
	left := run.left()
	if err = there(ctx, err); err != nil && left.full {
		err = engine.ErrNoSpace
	}
	if err == nil && saved.Files == 0 {
		err = elsewhere(engine.ErrSource)
	}
	var got engine.Snapshot
	if err == nil {
		got, err = e.find(ctx, a, left.snapshot, b)
	}
	if err != nil {
		if undone := run.undo(); undone != nil {
			run.door.log.Warn("a backup of the phone that failed is still in the area", "err", undone)
		}
		return engine.Snapshot{}, err
	}
	got.Files, got.Size, got.Added, got.Unread = saved.Files, saved.Size, left.added, saved.Unread
	if got.Unread > 0 {
		return got, engine.ErrPartly
	}
	return got, nil
}

// find looks for itself whether the snapshot the machine left is the one that was ordered.
func (e *Engine) find(ctx context.Context, a engine.Area, id string, b wire.Backup) (engine.Snapshot, error) {
	all, err := e.List(ctx, a)
	if err != nil {
		return engine.Snapshot{}, err
	}
	for _, s := range all {
		if s.ID == id && s.At.Equal(b.At) && slices.Equal(s.Tags, b.Tags) {
			return s, nil
		}
	}
	return engine.Snapshot{}, elsewhere(engine.ErrFailed)
}

func (e *Engine) Restore(ctx context.Context, a engine.Area, snapshot, folder string, to engine.Target, said func(engine.Progress)) error {
	v, ok := remote.ParseVolume(to.Volume)
	if !ok {
		return e.Engine.Restore(ctx, a, snapshot, folder, to, said)
	}
	if err := errors.Join(a.Check(), to.Check(), engine.CheckIDs(snapshot)); err != nil {
		return err
	}
	if folder != "" {
		return engine.ErrInvalid
	}
	m, err := e.machine(ctx, v)
	if err != nil {
		return err
	}
	if a.Reach.Folder == "" {
		defer func() { _ = os.RemoveAll(e.Scratch) }()
		if a, snapshot, err = e.fetch(ctx, a, snapshot); err != nil {
			return err
		}
	} else if _, err := os.Stat(a.Reach.Folder); errors.Is(err, fs.ErrNotExist) {
		return engine.ErrNoArea
	}
	b, _, closed, err := e.open(ctx, a, m, false)
	if err != nil {
		return err
	}
	defer closed()
	b.Snapshot = snapshot
	return there(ctx, m.Bring(ctx, v.ID, v.Copy, b, progress(said)))
}

// fetch brings one snapshot of a place elsewhere here: the keys of that place are not for the other machine.
func (e *Engine) fetch(ctx context.Context, from engine.Area, snapshot string) (engine.Area, string, error) {
	if err := os.RemoveAll(e.Scratch); err != nil {
		return engine.Area{}, "", engine.ErrFailed
	}
	to := engine.Area{Name: areaName, Key: engine.NewSecret(rand.Text() + rand.Text()), Reach: engine.Reach{Folder: e.Scratch}}
	err := e.Init(ctx, to, &from)
	if err == nil {
		err = e.Copy(ctx, from, to, []string{snapshot})
	}
	if err != nil {
		return engine.Area{}, "", err
	}
	all, err := e.List(ctx, to)
	if err == nil && len(all) != 1 {
		err = engine.ErrNotFound
	}
	if err != nil {
		return engine.Area{}, "", err
	}
	return to, all[0].ID, nil
}
