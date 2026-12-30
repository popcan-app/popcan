// Package serverappstest has fakes of what the service of server apps stands on.
package serverappstest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"sync"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Runtimes has one runtime for each machine. A machine without one is away, and one with nil is lost.
type Runtimes map[string]run.Runtime

func (r Runtimes) Apps(_ context.Context, machine string) (run.Runtime, error) {
	rt, known := r[machine]
	if rt != nil {
		return rt, nil
	}
	if known {
		return nil, serverapps.ErrLost
	}
	return nil, serverapps.ErrUnavailable
}

// Digests answers a digest made of the name, until Move gives the tag another image.
type Digests struct {
	mu    sync.Mutex
	moved map[string]int
	away  bool
	kept  []string
}

func (d *Digests) Digest(_ context.Context, i spec.Image) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.away {
		return "", run.ErrRegistry
	}
	if i.Digest != "" {
		return i.Digest, nil
	}
	sum := sha256.Sum256([]byte(i.String() + strconv.Itoa(d.moved[i.String()])))
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Volumes is what Keep said, for every image.
func (d *Digests) Volumes(context.Context, spec.Image) ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.away {
		return nil, run.ErrRegistry
	}
	return d.kept, nil
}

func (d *Digests) Keep(at ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.kept = at
}

func (d *Digests) Move(i spec.Image) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.moved == nil {
		d.moved = map[string]int{}
	}
	d.moved[i.String()]++
}

func (d *Digests) Away(away bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.away = away
}

// Files keeps every version in memory.
type Files struct {
	mu   sync.Mutex
	apps map[string][]serverapps.ServerAppFiles
}

func (f *Files) Put(_ context.Context, app string, in serverapps.ServerAppFiles, _ serverapps.By) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.apps == nil {
		f.apps = map[string][]serverapps.ServerAppFiles{}
	}
	if all := f.apps[app]; in.Own == nil && len(all) > 0 {
		in.Own = all[len(all)-1].Own
	}
	f.apps[app] = append(f.apps[app], in)
	return strconv.Itoa(len(f.apps[app])), nil
}

func (f *Files) Get(_ context.Context, app, tree string) (serverapps.ServerAppFiles, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := f.apps[app]
	if tree == "" {
		tree = strconv.Itoa(len(all))
	}
	n, err := strconv.Atoi(tree)
	if err != nil || n < 1 || n > len(all) {
		return serverapps.ServerAppFiles{}, serverapps.ErrNotFound
	}
	return all[n-1], nil
}

func (f *Files) Data(ctx context.Context, app, tree, name string) ([]byte, error) {
	at, err := f.Get(ctx, app, tree)
	if err != nil {
		return nil, err
	}
	if x, ok := at.Own[name]; ok {
		return x.Data, nil
	}
	return nil, serverapps.ErrNotFound
}

func (f *Files) Remove(_ context.Context, app string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.apps, app)
	return nil
}

func (f *Files) Newest(context.Context) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for app, all := range f.apps {
		out[app] = strconv.Itoa(len(all))
	}
	return out, nil
}

func (f *Files) History(_ context.Context, app, _ string, _ int) ([]serverapps.FileVersion, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []serverapps.FileVersion{}
	for n := len(f.apps[app]); n > 0; n-- {
		tree := strconv.Itoa(n)
		out = append(out, serverapps.FileVersion{ServerAppVersionOf: serverapps.ServerAppVersionOf{Version: tree}, Tree: tree})
	}
	return out, "", nil
}

func (f *Files) Differences(context.Context, string, string, string) ([]serverapps.ServerAppFileDiff, error) {
	return []serverapps.ServerAppFileDiff{}, nil
}

func (f *Files) Guide(context.Context, string) (string, error) { return "", nil }

// Apps are the names that have files.
func (f *Files) Apps() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for app := range f.apps {
		out = append(out, app)
	}
	slices.Sort(out)
	return out
}

var (
	_ serverapps.Runtimes = Runtimes{}
	_ serverapps.Digests  = (*Digests)(nil)
	_ serverapps.Files    = (*Files)(nil)
)
