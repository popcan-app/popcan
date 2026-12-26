package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/ids"
)

const (
	// noteApps says that the apps in the file belong to the backup that waits for the restart, noteAppsArriving which ones
	// are still to be brought back after it.
	noteApps         = "apps.json"
	noteAppsArriving = "apps-arriving.json"
)

type leftApps struct {
	Apps []string `json:"apps"`
}

// copiedApps are the apps with a copy that can go to another server.
func (p *Popcan) copiedApps(ctx context.Context) ([]string, error) {
	all, err := p.things(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, thing := range all {
		if !isApp(thing) {
			continue
		}
		switch _, err := p.earlier(ctx, thing); {
		case err == nil:
			out = append(out, thing)
		case !errors.Is(err, ErrNotFound):
			return nil, err
		}
	}
	return out, nil
}

func (p *Popcan) leftFolders() map[string]string {
	out := map[string]string{}
	all, _ := os.ReadDir(p.arrivalAt(dirIn))
	for _, d := range all {
		if thing := thingOf(d.Name()); isApp(thing) && d.IsDir() {
			out[thing] = d.Name()
		}
	}
	return out
}

func (p *Popcan) noteLeftApps(file bool) error {
	at := p.arrivalAt(noteApps)
	if err := os.RemoveAll(at); err != nil || !file {
		return err
	}
	l := leftApps{}
	for thing := range p.leftFolders() {
		l.Apps = append(l.Apps, thing)
	}
	if len(l.Apps) == 0 {
		return nil
	}
	slices.Sort(l.Apps)
	return writeNote(at, l, p.s.sync, p.s.rename)
}

// adoptApps makes the areas that came in a file those of this server and orders the apps back.
func (p *Popcan) adoptApps() error {
	var l leftApps
	if !readNote(p.arrivalAt(noteApps), &l) || p.pendingID() != "" {
		return nil
	}
	if err := p.awaitApps(l.Apps...); err != nil {
		return err
	}
	p.step("apps ordered")
	areas := AreasDir(p.s.data)
	if err := os.MkdirAll(areas, 0o700); err != nil {
		return err
	}
	for thing, name := range p.leftFolders() {
		to := filepath.Join(areas, nameOf(thing))
		if isFolder(to) {
			to += ends(thing) + ids.New("")[:4]
		}
		if err := p.s.rename(p.arrivalAt(dirIn, name), to); err != nil {
			return err
		}
		p.step("app adopted")
	}
	return p.s.sync(areas)
}

func (p *Popcan) awaitApps(things ...string) error {
	if len(things) == 0 {
		return nil
	}
	p.appsMu.Lock()
	defer p.appsMu.Unlock()
	var l leftApps
	at := p.at(dirBackups, noteAppsArriving)
	readNote(at, &l)
	l.Apps = append(l.Apps, things...)
	slices.Sort(l.Apps)
	l.Apps = slices.Compact(l.Apps)
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		return err
	}
	return writeNote(at, l, p.s.sync, p.s.rename)
}

// ArrivingApps are the apps of the other server that are not back yet, with the newest copy of each that is known here.
func (p *Popcan) ArrivingApps(ctx context.Context) map[string]string {
	var l leftApps
	p.appsMu.Lock()
	readNote(p.at(dirBackups, noteAppsArriving), &l)
	p.appsMu.Unlock()
	out := map[string]string{}
	for _, thing := range l.Apps {
		if id, err := p.earlier(ctx, thing); err == nil && isApp(thing) {
			out[strings.TrimPrefix(thing, appThing)] = id
		}
	}
	return out
}

// AppArrived ends the waiting for an app.
func (p *Popcan) AppArrived(app string) error {
	p.appsMu.Lock()
	defer p.appsMu.Unlock()
	var l leftApps
	at := p.at(dirBackups, noteAppsArriving)
	if !readNote(at, &l) {
		return nil
	}
	l.Apps = slices.DeleteFunc(l.Apps, func(x string) bool { return x == appThing+app })
	if len(l.Apps) == 0 {
		return errors.Join(os.RemoveAll(at), p.s.sync(p.at(dirBackups)))
	}
	return writeNote(at, l, p.s.sync, p.s.rename)
}

func (p *Popcan) takeApps(ctx context.Context, pl places.Place, key engine.Secret) (map[string][]leftArea, error) {
	names, err := p.book.Things(ctx, pl)
	if err != nil {
		return nil, err
	}
	out := map[string][]leftArea{}
	for _, name := range names {
		thing := thingOf(name)
		if _, done := out[thing]; done || !isApp(thing) {
			continue
		}
		if out[thing], err = p.takeAll(ctx, pl, thing, key); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// enterApps knows the areas of the apps in a place that was accepted. An app without a copy here is brought back from there.
func (p *Popcan) enterApps(ctx context.Context, pl places.Place, apps map[string][]leftArea, keepsAll bool) error {
	for thing, areas := range apps {
		if len(areas) == 0 {
			continue
		}
		_, err := p.earlier(ctx, thing)
		missing := errors.Is(err, ErrNotFound)
		if err != nil && !missing {
			return err
		}
		for i, a := range areas {
			row, err := p.enter(ctx, thing, pl, a.name, a.hint, keepsAll)
			if err == nil && i > 0 {
				row.Old = areaOld
				err = p.put(ctx, &row)
			}
			if err != nil {
				return err
			}
		}
		if missing {
			if err := p.awaitApps(thing); err != nil {
				return err
			}
		}
	}
	return nil
}
