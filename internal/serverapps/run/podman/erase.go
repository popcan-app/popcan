package podman

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func plainID(id string) string { return strings.TrimPrefix(id, "sha256:") }

func (r *Runtime) Sweep(ctx context.Context, keep []spec.Image) error {
	if err := r.ready(); err != nil {
		return err
	}
	if !r.images.TryLock() {
		return nil
	}
	defer r.images.Unlock()
	own, err := r.c.Image.ID(ctx)
	if err != nil {
		return r.ownErr(err)
	}
	ids := map[string]bool{plainID(own): true}
	for name, x := range r.records() {
		for _, hash := range []string{x.Next, x.Runs} {
			if hash == "" || x.Removed {
				continue
			}
			p, err := r.f.plan(name, hash)
			if err != nil {
				// Its containers keep their images below.
				continue
			}
			for _, s := range p.Services {
				keep = append(slices.Clip(keep), s.Image)
			}
		}
	}
	for _, i := range keep {
		if i.Digest == "" {
			continue
		}
		switch c, err := r.image(ctx, i); {
		case err == nil:
			ids[plainID(c.ID)] = true
		case !errors.Is(err, run.ErrMissing):
			return err
		}
	}
	return r.dropImages(ctx, ids)
}

// dropImages leaves those with an id of keep and those a container was made from.
func (r *Runtime) dropImages(ctx context.Context, keep map[string]bool) error {
	all, err := r.containers(ctx)
	if err != nil {
		return err
	}
	for _, c := range all {
		keep[plainID(c.ImageID)] = true
	}
	var images []struct {
		ID string `json:"Id"`
	}
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/images/json", nil, nil, &images); err != nil {
		return r.mapErr("images", err)
	}
	for _, i := range images {
		if keep[plainID(i.ID)] {
			continue
		}
		err := r.e.Do(ctx, http.MethodDelete, "/libpod/images/"+plainID(i.ID), url.Values{"force": {"true"}}, nil, nil)
		if err != nil && !errors.Is(err, engine.ErrMissing) && !errors.Is(err, engine.ErrConflict) {
			return r.mapErr("image", err)
		}
	}
	return nil
}

// pull is a context that Erase ends too: a registry could make a download last for ever.
func (r *Runtime) pull(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last++
	id := r.last
	r.pulls[id] = cancel
	return ctx, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.pulls, id)
		cancel()
	}
}

func (r *Runtime) endPulls() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, cancel := range r.pulls {
		cancel()
	}
}

// containers are all of the engine, also those nobody knows.
func (r *Runtime) containers(ctx context.Context) ([]found, error) {
	var all []found
	err := r.e.Do(ctx, http.MethodGet, "/libpod/containers/json", url.Values{"all": {"true"}}, nil, &all)
	return all, r.mapErr("containers", err)
}

// Erase can be repeated until it ends: what is known of the apps goes last. No app is asked to end, since its data goes too
// and it could take long to answer. What lies on other disks stays there with its cards: the owner erases each disk by its name.
func (r *Runtime) Erase(ctx context.Context) error {
	if err := r.ready(); err != nil {
		return err
	}
	for name := range r.records() {
		_, _, done, err := r.take(ctx, name, true)
		if err != nil {
			return err
		}
		err = r.put(name, func(x *record) { *x = record{Placement: x.Placement, Removed: true} })
		if done(); err != nil {
			return err
		}
	}
	r.endPulls()
	r.images.Lock()
	defer r.images.Unlock()
	all, err := r.containers(ctx)
	if err != nil {
		return err
	}
	for _, c := range all {
		if len(c.Names) > 0 {
			if err := r.drop(ctx, c.Names[0]); err != nil {
				return err
			}
		}
	}
	for name := range r.records() {
		r.dropWays(name)
	}
	volumes, err := r.volumes(ctx, nil)
	if err != nil {
		return err
	}
	names := []string{}
	for _, v := range volumes {
		names = append(names, v.Name)
	}
	if err := r.dropVolumes(ctx, names); err != nil {
		return err
	}
	var networks []struct {
		Name   string            `json:"name"`
		Labels map[string]string `json:"labels"`
	}
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/networks/json", nil, nil, &networks); err != nil {
		return r.mapErr("networks", err)
	}
	for _, n := range networks {
		if n.Labels[labelApp] != "" {
			if err := r.dropNetwork(ctx, n.Name, url.Values{"force": {"true"}}); err != nil {
				return err
			}
		}
	}
	if err := r.dropSecrets(ctx, func(map[string]string) bool { return true }); err != nil {
		return err
	}
	list, _ := os.ReadDir(filepath.Join(r.c.Dir, ownStore))
	for _, e := range list {
		if err := r.dropOwn(ctx, e.Name()); err != nil {
			return err
		}
	}
	if _, err := r.folders(ctx, r.main(), folders.Job{Erase: true}, nil, 0); err != nil {
		return folderErr(err)
	}
	if err := r.dropImages(ctx, map[string]bool{}); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	next := kept{Owner: r.kept.Owner, Salt: rand.Text(), Apps: map[string]record{}}
	if err := r.f.erase(next); err != nil {
		return err
	}
	r.kept, r.sizes, r.layers = next, nil, nil
	clear(r.apps)
	return nil
}
