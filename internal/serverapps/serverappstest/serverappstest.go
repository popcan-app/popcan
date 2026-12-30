// Package serverappstest has fakes of what the service of server apps stands on.
package serverappstest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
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
	apps map[string][]version
	// gone are the apps whose files were removed. Their versions can still be read by their tree.
	gone map[string]bool
}

type version struct {
	serverapps.ServerAppFiles
	tree string
}

func (f *Files) Put(_ context.Context, app string, in serverapps.ServerAppFiles, _ serverapps.By) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.apps == nil {
		f.apps, f.gone = map[string][]version{}, map[string]bool{}
	}
	all := f.apps[app]
	if in.Own == nil && len(all) > 0 && !f.gone[app] {
		in.Own = all[len(all)-1].Own
	}
	tree := strconv.Itoa(len(all) + 1)
	if f.gone[app] {
		if i := slices.IndexFunc(all, func(v version) bool { return same(v.ServerAppFiles, in) }); i >= 0 {
			tree = all[i].tree
		}
	}
	delete(f.gone, app)
	f.apps[app] = append(all, version{in, tree})
	return tree, nil
}

func same(a, b serverapps.ServerAppFiles) bool {
	return a.Compose == b.Compose && a.Override == b.Override && maps.Equal(a.Answers, b.Answers) &&
		maps.EqualFunc(a.Own, b.Own, func(x, y serverapps.OwnFile) bool { return x.Own == y.Own && x.Blob == y.Blob })
}

func (f *Files) Get(_ context.Context, app, tree string) (serverapps.ServerAppFiles, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := f.apps[app]
	if tree == "" && len(all) > 0 && !f.gone[app] {
		return all[len(all)-1].ServerAppFiles, nil
	}
	if i := slices.IndexFunc(all, func(v version) bool { return v.tree == tree }); i >= 0 {
		return all[i].ServerAppFiles, nil
	}
	return serverapps.ServerAppFiles{}, serverapps.ErrNotFound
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
	if len(f.apps[app]) > 0 {
		f.gone[app] = true
	}
	return nil
}

func (f *Files) Newest(context.Context) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for app, all := range f.apps {
		if !f.gone[app] {
			out[app] = all[len(all)-1].tree
		}
	}
	return out, nil
}

func (f *Files) History(_ context.Context, app, _ string, _ int) ([]serverapps.FileVersion, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []serverapps.FileVersion{}
	for i, v := range slices.Backward(f.apps[app]) {
		out = append(out, serverapps.FileVersion{Version: strconv.Itoa(i + 1), Tree: v.tree})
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
		if !f.gone[app] {
			out = append(out, app)
		}
	}
	slices.Sort(out)
	return out
}

var (
	_ serverapps.Runtimes = Runtimes{}
	_ serverapps.Digests  = (*Digests)(nil)
	_ serverapps.Files    = (*Files)(nil)
)
