package runtest

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

var _ run.Seats = (*Fake)(nil)

// Disk gives the machine a further disk, or changes what is free there. Without it there is only the main one.
func (f *Fake) Disk(seat string, free, all int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disks[seat] = &run.Room{Seat: seat, Free: free, All: all, Ready: true}
}

// Unplug takes a disk away with everything on it: its apps end at once. Plug brings it back, and those that ran go on.
func (f *Fake) Unplug(seat string) { f.plug(seat, false) }

func (f *Fake) Plug(seat string) { f.plug(seat, true) }

// Emptied is a disk that came back without the files of an app, as after somebody had it in another computer.
func (f *Fake) Emptied(app string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.apps[app]
	a.emptied, a.resumes = true, a.resumes || a.state == run.Healthy
	a.state = run.Stopped
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	delete(f.folders.text, app)
}

func (f *Fake) plug(seat string, in bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := f.disks[seat]
	if d == nil || d.Ready == in {
		return
	}
	d.Ready = in
	for name, a := range f.apps {
		if f.seats[name] != seat {
			continue
		}
		switch {
		case in && a.resumes && !a.emptied:
			a.state, a.since, a.resumes = run.Healthy, f.now(), false
		case !in && a.state == run.Healthy:
			a.state, a.since, a.resumes, a.until = run.Stopped, f.now(), a.until.IsZero(), time.Time{}
		}
	}
}

func (f *Fake) Rooms(ctx context.Context) ([]run.Room, error) {
	leave, err := f.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	out := []run.Room{{Free: 1 << 40, All: 1 << 41, Ready: true}}
	for _, seat := range slices.Sorted(maps.Keys(f.disks)) {
		d := *f.disks[seat]
		if !d.Ready {
			d.Free = -1
		}
		out = append(out, d)
	}
	return out, nil
}

func (f *Fake) ready(seat string) error {
	if d := f.disks[seat]; seat != "" && (d == nil || !d.Ready) {
		return run.ErrAway
	}
	return nil
}
