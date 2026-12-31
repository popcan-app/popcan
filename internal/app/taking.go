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
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/places"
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
	o.BackupAt, o.Restored = a.madeAt, a.restored
	o.Home = a.machineAtHome
	o.Notes = func() []service.NotePlace {
		if a.machines.notes == nil {
			return nil
		}
		return a.machines.notes()
	}
	o.Bring = func(ctx context.Context, app string, ordered bool) (string, string, error) {
		own, m := a.Surfaces.Own, a.serverSide.manager
		if own == nil || m == nil {
			return "", "", machines.ErrNotBuilt
		}
		return a.bringInTurn(ctx, own, m, app, ordered)
	}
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
	o.AppsTurnOn = a.appsOn
	o.Stores = func(ctx context.Context) ([]machines.MainStore, error) {
		if own := a.Surfaces.Own; own != nil {
			return storesOf(ctx, own)
		}
		return nil, nil
	}
	o.CopyOf = func(ctx context.Context, app string) (string, int64, error) {
		if a.Surfaces.Own == nil {
			return string(backup.LeftNone), 0, nil
		}
		x, err := a.Surfaces.Own.LeftApp(ctx, app)
		if err != nil || x != backup.LeftHas {
			return string(x), 0, err
		}
		at, err := copyAge(ctx, a.Surfaces.Own, app)
		return string(x), at, err
	}
	o.CopiesRead = func(ctx context.Context, app string) (bool, error) {
		own := a.Surfaces.Own
		if own == nil {
			return true, nil
		}
		if read, err := a.placesRead(ctx, own); err != nil || !read {
			return false, err
		}
		return own.AppRead(ctx, app)
	}
	o.Adopt = func(ctx context.Context, x service.Adoption) error {
		m := a.serverSide.manager
		if m == nil {
			return machines.ErrNotBuilt
		}
		err := m.Adopt(ctx, serverapps.Adopted{App: x.App, Machine: x.Machine, Placement: x.Placement, Runs: x.Runs, Plan: x.Plan, Off: x.Off})
		if errors.Is(err, serverapps.ErrBusy) {
			return service.ErrSettles
		}
		return serverapps.AdoptedError(err)
	}
	o.Missing = a.bringMissing
	o.Replaced = a.replaced
}

// notesIn are the places besides this server. A disk may lie in this machine, where a server that took over cannot reach it.
func notesIn(book *places.Book) func() []service.NotePlace {
	return func() []service.NotePlace {
		out := []service.NotePlace{}
		for _, p := range book.List() {
			if p.Kind == places.KindHere {
				continue
			}
			out = append(out, service.NotePlace{
				Apart: p.Kind != places.KindDisk,
				Read:  func(ctx context.Context, name string) ([]byte, error) { return book.ReadNote(ctx, p, name) },
				Write: func(ctx context.Context, name string, raw []byte) error { return book.WriteNote(ctx, p, name, raw) },
			})
		}
		return out
	}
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
	AcceptPlace(ctx context.Context, id string, off places.Off) (backup.BackupPlaceTest, error)
	AppCopies(ctx context.Context, app string) (backup.AppState, error)
	ArrivingApps(ctx context.Context) map[string]string
	AppArrived(app string) error
}

type turnStore interface {
	lostStore
	LeftApp(ctx context.Context, app string) (backup.LeftApp, error)
}

type appBringer interface {
	BringBack(ctx context.Context, app, id string) (serverapps.ServerJob, error)
	RestoreShared(ctx context.Context, in serverapps.ServerSharedRestore, by serverapps.By) (serverapps.ServerSharedJob, error)
	SharedBack(ctx context.Context, machine, copyID string) (serverapps.JobStatus, error)
}

// takePlaces goes on in the places of the lost server, whose owner said that it is off. One that does not answer stays a
// suggestion.
func (a *App) takePlaces(ctx context.Context, own lostStore) {
	a.machines.places.Lock()
	defer a.machines.places.Unlock()
	a.acceptPlaces(ctx, own)
}

// storesOf are the places of the lost server that are not used yet.
func storesOf(ctx context.Context, own lostStore) ([]machines.MainStore, error) {
	all, err := own.Places(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]machines.MainStore, 0, len(all.Suggested))
	for _, p := range all.Suggested {
		out = append(out, machines.MainStore{ID: p.ID, Name: p.Name, Looks: p.Looks, Trouble: string(p.Error)})
	}
	return out, nil
}

func (a *App) acceptPlaces(ctx context.Context, own lostStore) {
	all, err := own.Places(ctx)
	if err != nil {
		a.Log.Warn("the places of the lost server are not known", "error", err)
		return
	}
	for _, p := range all.Suggested {
		got, err := own.AcceptPlace(ctx, p.ID, places.OffLost)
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
		return a.bringPhone(ctx, own)
	case kind != thingOfApp:
		return own.PhoneLeft()
	case !back:
		return own.AppArrived(id)
	}
	m := a.serverSide.manager
	if m == nil {
		return machines.ErrNotBuilt
	}
	if err := a.appsOn(ctx); err != nil {
		return err
	}
	return a.bringApp(ctx, own, m, id)
}

type phoneStore interface {
	BringPhone(ctx context.Context) error
	Coming() bool
}

// bringPhone turns the phone on whether its data is already back or still comes. Without any data nothing starts: that
// would be an empty phone.
func (a *App) bringPhone(ctx context.Context, own phoneStore) error {
	if err := own.BringPhone(ctx); err != nil || own.Coming() {
		return err
	}
	d, err := a.Store.Q.GetDevice(ctx, fleet.PhoneID)
	if err != nil || d.DataID == "" {
		return err
	}
	if err := a.Fleet.Start(ctx); err != nil && !errors.Is(err, fleet.ErrComing) {
		return err
	}
	return nil
}

// bringApp orders an app back from its copy on the owner's word for this one. service.ErrSettles means that it has to be asked
// again. An answer whose copy is not known yet is kept: the app is among the arriving ones as soon as the copies of its place
// were read, and the clock brings those.
func (a *App) bringApp(ctx context.Context, own lostStore, m appBringer, app string) error {
	if a.mayBring(ctx, own, app, true) != wordFree {
		return service.ErrSettles
	}
	c, comes, err := a.copyOfLost(ctx, own, app)
	if err != nil || c == "" {
		return err
	}
	if comes && a.sharedFirst(ctx, own, m, app) {
		return nil
	}
	_, err = m.BringBack(ctx, app, c)
	switch {
	case errors.Is(err, serverapps.ErrThere), comes && passes(err):
		return nil
	case passes(err):
		return service.ErrSettles
	case err != nil:
		return serverapps.AdoptedError(err)
	}
	return nil
}

// bringInTurn goes on with one app of the lost server until it is back.
func (a *App) bringInTurn(ctx context.Context, own turnStore, m appBringer, app string, ordered bool) (state, code string, err error) {
	last, err := a.lastBringing(ctx, app)
	switch {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return "", "", err
	case err == nil && last.Status == string(serverapps.JobRunning):
		return "comes", "", nil
	case err == nil && ordered && last.Status == string(serverapps.JobDone):
		return "back", "", own.AppArrived(app)
	case err == nil && ordered:
		return "failed", last.Code, nil
	}
	if a.mayBring(ctx, own, app, true) != wordFree {
		return "waits", "", nil
	}
	known, err := own.LeftApp(ctx, app)
	switch {
	case err != nil:
		return "", "", err
	case known == backup.LeftNone:
		return "none", "", nil
	}
	if a.sharedFirst(ctx, own, m, app) {
		return "waits", "", nil
	}
	id, _, err := a.copyOfLost(ctx, own, app)
	if err != nil && !errors.Is(err, machines.ErrStore) {
		return "", "", err
	}
	if id == "" {
		return "waits", "", nil
	}
	_, err = m.BringBack(ctx, app, id)
	switch {
	case errors.Is(err, serverapps.ErrThere):
		return "back", "", own.AppArrived(app)
	case passes(err):
		return "waits", "", nil
	case err != nil:
		a.Log.Warn("an app of the lost server does not come back", "app", app, "error", err)
		return "failed", "other", nil
	}
	return "comes", "", nil
}

// lastBringing leaves out what sets up an app that is back already.
func (a *App) lastBringing(ctx context.Context, app string) (db.ServerJob, error) {
	all, err := a.Store.Q.ServerJobsOf(ctx, "app:"+app)
	if err != nil {
		return db.ServerJob{}, err
	}
	for _, j := range all {
		if j.Kind != string(serverapps.Arrange) {
			return j, nil
		}
	}
	return db.ServerJob{}, sql.ErrNoRows
}

// placesRead says that each place of the lost server was read or cannot be. Until then a newer copy than the known one may
// come to light.
func (a *App) placesRead(ctx context.Context, own lostStore) (bool, error) {
	all, err := own.Places(ctx)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(all.Suggested, func(p backup.BackupPlace) bool { return p.Looks }) {
		return false, nil
	}
	if !slices.ContainsFunc(all.Suggested, func(p backup.BackupPlace) bool { return p.Error == "" }) {
		return true, nil
	}
	if !a.machines.places.TryLock() {
		return false, nil
	}
	defer a.machines.places.Unlock()
	a.acceptPlaces(ctx, own)
	return true, nil
}

// liesNowhere is a copy that was made right before Popcan moved here and stayed on the disk of the other server.
func liesNowhere(c backup.AppCopy) bool {
	return c.Status == "done" && !slices.ContainsFunc(c.Places, func(s backup.BackupSpot) bool { return s.State != "waiting" && s.State != "failed" })
}

func copyAge(ctx context.Context, own lostStore, app string) (int64, error) {
	s, err := own.AppCopies(ctx, app)
	if err != nil {
		return 0, err
	}
	for _, c := range s.Copies {
		if c.Status == "done" && !liesNowhere(c) {
			return c.Created, nil
		}
	}
	return 0, nil
}

// appWord is what the owner said about an app of the lost server.
type appWord int

const (
	wordFree appWord = iota
	wordNone
	wordLeft
)

// appWord is for the clock, which leaves alone what waits for its turn elsewhere.
func (a *App) appWord(ctx context.Context, app string) appWord {
	if s := a.machines.service; s != nil && s.Brings(app) {
		return wordNone
	}
	return a.mayBring(ctx, a.Surfaces.Own, app, false)
}

// mayBring is asked by every way to a copy of the lost server right before it: the clock, the button and the answer for one
// app. Whether something newer lies elsewhere is Held, which every order for an app asks once more. accepts says that the
// owner gave his word that the lost server is off, so its places may be taken over.
func (a *App) mayBring(ctx context.Context, own lostStore, app string, accepts bool) appWord {
	if a.serverAppHeld(ctx, app) {
		return wordNone
	}
	if s := a.machines.service; s != nil {
		t, err := s.Taking(ctx)
		if err != nil {
			return wordNone
		}
		if slices.ContainsFunc(t.Things, func(f machines.MainFinding) bool {
			return f.Kind == thingOfApp && f.ID == app && f.Fate == "missing" && f.Answer == "leave"
		}) {
			return wordLeft
		}
	}
	read, err := a.placesSettled(ctx, own)
	if accepts {
		read, err = a.placesRead(ctx, own)
	}
	if err != nil || !read {
		return wordNone
	}
	return wordFree
}

// placesSettled says that nobody takes the places of the lost server over now: the next one may have a newer copy.
func (a *App) placesSettled(ctx context.Context, own lostStore) (bool, error) {
	if !a.machines.places.TryLock() {
		return false, nil
	}
	a.machines.places.Unlock()
	all, err := own.Places(ctx)
	return err == nil && !slices.ContainsFunc(all.Suggested, func(p backup.BackupPlace) bool { return p.Looks }), err
}

// passes says that the clock tries again soon.
func passes(err error) bool {
	return errors.Is(err, run.ErrUnavailable) || errors.Is(err, serverapps.ErrUnavailable) || errors.Is(err, serverapps.ErrBusy)
}

// copyOfLost is the newest copy of an app, and whether the clock would bring it too. It is empty while the places of the lost
// server are being accepted or read. ErrStore is left for a server without any place but its own.
func (a *App) copyOfLost(ctx context.Context, own lostStore, app string) (id string, comes bool, err error) {
	if id, comes, err = knownCopy(ctx, own, app); err != nil || id != "" {
		return id, comes, err
	}
	if !a.machines.places.TryLock() {
		return "", false, nil
	}
	a.acceptPlaces(ctx, own)
	a.machines.places.Unlock()
	if id, comes, err = knownCopy(ctx, own, app); err != nil || id != "" {
		return id, comes, err
	}
	all, err := own.Places(ctx)
	if err != nil {
		return "", false, err
	}
	if !slices.ContainsFunc(all.Items, func(p backup.BackupPlace) bool { return p.ID != places.Here }) {
		return "", false, machines.ErrStore
	}
	return "", false, nil
}

func knownCopy(ctx context.Context, own lostStore, app string) (id string, comes bool, _ error) {
	if id, comes := own.ArrivingApps(ctx)[app]; comes {
		return id, true, nil
	}
	s, err := own.AppCopies(ctx, app)
	if err != nil {
		return "", false, err
	}
	for _, c := range s.Copies {
		if c.Status == "done" && !liesNowhere(c) {
			return c.ID, false, nil
		}
	}
	return "", false, nil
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
