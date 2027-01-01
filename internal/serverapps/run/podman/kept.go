package podman

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// seedTime is for all that an app kept in a nameless volume before it had a folder there.
const seedTime = 2 * time.Hour

// keeps are the places of the images that get a folder of the app, by service. A folder that is there already stays
// mounted when an image declares its place no more: the app may still look for its data there.
func (r *Runtime) keeps(ctx context.Context, g ground, p spec.Plan, was record, images []imageConfig, came bool) (map[string][]string, error) {
	out := map[string][]string{}
	look := folders.Look{}
	refs := make([]string, len(images))
	for i, x := range p.Services {
		refs[i] = images[i].ID
		if at := x.Keeps(slices.Collect(maps.Keys(images[i].Config.Volumes))); len(at) > 0 {
			out[x.Name] = at
			for _, d := range at {
				look.Places = append(look.Places, folders.Place{In: strconv.Itoa(i), Path: d})
			}
		}
	}
	before, err := r.f.plan(p.App, or(was.Runs, was.Next))
	if !came && len(out) == 0 && err == nil && len(before.Kept()) == 0 {
		return out, nil
	}
	look.Dir = p.App + "/" + spec.KeptDir
	got, err := r.folders(ctx, g, folders.Job{Look: &look}, refs, 0)
	if err != nil {
		return nil, folderErr(err)
	}
	for _, o := range got.Other {
		i, err := strconv.Atoi(o.In)
		if err != nil || i < 0 || i >= len(p.Services) {
			continue
		}
		name := p.Services[i].Name
		out[name] = slices.DeleteFunc(out[name], func(at string) bool { return at == o.Path })
	}
	for _, n := range got.Names {
		if service, at, ok := spec.KeptPlace(spec.KeptDir + "/" + n); ok && !slices.Contains(out[service], at) {
			out[service] = append(out[service], at)
		}
	}
	return out, nil
}

// fill gives each empty folder of such a place what belongs there before the app starts: what the app had in a nameless
// volume, else what the image has. The volume stays until the app goes with its data: going back to a version from before
// brings a copy without this folder.
func (r *Runtime) fill(ctx context.Context, g ground, p spec.Plan, x record, there map[string]found) error {
	kept := p.Kept()
	if len(kept) == 0 {
		return nil
	}
	left, err := r.leftBehind(ctx, p, x, there)
	if err != nil {
		return err
	}
	job := folders.Job{}
	var refs []string
	var mounts []mount
	for i, v := range p.Services {
		image, err := r.image(ctx, v.Image)
		if err != nil {
			return err
		}
		refs = append(refs, image.ID)
		for _, at := range kept[v.Name] {
			name := spec.KeptName(v.Name, at)
			s := folders.Seed{From: folders.Place{In: strconv.Itoa(i), Path: at}, To: p.App + "/" + name}
			if l := left[name]; l != "" {
				var v struct{ Mountpoint string }
				if err := r.e.Do(ctx, http.MethodGet, "/libpod/volumes/"+url.PathEscape(nameOf(l))+"/json", nil, nil, &v); err != nil {
					return r.mapErr("volume", err)
				}
				if v.Mountpoint == "" {
					return run.ErrRefused
				}
				s.From = folders.Place{In: "volume-" + strconv.Itoa(len(mounts)), Path: "/"}
				// Its folder and not the volume itself: a nameless one goes with the last container that has it.
				mounts = append(mounts, bind(v.Mountpoint, folders.Images+"/"+s.From.In, true))
			}
			job.Seed = append(job.Seed, s)
		}
	}
	within := helperTime
	if len(mounts) > 0 {
		within = seedTime
	}
	_, err = r.foldersWith(ctx, g, job, refs, 0, within, func(c *container) { reads(c, mounts) })
	return folderErr(err)
}

// reads lets a helper copy from these folders with all that files have. Such a copy may take longer than a helper lives.
func reads(c *container, from []mount) {
	c.Mounts, c.CapAdd = append(c.Mounts, from...), append(c.CapAdd, "FSETID", "SETFCAP")
	if len(from) > 0 {
		c.Labels[labelRole] = roleCarry
	}
}

// leftBehind are the nameless volumes with what the app had at such places last, by the folder of the place.
func (r *Runtime) leftBehind(ctx context.Context, p spec.Plan, x record, there map[string]found) (map[string]string, error) {
	var names []string
	for service, at := range p.Kept() {
		for _, d := range at {
			names = append(names, spec.KeptName(service, d))
		}
	}
	all := strings.Fields(x.Volumes)
	for name, c := range there {
		if c.Labels[labelApp] != p.App || c.Labels[labelRole] != roleService || c.Labels[labelMark] == x.NextMark {
			continue
		}
		had, err := r.volumesOf(ctx, c.Labels[labelService], name)
		if err != nil && !errors.Is(err, engine.ErrMissing) {
			return nil, err
		}
		all = append(all, had...)
	}
	out := map[string]string{}
	for _, v := range all {
		_, folder, known := strings.Cut(v, "=")
		if !known && len(names) == 1 {
			folder = names[0]
		}
		if slices.Contains(names, folder) && !r.bare(ctx, nameOf(v)) {
			out[folder] = v
		}
	}
	return out, nil
}
