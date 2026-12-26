package podman

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"slices"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// link is the network of one connection: the two services are in it and nothing else, and it leads nowhere.
func link(app string, c spec.Connection) string {
	h := sha256.Sum256([]byte(app + "\x00" + c.From + "\x00" + c.String()))
	return "popcan-link-" + hex.EncodeToString(h[:])[:24]
}

// known is the name of the other app's service in a connection. Its short name could be a service of the app too, and
// without the ending github.com could be one.
func known(c spec.Connection) string { return spec.InnerName(c.Service, c.App) }

func (r *Runtime) ensureLink(ctx context.Context, app string, c spec.Connection) error {
	err := r.e.Do(ctx, http.MethodPost, "/libpod/networks/create", nil, map[string]any{
		"name": link(app, c), "driver": "bridge", "dns_enabled": true, "ipv6_enabled": false, "internal": true,
		"options": map[string]string{"isolate": "strict"}, "labels": map[string]string{labelApp: app, labelRole: roleLink},
	}, nil)
	if errors.Is(err, engine.ErrConflict) {
		return nil
	}
	return r.mapErr("link", err)
}

func (r *Runtime) inNetwork(ctx context.Context, container, network string) (bool, error) {
	var c struct {
		NetworkSettings struct{ Networks map[string]any }
	}
	err := r.e.Do(ctx, http.MethodGet, at(container, "json"), nil, nil, &c)
	_, in := c.NetworkSettings.Networks[network]
	return in, r.mapErr("network of "+container, err)
}

// enter puts a container into the network of a connection, whether it runs or not.
func (r *Runtime) enter(ctx context.Context, app string, c spec.Connection, container string, names ...string) error {
	network := link(app, c)
	if in, err := r.inNetwork(ctx, container, network); err != nil || in {
		return err
	}
	if err := r.ensureLink(ctx, app, c); err != nil {
		return err
	}
	err := r.e.Do(ctx, http.MethodPost, "/libpod/networks/"+network+"/connect", nil, map[string]any{"container": container, "aliases": names}, nil)
	if err == nil {
		return nil
	}
	// The other app may have been started at the same moment.
	if in, _ := r.inNetwork(ctx, container, network); in {
		return nil
	}
	return r.mapErr("connect "+container, err)
}

// join puts a service into its connections before it begins: those of its own app and those other apps have to it. One of
// another app that cannot be made is that app's trouble alone.
func (r *Runtime) join(ctx context.Context, p spec.Plan, service, container string) error {
	for _, c := range p.Connect {
		if c.From == service {
			if err := r.enter(ctx, p.App, c, container); err != nil {
				return err
			}
		}
	}
	for app, x := range r.records() {
		if app == p.App || !x.Wanted {
			continue
		}
		other, err := r.f.plan(app, x.Runs)
		if err != nil {
			continue
		}
		for _, c := range other.Connect {
			if c.App == p.App && c.Service == service {
				if err := r.enter(ctx, app, c, container, known(c)); err != nil && ctx.Err() == nil {
					r.log.Warn("another server app's connection to this one was not made", "app", p.App, "other", app, "err", err)
				}
			}
		}
	}
	return ctx.Err()
}

// reach brings the services other apps have already into the connections of p. One that comes later joins by itself.
func (r *Runtime) reach(ctx context.Context, p spec.Plan, there map[string]found) error {
	for _, c := range p.Connect {
		x := r.record(c.App)
		name := named(c.App, x.RunsMark, c.Service)
		if _, ok := there[name]; !ok || !x.Wanted {
			continue
		}
		if err := r.enter(ctx, p.App, c, name, known(c)); err != nil && !errors.Is(err, run.ErrNotFound) {
			return err
		}
	}
	return nil
}

// part ends the connections of an app but those to keep. The other apps go on.
func (r *Runtime) part(ctx context.Context, app string, keep ...spec.Connection) error {
	var all []struct {
		Name string `json:"name"`
	}
	q := engine.Filters(map[string][]string{"label": {labelRole + "=" + roleLink, labelApp + "=" + app}})
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/networks/json", q, nil, &all); err != nil {
		return r.mapErr("links", err)
	}
	all = slices.DeleteFunc(all, func(n struct {
		Name string `json:"name"`
	},
	) bool {
		return slices.ContainsFunc(keep, func(c spec.Connection) bool { return link(app, c) == n.Name })
	})
	if len(all) == 0 {
		return nil
	}
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	for _, n := range all {
		for name, c := range there {
			if !slices.Contains(c.Networks, n.Name) {
				continue
			}
			err := r.e.Do(ctx, http.MethodPost, "/libpod/networks/"+n.Name+"/disconnect", nil, map[string]any{"Container": name, "Force": true}, nil)
			if err != nil && !errors.Is(err, engine.ErrMissing) {
				return r.mapErr("disconnect", err)
			}
		}
		if err := r.dropNetwork(ctx, n.Name, nil); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runtime) dropNetwork(ctx context.Context, name string, q url.Values) error {
	err := r.e.Do(ctx, http.MethodDelete, "/libpod/networks/"+name, q, nil, nil)
	if errors.Is(err, engine.ErrMissing) {
		return nil
	}
	return r.mapErr("network", err)
}
