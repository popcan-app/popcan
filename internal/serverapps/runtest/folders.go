package runtest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	fold "github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// folders are what Copies and Carries of the fake work on: the data of an app is one text.
type folders struct {
	mu      sync.Mutex
	text    map[string]string
	beside  map[string]string
	swapped map[string]bool
	sides   map[string]run.Carry
	dropped []string
	shelf   *shelf
	handed  map[string]map[string]string
	took    map[string]bool
}

type shelf struct {
	mu    sync.Mutex
	saved map[string]string
}

var (
	_ run.Copies  = (*Fake)(nil)
	_ run.Carries = (*Fake)(nil)
	_ run.Shares  = (*Fake)(nil)
	_ run.Hands   = (*Fake)(nil)
	_ run.Buckets = (*Fake)(nil)
)

func newFolders() *folders {
	return &folders{text: map[string]string{}, beside: map[string]string{}, swapped: map[string]bool{}, sides: map[string]run.Carry{}, shelf: &shelf{saved: map[string]string{}}, handed: map[string]map[string]string{}, took: map[string]bool{}}
}

// Write sets the data of an app, Text reads it.
func (f *Fake) Write(app, text string) {
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	f.folders.text[app] = text
}

func (f *Fake) Text(app string) string {
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	return f.folders.text[app]
}

// Beside are the jobs that left folders beside those of an app, Sides the containers of copies between machines.
func (f *Fake) Beside() []string {
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	out := []string{}
	for k := range f.folders.beside {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Dropped are the shared folders that were deleted.
func (f *Fake) Dropped() []string {
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	return slices.Clone(f.folders.dropped)
}

func (f *Fake) Sides() map[string]run.Carry {
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	return maps.Clone(f.folders.sides)
}

// ShareBackups gives two machines the same backups.
func (f *Fake) ShareBackups(with *Fake) { f.folders.shelf = with.folders.shelf }

func (f *Fake) known(ctx context.Context, app string, placement int64) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	if _, ok := spec.SharedIn(app); ok {
		return nil
	}
	if _, err = f.find(app, placement); err != nil {
		return err
	}
	return f.ready(f.seats[app])
}

func (f *Fake) Save(ctx context.Context, app string, placement int64, _ run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	if err := f.known(ctx, app, placement); err != nil {
		return run.Saved{}, err
	}
	at := app
	if _, ok := spec.SharedIn(app); ok {
		at = SharedText(".")
	}
	return f.keep(app, f.Text(at), said), nil
}

func (f *Fake) keep(app, text string, said func(devices.Fetched)) run.Saved {
	s := f.folders.shelf
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := sha256.Sum256([]byte(app + text + strconv.Itoa(len(s.saved))))
	id := hex.EncodeToString(sum[:])
	s.saved[id] = text
	if said != nil {
		said(devices.Fetched{Bytes: int64(len(text)), Total: int64(len(text))})
	}
	return run.Saved{Snapshot: id, Files: 1, Size: int64(len(text))}
}

func (f *Fake) Bring(ctx context.Context, app string, placement int64, job string, v run.Vault, said func(devices.Fetched)) error {
	if err := f.known(ctx, app, placement); err != nil {
		return err
	}
	return f.lay(app, job, v, said)
}

func (f *Fake) lay(app, job string, v run.Vault, said func(devices.Fetched)) error {
	s := f.folders.shelf
	s.mu.Lock()
	text, ok := s.saved[v.Snapshot]
	s.mu.Unlock()
	if !ok {
		return run.ErrNotFound
	}
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	if f.folders.swapped[app+" "+job] {
		return run.ErrState
	}
	f.folders.beside[app+" "+job] = text
	if said != nil {
		said(devices.Fetched{Bytes: int64(len(text)), Total: int64(len(text))})
	}
	return nil
}

func (f *Fake) Swap(ctx context.Context, app string, placement int64, job string, back bool) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	a, err := f.find(app, placement)
	if err != nil {
		return err
	}
	if a.state == run.Healthy {
		return run.ErrState
	}
	if err := f.ready(f.seats[app]); err != nil {
		return err
	}
	return f.folders.swap(app, job, back)
}

func (x *folders) swap(app, job string, back bool) error {
	k := app + " " + job
	x.mu.Lock()
	defer x.mu.Unlock()
	other, ok := x.beside[k]
	if !ok {
		return run.ErrNotFound
	}
	if x.swapped[k] == !back {
		return nil
	}
	x.text[app], x.beside[k], x.swapped[k] = other, x.text[app], !back
	return nil
}

func (f *Fake) DropBeside(ctx context.Context, app string, placement int64, job string) error {
	if err := f.known(ctx, app, placement); err != nil {
		return err
	}
	f.folders.drop(app, job)
	return nil
}

func (x *folders) drop(app, job string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.beside, app+" "+job)
	delete(x.swapped, app+" "+job)
}

// Settle keeps what the shared folders hold, by the folder it came into: "." for where it was.
func (f *Fake) Settle(ctx context.Context, name, job string, to run.Settling) error {
	if err := f.known(ctx, name, 1); err != nil {
		return err
	}
	x := f.folders
	x.mu.Lock()
	defer x.mu.Unlock()
	text, ok := x.beside[name+" "+job]
	if !ok {
		return run.ErrNotFound
	}
	if at := SharedText(to.Into); to.Over || x.text[at] == "" {
		x.text[at] = text
	}
	return nil
}

// SharedText is the name for Write and Text of what lies in a shared folder, "." for all of them.
func SharedText(folder string) string {
	if folder == "." {
		return spec.SharedOf("")
	}
	return spec.SharedOf("") + folder
}

// StartCarry only remembers the side. What it answers opens nothing.
func (f *Fake) StartCarry(ctx context.Context, app string, placement int64, c run.Carry) (run.Dial, error) {
	leave, err := f.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	if placement < f.last[app] {
		return nil, run.ErrPlacement
	}
	if err := f.ready(f.seats[app]); err != nil {
		return nil, err
	}
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	f.folders.sides[app+" "+carry.PartOf(c.Job, c.Part)] = c
	return func(context.Context) (net.Conn, error) { return nil, errors.Join(run.ErrUnavailable, io.EOF) }, nil
}

func (f *Fake) EndCarry(ctx context.Context, app string, _ int64, c run.Carry) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	delete(f.folders.sides, app+" "+carry.PartOf(c.Job, c.Part))
	f.folders.dropped = append(f.folders.dropped, c.Drop...)
	return nil
}

// Handing are the files that were put into the folder of an app for new ones, by name. Takes says whether the app takes
// them away.
func (f *Fake) Handing(app string) map[string]string {
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	return maps.Clone(f.folders.handed[app])
}

func (f *Fake) Takes(app string, takes bool) {
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	f.folders.took[app] = takes
}

func (f *Fake) Hand(ctx context.Context, app string, placement int64, name string, _ int64, body io.Reader) (string, error) {
	if err := f.known(ctx, app, placement); err != nil {
		return "", err
	}
	b, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	if f.folders.handed[app] == nil {
		f.folders.handed[app] = map[string]string{}
	}
	name = fold.HandName(name)
	for as, i := name, 1; ; as, i = strconv.Itoa(i)+" "+name, i+1 {
		if _, there := f.folders.handed[app][as]; !there {
			f.folders.handed[app][as] = string(b)
			return as, nil
		}
	}
}

func (f *Fake) Handed(ctx context.Context, app string, placement int64, _ string, _ time.Duration) (bool, error) {
	if err := f.known(ctx, app, placement); err != nil {
		return false, err
	}
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	return f.folders.took[app], nil
}

// The files of a bucket are one text too, by the name of the bucket in the backups.

func (f *Fake) holds(ctx context.Context, b run.BucketAt) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	if _, err = f.find(b.App, b.Placement); err != nil {
		return err
	}
	return f.ready(f.seats[b.App])
}

func (f *Fake) SaveBucket(ctx context.Context, b run.BucketAt, _ run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	if err := f.holds(ctx, b); err != nil {
		return run.Saved{}, err
	}
	return f.keep(b.Name, f.Text(b.Name), said), nil
}

func (f *Fake) BringBucket(ctx context.Context, b run.BucketAt, job string, v run.Vault, said func(devices.Fetched)) error {
	if err := f.holds(ctx, b); err != nil {
		return err
	}
	return f.lay(b.Name, job, v, said)
}

func (f *Fake) SwapBucket(ctx context.Context, b run.BucketAt, job string, back bool) error {
	if err := f.holds(ctx, b); err != nil {
		return err
	}
	return f.folders.swap(b.Name, job, back)
}

func (f *Fake) DropBucket(ctx context.Context, b run.BucketAt, job string) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	for _, k := range f.Beside() {
		if app, of, _ := strings.Cut(k, " "); app == b.Name && (job == "" || of == job) {
			f.folders.drop(app, of)
		}
	}
	return nil
}
