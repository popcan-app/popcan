package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/service"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	thingOfApp = "app"
	// endsWithin is how long the phone and the apps here may take to stop once another server took over.
	endsWithin = 5 * time.Minute
	endAgain   = 5 * time.Second
)

// takesOver gives the service what it needs to take over the machines of a lost server, and to end when it was replaced.
func (a *App) takesOver(o *service.Options) {
	o.HTTP = a.machineHTTP()
	// A stranger may have the old address by now.
	o.HTTP.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	o.Settled = func() {
		if a.Fleet != nil {
			a.Fleet.Arrived()
		}
	}
	o.BackupAt = a.madeAt
	o.Comes = func(ctx context.Context) string { return cameTo(a.origin(ctx), a.machineAtHome(ctx)) }
	o.Takes = func(ctx context.Context) error {
		if to := o.Comes(ctx); to != "" {
			return a.Settings.Set(ctx, "server.origin", to)
		}
		return nil
	}
	o.Taken = func(ctx context.Context) {
		if own := a.Surfaces.Own; own != nil {
			a.takePlaces(ctx, own)
		}
	}
	o.AppsTurnOn = func(ctx context.Context) error { return a.Settings.Set(ctx, serverapps.Setting, "true") }
	o.Adopt = func(ctx context.Context, x service.Adoption) error {
		m := a.serverSide.manager
		if m == nil {
			return machines.ErrNotBuilt
		}
		return serverapps.AdoptedError(m.Adopt(ctx, serverapps.Adopted{App: x.App, Machine: x.Machine, Placement: x.Placement, Runs: x.Runs, Plan: x.Plan, Off: x.Off}))
	}
	o.Missing = a.bringMissing
	o.Replaced = a.replaced
}

// cameTo is the panel's address after a restore on another machine, empty when the one of the backup stays. A name goes
// along with its record or its tunnel. An address of only numbers is that of the lost machine.
func cameTo(origin, here string) string {
	at, err := url.Parse(here)
	if err != nil || origin == "" || origin == here || hasName(origin) {
		return ""
	}
	if ip, err := netip.ParseAddr(at.Hostname()); err != nil || ip.IsLoopback() {
		return ""
	}
	return here
}

// RestoredFrom is when the backup was made that waits in the data folder for this start, 0 when none does.
func RestoredFrom(dataDir string) int64 {
	f, err := os.Open(filepath.Join(dataDir, "restore", "manifest.json"))
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	var m struct {
		Created int64 `json:"created"`
	}
	if err := json.NewDecoder(io.LimitReader(f, 8<<20)).Decode(&m); err != nil {
		return 0
	}
	return max(m.Created, 0) / 1000
}

// lostStore is what the backups know of the lost server.
type lostStore interface {
	Places(ctx context.Context) (backup.BackupPlaces, error)
	AcceptPlace(ctx context.Context, id string) (backup.BackupPlaceTest, error)
	AppCopies(ctx context.Context, app string) (backup.AppState, error)
	ArrivingApps(ctx context.Context) map[string]string
}

// takePlaces goes on in the places of the lost server, whose owner said that it is off. One that does not answer stays a
// suggestion.
func (a *App) takePlaces(ctx context.Context, own lostStore) {
	a.machines.places.Lock()
	defer a.machines.places.Unlock()
	all, err := own.Places(ctx)
	if err != nil {
		a.Log.Warn("the places of the lost server are not known", "error", err)
		return
	}
	for _, p := range all.Suggested {
		got, err := own.AcceptPlace(ctx, p.ID)
		if err != nil || got.Error != "" {
			a.Log.Warn("a place of the lost server is not used yet", "place", p.ID, "trouble", got.Error, "error", err)
		}
	}
}

// bringMissing puts an app back from its newest copy, or ends the wait for one that the backup was to bring. The phone
// comes back by itself when it came with the backup, and else on its own page.
func (a *App) bringMissing(ctx context.Context, kind, id string, back bool) error {
	own := a.Surfaces.Own
	switch {
	case own == nil:
		return nil
	case kind != thingOfApp && back:
		return own.BringPhone(ctx)
	case kind != thingOfApp:
		return own.PhoneLeft()
	case !back:
		return own.AppArrived(id)
	}
	m := a.serverSide.manager
	if m == nil {
		return machines.ErrNotBuilt
	}
	c, err := a.copyOfLost(ctx, own, id)
	if err != nil || c == "" {
		return err
	}
	if _, err = m.BringBack(ctx, id, c); errors.Is(err, serverapps.ErrThere) {
		return nil
	}
	return serverapps.AdoptedError(err)
}

// copyOfLost is the newest copy of an app, or nothing when it comes by itself. The store of the lost server is taken over
// first when no other one has a copy.
func (a *App) copyOfLost(ctx context.Context, own lostStore, app string) (string, error) {
	for _, last := range []bool{false, true} {
		if _, comes := own.ArrivingApps(ctx)[app]; comes {
			return "", nil
		}
		s, err := own.AppCopies(ctx, app)
		if err != nil {
			return "", err
		}
		for _, c := range s.Copies {
			if c.Status == "done" {
				return c.ID, nil
			}
		}
		if !last {
			a.takePlaces(ctx, own)
		}
	}
	return "", machines.ErrStore
}

// replaced turns off what runs on this server for its Popcan. The rest ends with the restart: a server with that role opens
// nothing any more. Everything stays on the disk.
func (a *App) replaced(ctx context.Context) {
	ctx, stop := context.WithTimeout(ctx, endsWithin)
	defer stop()
	for {
		err := errors.Join(a.phoneHereOff(ctx), a.appsHereOff(ctx))
		if err == nil {
			break
		}
		a.Log.Warn("another server took over, and something here still runs", "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(endAgain):
			continue
		}
		break
	}
	if a.stop != nil {
		a.restart()
	}
}

func (a *App) phoneHereOff(ctx context.Context) error {
	at, err := a.Store.Q.GetDevice(ctx, fleet.PhoneID)
	switch {
	case errors.Is(err, sql.ErrNoRows), err == nil && at.Machine != "", a.Fleet == nil:
		return nil
	case err != nil:
		return err
	}
	return a.Fleet.Stop(ctx)
}

func (a *App) appsHereOff(ctx context.Context) error {
	g := a.serverSide.ground
	if g == nil {
		return nil
	}
	rows, err := a.Store.Q.ServerAppList(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range rows {
		if r.Machine != "" || r.Placement == 0 {
			continue
		}
		// Whoever looks at the apps would start one again that shall run.
		if _, err := a.Store.Q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{ID: r.ID}); err != nil {
			return err
		}
		rt, err := g.runtimes.Apps(ctx, "")
		if err == nil {
			err = rt.Stop(ctx, r.ID, r.Placement)
		}
		if err != nil && !errors.Is(err, run.ErrNotFound) && !errors.Is(err, run.ErrState) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
