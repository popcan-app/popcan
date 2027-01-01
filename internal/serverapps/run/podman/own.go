package podman

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	// ownStore has the owner's own files by their sums, beside the plans that use them.
	ownStore = "files"
	// startName is what the secrets with the values of first copies are named after. No service begins with a dash.
	startName = "-start"
)

func sumOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func (f files) ownAt(app, sum string) string { return filepath.Join(ownStore, app, sum) }

// own reads a file and looks whether it still is what its sum says.
func (f files) own(app, sum string) ([]byte, error) {
	if !spec.ValidApp(app) || !spec.ValidSum(sum) {
		return nil, run.ErrInvalid
	}
	b, err := os.ReadFile(filepath.Join(f.dir, f.ownAt(app, sum)))
	if errors.Is(err, fs.ErrNotExist) || err == nil && sumOf(b) != sum {
		return nil, run.ErrFiles
	}
	return b, err
}

// keepOwn removes the files of an app that none of the plans uses.
func (f files) keepOwn(app string, plans ...spec.Plan) error {
	dir := filepath.Join(f.dir, ownStore, app)
	list, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	left := 0
	for _, e := range list {
		if slices.ContainsFunc(plans, func(p spec.Plan) bool {
			return slices.ContainsFunc(p.Files, func(x spec.File) bool { return x.Sum == e.Name() })
		}) {
			left++
			continue
		}
		err = errors.Join(err, os.Remove(filepath.Join(dir, e.Name())))
	}
	if err == nil && left == 0 {
		err = os.Remove(dir)
	}
	return err
}

func (f files) hasOwn(app string) bool {
	_, err := os.Stat(filepath.Join(f.dir, ownStore, app))
	return err == nil
}

func (r *Runtime) MissingFiles(ctx context.Context, app string, sums []string) ([]string, error) {
	out := []string{}
	for _, s := range sums {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		_, err := r.f.own(app, s)
		if errors.Is(err, run.ErrFiles) {
			out = append(out, s)
		} else if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Runtime) PutFile(ctx context.Context, app, sum string, data []byte) error {
	if !spec.ValidApp(app) || !spec.ValidSum(sum) || len(data) > spec.MaxFile || sumOf(data) != sum {
		return run.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.f.write(r.f.ownAt(app, sum), data)
}

// plans are those an app may still be started with.
func (r *Runtime) plans(x record, app string) []spec.Plan {
	var out []spec.Plan
	for _, hash := range []string{x.Next, x.Runs} {
		if hash == "" {
			continue
		}
		if p, err := r.f.raw(app, hash); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// startFills are the files with values that a first copy needs, each with the number of its secret from 1.
func startFills(p spec.Plan) map[string]int {
	out := map[string]int{}
	for _, s := range p.Start {
		for _, f := range spec.FilesAt(p.Files, s.From) {
			if len(f.Fill) > 0 && out[f.Path] == 0 {
				out[f.Path] = len(out) + 1
			}
		}
	}
	return out
}

func (r *Runtime) putStartFills(ctx context.Context, s run.Slot, m string) error {
	fills := startFills(s.Plan)
	for _, f := range s.Plan.Files {
		if n := fills[f.Path]; n > 0 {
			if err := r.putSecret(ctx, numbered(named(s.Plan.App, m, startName), n), s.Plan.App, m, or(s.Fill(f.Fill), "\n")); err != nil {
				return err
			}
		}
	}
	return nil
}

// ownVersion puts the version of the files a plan uses into its folder and removes those no plan needs. Every start looks
// at each byte once more. With a mark it makes the first copies too.
func (r *Runtime) ownVersion(ctx context.Context, g ground, p spec.Plan, x record, m string) error {
	if len(p.Files) == 0 && !r.f.hasOwn(p.App) {
		return nil
	}
	v := folders.Version{App: p.App, Name: p.FilesVersion()}
	for _, k := range r.plans(x, p.App) {
		if n := k.FilesVersion(); n != "" && !slices.Contains(v.Keep, n) {
			v.Keep = append(v.Keep, n)
		}
	}
	fills := map[string]int{}
	if m != "" {
		fills = startFills(p)
		for _, s := range p.Start {
			v.Start = append(v.Start, folders.OwnCopy{From: s.From, To: s.To})
		}
	}
	bodies := []io.Reader{nil}
	for _, f := range p.Files {
		b, err := r.f.own(p.App, f.Sum)
		if err != nil {
			return err
		}
		if int64(len(b)) != f.Size {
			return run.ErrInvalid
		}
		v.Files = append(v.Files, folders.OwnFile{Path: f.Path, Sum: f.Sum, Size: f.Size, Run: f.Run, Fill: fills[f.Path]})
		bodies = append(bodies, bytes.NewReader(b))
	}
	line, err := json.Marshal(v)
	if err != nil {
		return run.ErrInvalid
	}
	bodies[0] = bytes.NewReader(append(line, '\n'))
	mounts := []mount{bind(r.c.Folders, folders.Root, false)}
	if g.seat != "" {
		mounts = append(mounts, bind(g.dir+"/data", folders.Apps, false))
	}
	_, err = r.workWith(ctx, g, folders.Job{Own: true}, mounts, io.MultiReader(bodies...), func(c *container) {
		for _, n := range fills {
			c.Secrets = append(c.Secrets, secretMount{Source: numbered(named(p.App, m, startName), n), Target: folders.Filled + "/" + strconv.Itoa(n), Mode: 0o400})
		}
	})
	return err
}

func (r *Runtime) ownFolder(p spec.Plan) string {
	return r.c.Folders + "/" + ownStore + "/" + p.App + "/" + p.FilesVersion()
}

// ownMounts are a file or folder of the owner's own files in a container. The texts of files with values lie over them.
func (r *Runtime) ownMounts(s run.Slot, m spec.Mount, secret func(value string) string) (mounts []mount, secrets []secretMount) {
	whole := false
	for _, f := range spec.FilesAt(s.Plan.Files, m.Name) {
		if len(f.Fill) == 0 {
			continue
		}
		at := m.Target
		switch m.Name {
		case f.Path:
			whole = true
		case ".":
			at += "/" + f.Path
		default:
			at += strings.TrimPrefix(f.Path, m.Name)
		}
		mode := uint32(0o444)
		if f.Run {
			mode = 0o555
		}
		secrets = append(secrets, secretMount{Source: secret(or(s.Fill(f.Fill), "\n")), Target: at, Mode: mode})
	}
	if !whole {
		mounts = append(mounts, bind(join(r.ownFolder(s.Plan), m.Name), m.Target, true))
	}
	return mounts, secrets
}

// bound says that a mount of the owner's own files is a folder or file of the machine and not a secret alone.
func bound(p spec.Plan, m spec.Mount) bool {
	return m.Kind == spec.FromFiles && !slices.ContainsFunc(p.Files, func(f spec.File) bool { return f.Path == m.Name && len(f.Fill) > 0 })
}

func (r *Runtime) dropOwn(ctx context.Context, app string) error {
	if !r.f.hasOwn(app) {
		return nil
	}
	line, err := json.Marshal(folders.Version{App: app})
	if err != nil {
		return run.ErrInvalid
	}
	if _, err := r.work(ctx, r.main(), folders.Job{Own: true}, []mount{bind(r.c.Folders, folders.Root, false)}, bytes.NewReader(append(line, '\n'))); err != nil {
		return err
	}
	return r.f.keepOwn(app)
}
