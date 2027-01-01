package podman

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

const (
	// seatFloor and seatEmpty are diskFloor and diskEmpty of a further disk, whose file system also needs room to delete.
	seatFloor = 10 << 30
	seatEmpty = 5 << 30
)

// ground is a disk with folders of the apps: the main one without a seat, or a further one that was ready a moment ago.
type ground struct {
	seat string
	// dir has the folders data and shared, device is what the kernel has to have mounted there.
	dir, device string
	disk        Disk
}

func (g ground) data(name string) string { return g.dir + "/data/" + name }

// level is how full a disk was at the last look.
type level struct {
	low, empty bool
	free       int64
}

var _ run.Seats = (*Runtime)(nil)

func (r *Runtime) main() ground { return ground{dir: r.c.Folders} }

// ground is asked right before anything is made, read or written on a disk. A disk that is not ready has none.
func (r *Runtime) ground(seat string) (ground, error) {
	if seat == "" {
		return r.main(), nil
	}
	if r.c.Disks == nil {
		return ground{}, errors.ErrUnsupported
	}
	for _, d := range r.c.Disks() {
		if d.ID == seat && d.Ready {
			return ground{seat: seat, dir: d.Folder + "/apps", device: d.Device, disk: d}, nil
		}
	}
	return ground{}, run.ErrAway
}

// groundOf is the disk of an app.
func (r *Runtime) groundOf(app string) (ground, error) { return r.ground(r.record(app).Seat) }

// unlessAway says ErrAway instead of whatever failed because the disk went meanwhile.
func (r *Runtime) unlessAway(seat string, err error) error {
	if err == nil || seat == "" {
		return err
	}
	if _, gone := r.ground(seat); errors.Is(gone, run.ErrAway) {
		return run.ErrAway
	}
	return err
}

// grounds are the main disk and every further one that is ready.
func (r *Runtime) grounds() []ground {
	out := []ground{r.main()}
	if r.c.Disks == nil {
		return out
	}
	for _, d := range r.c.Disks() {
		if d.Ready && d.ID != "" {
			out = append(out, ground{seat: d.ID, dir: d.Folder + "/apps", device: d.Device, disk: d})
		}
	}
	return out
}

// gone are the apps whose disk is not ready.
func (r *Runtime) gone(records map[string]record) map[string]bool {
	out := map[string]bool{}
	var ready []string
	for name, x := range records {
		if x.Seat == "" {
			continue
		}
		if ready == nil {
			ready = []string{""}
			for _, g := range r.grounds() {
				ready = append(ready, g.seat)
			}
		}
		if !slices.Contains(ready, x.Seat) {
			out[name] = true
		}
	}
	return out
}

func without(records map[string]record, gone map[string]bool) map[string]record {
	if len(gone) == 0 {
		return records
	}
	out := maps.Clone(records)
	maps.DeleteFunc(out, func(name string, _ record) bool { return gone[name] })
	return out
}

// stirred says that something is known of an app from before its disk went.
func (r *Runtime) stirred(name string) bool {
	a := r.live(name)
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(a.services) > 0 || !a.turned.IsZero() || !a.later.IsZero() || a.fault != nil
}

// rest forgets what was seen of an app, so that it begins anew when its disk is back and no end counts that the disk caused.
func (r *Runtime) rest(a *app) {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(a.services)
	a.turned, a.later, a.fault = time.Time{}, time.Time{}, nil
}

// free is what is left on a disk and how large it is.
func (r *Runtime) free(ctx context.Context, g ground) (free, all int64, ok bool) {
	if g.seat == "" {
		return r.disk(ctx)
	}
	all, free, ok = space(g.disk.Folder)
	if g.disk.Size > 0 {
		all = g.disk.Size
	}
	// The file system counts room as free that only the contents of files can take. Root knows better, but asks less often.
	if g.disk.Free >= 0 {
		free = min(free, g.disk.Free)
	}
	return free, all, ok
}

func levelOf(seat string, free, all int64) level {
	if seat == "" {
		return level{free < min(all/10, diskFloor), free < diskEmpty, free}
	}
	return level{free < seatFloor, free < seatEmpty, free}
}

// fits is ErrDisk when a disk would have too little left after something of this size.
func (r *Runtime) fits(ctx context.Context, g ground, size int64) error {
	free, all, ok := r.free(ctx, g)
	if r.full(g.seat) || ok && levelOf(g.seat, free-size, all).low {
		return run.ErrDisk
	}
	return nil
}

// tooFull looks once more before something is refused: whoever made room presses Start at once.
func (r *Runtime) tooFull(ctx context.Context, g ground) bool {
	if !r.almostFull(g.seat) {
		return false
	}
	free, all, ok := r.free(ctx, g)
	return !ok || levelOf(g.seat, free, all).empty
}

func (r *Runtime) Rooms(ctx context.Context) ([]run.Room, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	room := func(g ground) (run.Room, bool) {
		free, all, ok := r.free(ctx, g)
		l := levelOf(g.seat, free, all)
		return run.Room{Seat: g.seat, Free: free, All: all, Low: l.low, Full: l.empty, Ready: true}, ok
	}
	first, ok := room(r.main())
	if !ok {
		return nil, run.ErrUnavailable
	}
	out := []run.Room{first}
	if r.c.Disks == nil {
		return out, nil
	}
	for _, d := range r.c.Disks() {
		one := run.Room{Seat: d.ID, Free: -1, All: d.Size}
		if d.Ready {
			if x, ok := room(ground{seat: d.ID, dir: d.Folder + "/apps", device: d.Device, disk: d}); ok {
				one = x
			}
		}
		out = append(out, one)
	}
	return out, nil
}

// on is what each app takes on one disk. The containers of all of them lie on the main one.
func (r *Runtime) on(seat string, sizes, layers map[string]int64) map[string]int64 {
	if sizes == nil {
		return nil
	}
	records, out := r.records(), map[string]int64{}
	for name, size := range sizes {
		switch at := records[name].Seat; {
		case at == seat && seat == "":
			out[name] = size
		case at == seat:
			out[name] = size - layers[name]
		case seat == "":
			out[name] = layers[name]
		}
	}
	return out
}
