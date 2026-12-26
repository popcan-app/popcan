package podman

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// engineVolume is one of the engine. It is nameless when an image declares a place for it that nobody mounts anything on.
type engineVolume struct {
	Name      string
	Anonymous bool
	CreatedAt time.Time
}

func (r *Runtime) volumes(ctx context.Context, filters map[string][]string) ([]engineVolume, error) {
	var all []engineVolume
	err := r.e.Do(ctx, http.MethodGet, "/libpod/volumes/json", engine.Filters(filters), nil, &all)
	return all, r.mapErr("volumes", err)
}

// dropVolumes removes no volume a container has.
func (r *Runtime) dropVolumes(ctx context.Context, names []string) error {
	for _, n := range names {
		err := r.e.Do(ctx, http.MethodDelete, "/libpod/volumes/"+url.PathEscape(n), nil, nil, nil)
		if err != nil && !errors.Is(err, engine.ErrMissing) && !errors.Is(err, engine.ErrConflict) {
			return r.mapErr("volume", err)
		}
	}
	return nil
}

// bare says that there is nothing at all in a volume, not even an empty folder. Its status is
// sent before the files are read, so an answer without any text may be a failure: only the end of an archive counts.
func (r *Runtime) bare(ctx context.Context, name string) bool {
	res, err := r.e.Request(ctx, http.MethodGet, "/libpod/volumes/"+url.PathEscape(name)+"/export", nil, nil, "")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var end [1024]byte
	_, err = io.ReadFull(res.Body, end[:])
	return err == nil && end == [1024]byte{}
}

// dropService removes a container of an app. What its image keeps in a nameless volume may be the owner's data, so one with
// anything in it stays, written down for the day the app is removed with its data.
func (r *Runtime) dropService(ctx context.Context, app, service, name string) error {
	had, err := r.volumesOf(ctx, service, name)
	if errors.Is(err, engine.ErrMissing) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(had) > 0 {
		if err := r.put(app, func(x *record) {
			for _, v := range had {
				x.Volumes = with(x.Volumes, v, true)
			}
		}); err != nil {
			return err
		}
	}
	if err := r.dropWith(ctx, name, false); err != nil {
		return err
	}
	return r.dropLeft(ctx, app, slices.DeleteFunc(had, func(v string) bool { return !r.bare(ctx, nameOf(v)) }))
}

// volumesOf are the volumes of a container of a service, in the words of record.Volumes.
func (r *Runtime) volumesOf(ctx context.Context, service, name string) ([]string, error) {
	var c struct {
		Mounts []struct{ Type, Name, Destination string }
	}
	if err := r.e.Do(ctx, http.MethodGet, at(name, "json"), nil, nil, &c); err != nil {
		if errors.Is(err, engine.ErrMissing) {
			return nil, err
		}
		return nil, r.mapErr("volumes of "+name, err)
	}
	var had []string
	for _, m := range c.Mounts {
		if m.Type == "volume" && m.Name != "" {
			had = append(had, m.Name+"="+spec.KeptName(service, path.Clean(m.Destination)))
		}
	}
	return had, nil
}

func nameOf(left string) string {
	name, _, _ := strings.Cut(left, "=")
	return name
}

// dropLeft removes volumes that are written down with the app.
func (r *Runtime) dropLeft(ctx context.Context, app string, gone []string) error {
	if len(gone) == 0 {
		return nil
	}
	names := make([]string, len(gone))
	for i, v := range gone {
		names[i] = nameOf(v)
	}
	if err := r.dropVolumes(ctx, names); err != nil {
		return err
	}
	return r.put(app, func(x *record) {
		for _, v := range gone {
			x.Volumes = with(x.Volumes, v, false)
		}
	})
}

// sweepVolumes removes the nameless volumes that no container has and that hold nothing. Earlier helpers of ours left such
// ones, and the engine does not say whose a volume was. One with anything in it may be data of an app and stays.
func (r *Runtime) sweepVolumes(ctx context.Context) error {
	all, err := r.volumes(ctx, map[string][]string{"dangling": {"true"}})
	if err != nil {
		return err
	}
	gone, left := []string{}, 0
	for _, v := range all {
		// One that was made just now may be waiting for its container.
		if !v.Anonymous || v.CreatedAt.IsZero() || r.c.Now().Sub(v.CreatedAt) < helperTime {
			continue
		}
		if r.bare(ctx, v.Name) {
			gone = append(gone, v.Name)
		} else {
			left++
		}
	}
	if err := r.dropVolumes(ctx, gone); err != nil {
		return err
	}
	if len(gone)+left > 0 {
		r.log.Info("empty volumes of the engine for server apps were removed", "removed", len(gone), "kept with data", left)
	}
	return nil
}

// watchLocks looks after the locks of the engine: each container and each volume has one, and without a free one nothing
// starts any more. It answers when the empty volumes were removed last.
func (r *Runtime) watchLocks(ctx context.Context, swept time.Time) time.Time {
	sweep := func() {
		swept = r.c.Now()
		if err := r.sweepVolumes(ctx); err != nil && ctx.Err() == nil {
			r.log.Warn("the empty volumes of the engine for server apps were not removed", "err", err)
			swept = time.Time{}
		}
	}
	if swept.IsZero() {
		sweep()
	}
	free, few, ok := r.locks(ctx)
	if ok && few && r.c.Now().Sub(swept) >= sweepEvery {
		sweep()
		free, few, ok = r.locks(ctx)
	}
	if !ok {
		return swept
	}
	r.mu.Lock()
	was := r.tight
	r.tight = few || was && free < manyLocks*5/4
	r.mu.Unlock()
	if few && !was {
		app := r.hoarder()
		r.log.Warn("the engine for server apps has few locks left", "free", free, "app with most volumes", app)
		r.c.Said(Event{Code: LocksLow, App: app})
	}
	return swept
}

// manyLocks is a quarter of what host/ gives the engine. The rest was used up by then, so days or weeks are left.
const manyLocks = 512

func (r *Runtime) locks(ctx context.Context) (free int, few, ok bool) {
	var info struct {
		Host struct {
			FreeLocks *int `json:"freeLocks"`
		} `json:"host"`
	}
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/info", nil, nil, &info); err != nil || info.Host.FreeLocks == nil {
		return 0, false, false
	}
	free = *info.Host.FreeLocks
	return free, free < manyLocks, true
}

// hoarder is the app that left the most nameless volumes behind.
func (r *Runtime) hoarder() (app string) {
	records, most := r.records(), 0
	for _, name := range slices.Sorted(maps.Keys(records)) {
		if n := len(strings.Fields(records[name].Volumes)); n > most {
			app, most = name, n
		}
	}
	return app
}
