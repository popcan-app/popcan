package apps

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	coloursAtOnce = 300
	refreshLimit  = 20 * time.Second
	staleAfter    = 10 * time.Minute
	tryAgain      = 30 * time.Second
)

// Refresh reads which apps the phone has and keeps their names, versions and colours, so that the list is there while
// the phone sleeps.
func (s *Service) Refresh(ctx context.Context) error {
	if !s.o.Phone.Running() {
		return nil
	}
	s.reading.Lock()
	defer s.reading.Unlock()
	return s.refresh(ctx)
}

// mayTry keeps a phone that does not answer from being asked at every look at the list.
func (s *Service) mayTry() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := s.o.Now(); now.Sub(s.tried) >= tryAgain {
		s.tried = now
		return true
	}
	return false
}

func (s *Service) refreshStale(ctx context.Context) {
	if s.reading.TryLock() {
		defer s.reading.Unlock()
		_ = s.refresh(ctx)
	}
}

func (s *Service) refresh(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, refreshLimit)
	defer cancel()
	for {
		if stale, err := s.shelve(ctx); !stale {
			return err
		}
	}
}

// shelve is stale when an app came or went while the phone was read, so what it said may be from before that.
func (s *Service) shelve(ctx context.Context) (stale bool, err error) {
	s.shelving.Lock()
	came := s.came
	s.shelving.Unlock()
	var list []deviceapi.App
	var ps []deviceapi.Package
	var storage *deviceapi.Storage
	users := map[int64]bool{}
	profiles, every := false, false
	var unread error
	if err := s.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		if list, err = c.Apps(ctx, true); err != nil {
			return err
		}
		every = c.Hello().Has(deviceapi.FeaturePackageUsers)
		if ps, err = c.AllPackages(ctx, false); err != nil {
			return err
		}
		if c.Hello().Has(deviceapi.FeatureProfiles) {
			have, err := c.Profiles(ctx)
			if unread = err; err == nil {
				profiles = true
				for _, p := range have {
					users[int64(p.User)] = true
				}
			}
		}
		if c.Hello().Has(deviceapi.FeatureStorage) {
			if st, err := c.DeviceStorage(ctx); err == nil {
				storage = &st
			}
		}
		return nil
	}); err != nil {
		return false, err
	}
	if profiles && s.o.Profiles != nil {
		have := make([]int, 0, len(users))
		for u := range users {
			have = append(have, int(u))
		}
		s.o.Profiles(ctx, have)
	}
	if len(ps) == 0 {
		return false, unread
	}
	if stale, err := s.keep(ctx, came, list, ps, users, profiles, every); stale || err != nil {
		return stale, err
	}
	s.mu.Lock()
	s.storage, s.refreshed = storage, s.o.Now()
	s.mu.Unlock()
	s.colours(ctx)
	s.bell.Ring("")
	return false, unread
}

func (s *Service) keep(ctx context.Context, came int, list []deviceapi.App, ps []deviceapi.Package, users map[int64]bool, profiles, every bool) (stale bool, err error) {
	s.shelving.Lock()
	defer s.shelving.Unlock()
	if s.came != came {
		return true, nil
	}
	rows, err := s.o.Queries.AppFaceList(ctx)
	if err != nil {
		return false, err
	}
	known, packages := map[string]db.AppFace{}, map[string]bool{}
	for _, r := range rows {
		known[r.App] = r
	}
	copies, mains := map[string]bool{}, map[string]bool{}
	labels := map[string]deviceapi.App{}
	for _, a := range list {
		if prev, ok := labels[a.Package]; !ok || prev.Hidden {
			labels[a.Package] = a
		}
	}
	for _, p := range ps {
		a, launches := labels[p.Package]
		_, was := known[p.Package]
		// An app that is turned off has no icon to start it with, so it stays because it was there or is not Android's own. The
		// phone names the icons of its main user only.
		if !deviceapi.ValidPackage(p.Package) || p.In(0) && (!launches || a.Hidden) && (p.Enabled || p.System && !was) || !p.In(0) && p.System {
			continue
		}
		packages[p.Package], mains[p.Package] = true, p.In(0)
		if err := s.face(ctx, p, a.Label, known, copies, every); err != nil {
			return false, err
		}
	}
	for _, r := range rows {
		if !packages[r.Package] || r.User > 0 && profiles && !users[r.User] || r.User > 0 && every && !copies[r.App] || r.User == 0 && every && !mains[r.Package] {
			if err := s.o.Queries.AppFaceDrop(ctx, r.App); err != nil {
				return false, err
			}
		}
	}
	return false, nil
}

// face keeps a row for every Android profile that has the app.
func (s *Service) face(ctx context.Context, p deviceapi.Package, label string, known map[string]db.AppFace, copies map[string]bool, every bool) error {
	signers, err := json.Marshal(append([]string{}, p.Signers...))
	if err != nil {
		return err
	}
	users := p.Users
	if !every {
		users = []int{0}
	}
	for _, u := range users {
		app := deviceapi.FormatAppTarget(p.Package, u)
		old, was := known[app]
		if copies[app] = u > 0; u > 0 && p.System && !was {
			continue
		}
		in := db.AppFacePutParams{
			App: app, Package: p.Package, User: int64(u), Label: cmp.Or(textcap.Line(label, 100), old.Label), VersionCode: p.VersionCode, VersionName: textcap.Line(p.VersionName, 64), Signers: string(signers),
			Installer: textcap.Line(p.Installer, 100), System: flag(p.System), Enabled: flag(p.Enabled), InstalledAt: p.FirstInstall, UpdatedAt: p.LastUpdate,
		}
		if u > 0 && was {
			in.InstalledAt = old.InstalledAt
		}
		if was && old == (db.AppFace{
			App: in.App, Package: in.Package, User: in.User, Label: in.Label, VersionCode: in.VersionCode, VersionName: in.VersionName, Signers: in.Signers, Installer: in.Installer, System: in.System, Enabled: in.Enabled,
			InstalledAt: in.InstalledAt, UpdatedAt: in.UpdatedAt, Colour: old.Colour, ColourCode: old.ColourCode,
		}) {
			continue
		}
		if err := s.o.Queries.AppFacePut(ctx, in); err != nil {
			return err
		}
	}
	return nil
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) colours(ctx context.Context) {
	if s.o.Colour == nil {
		return
	}
	rows, err := s.o.Queries.AppFaceList(ctx)
	if err != nil {
		return
	}
	rows = slices.DeleteFunc(rows, func(r db.AppFace) bool { return r.User > 0 || r.ColourCode == r.VersionCode })
	for _, r := range rows[:min(len(rows), coloursAtOnce)] {
		var png []byte
		if err := s.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
			var err error
			png, err = c.AppIcon(ctx, r.Package)
			return err
		}); err != nil && deviceapi.Code(err) == "" {
			return
		}
		colour := ""
		if len(png) > 0 {
			colour = s.o.Colour(png)
		}
		if err := s.o.Queries.AppFaceColour(ctx, db.AppFaceColourParams{Colour: colour, ColourCode: r.VersionCode, App: r.App}); err != nil {
			return
		}
	}
}

// Copied remembers a copy of an app in an Android profile: the phone lists apps of its main user only.
func (s *Service) Copied(ctx context.Context, pkg string, user int) {
	if user <= 0 || !deviceapi.ValidPackage(pkg) {
		return
	}
	s.shelving.Lock()
	defer s.shelving.Unlock()
	s.came++
	n, err := s.o.Queries.AppFaceCopy(ctx, db.AppFaceCopyParams{App: deviceapi.FormatAppTarget(pkg, user), Package: pkg, User: int64(user), InstalledAt: s.o.Now().UnixMilli()})
	if err == nil && n > 0 {
		s.bell.Ring("")
	}
}

// Removed forgets an app and its copies at once.
func (s *Service) Removed(ctx context.Context, pkg string) {
	s.shelving.Lock()
	defer s.shelving.Unlock()
	s.came++
	if err := s.o.Queries.AppFaceDropPackage(ctx, pkg); err == nil {
		s.bell.Ring("")
	}
}

// Label is the name of an app as the phone shows it, or its package.
func (s *Service) Label(ctx context.Context, target string) string {
	pkg, _, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return target
	}
	r, err := s.o.Queries.AppFaceGet(ctx, pkg)
	if err != nil {
		return target
	}
	return cmp.Or(r.Label, target)
}

// Named gives an app the name its store has for it, when the phone does not tell one.
func (s *Service) Named(ctx context.Context, pkg, name string) {
	if name = textcap.Line(name, 100); name != "" {
		_ = s.o.Queries.AppFaceName(ctx, db.AppFaceNameParams{Label: name, Package: pkg})
	}
}

// Installed are the packages of the phone with the Android profiles that have them, as last seen.
func (s *Service) Installed(ctx context.Context) []deviceapi.Package {
	rows, err := s.o.Queries.AppFaceList(ctx)
	if err != nil {
		return nil
	}
	out := make([]deviceapi.Package, 0, len(rows))
	at := map[string]int{}
	for _, r := range rows {
		i, ok := at[r.Package]
		if !ok {
			i = len(out)
			at[r.Package] = i
			out = append(out, deviceapi.Package{Package: r.Package, VersionCode: r.VersionCode, VersionName: r.VersionName, Signers: signersOf(r.Signers), Installer: r.Installer, System: r.System != 0, Enabled: r.Enabled != 0})
		}
		out[i].Users = append(out[i].Users, int(r.User))
	}
	return out
}

func signersOf(raw string) []string {
	out := []string{}
	if json.Unmarshal([]byte(raw), &out) != nil || out == nil {
		return []string{}
	}
	return out
}
