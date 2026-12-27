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
	"sync"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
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
}

type shelf struct {
	mu    sync.Mutex
	saved map[string]string
}

var (
	_ run.Copies  = (*Fake)(nil)
	_ run.Carries = (*Fake)(nil)
	_ run.Shares  = (*Fake)(nil)
)

func newFolders() *folders {
	return &folders{text: map[string]string{}, beside: map[string]string{}, swapped: map[string]bool{}, sides: map[string]run.Carry{}, shelf: &shelf{saved: map[string]string{}}}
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
	_, err = f.find(app, placement)
	return err
}

func (f *Fake) Save(ctx context.Context, app string, placement int64, _ run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	if err := f.known(ctx, app, placement); err != nil {
		return run.Saved{}, err
	}
	at := app
	if _, ok := spec.SharedIn(app); ok {
		at = SharedText(".")
	}
	text, s := f.Text(at), f.folders.shelf
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := sha256.Sum256([]byte(app + text + strconv.Itoa(len(s.saved))))
	id := hex.EncodeToString(sum[:])
	s.saved[id] = text
	if said != nil {
		said(devices.Fetched{Bytes: int64(len(text)), Total: int64(len(text))})
	}
	return run.Saved{Snapshot: id, Files: 1, Size: int64(len(text))}, nil
}

func (f *Fake) Bring(ctx context.Context, app string, placement int64, job string, v run.Vault, said func(devices.Fetched)) error {
	if err := f.known(ctx, app, placement); err != nil {
		return err
	}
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
	x, k := f.folders, app+" "+job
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
	f.folders.mu.Lock()
	defer f.folders.mu.Unlock()
	delete(f.folders.beside, app+" "+job)
	delete(f.folders.swapped, app+" "+job)
	return nil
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
