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
	var list []deviceapi.App
	var ps []deviceapi.Package
	var storage *deviceapi.Storage
	users := map[int64]bool{}
	profiles := false
	if err := s.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		if list, err = c.Apps(ctx, true); err != nil {
			return err
		}
		if ps, err = c.Packages(ctx, false); err != nil {
			return err
		}
		if c.Hello().Has(deviceapi.FeatureProfiles) {
			if have, err := c.Profiles(ctx); err == nil {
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
		return err
	}
	if len(ps) == 0 {
		return nil
	}
	rows, err := s.o.Queries.AppFaceList(ctx)
	if err != nil {
		return err
	}
	known, packages := map[string]db.AppFace{}, map[string]bool{}
	for _, r := range rows {
		known[r.App] = r
	}
	labels := map[string]deviceapi.App{}
	for _, a := range list {
		if prev, ok := labels[a.Package]; !ok || prev.Hidden {
			labels[a.Package] = a
		}
	}
	for _, p := range ps {
		a, launches := labels[p.Package]
		old, was := known[p.Package]
		// An app that is turned off has no icon to start it with, so it stays because it was there or is not Android's own.
		if !deviceapi.ValidPackage(p.Package) || (!launches || a.Hidden) && (p.Enabled || p.System && !was) {
			continue
		}
		packages[p.Package] = true
		signers, err := json.Marshal(append([]string{}, p.Signers...))
		if err != nil {
			return err
		}
		in := db.AppFacePutParams{
			App: p.Package, Package: p.Package, Label: cmp.Or(textcap.Line(a.Label, 100), old.Label), VersionCode: p.VersionCode, VersionName: textcap.Line(p.VersionName, 64), Signers: string(signers),
			Installer: textcap.Line(p.Installer, 100), System: flag(p.System), Enabled: flag(p.Enabled), InstalledAt: p.FirstInstall, UpdatedAt: p.LastUpdate,
		}
		if was && old == (db.AppFace{
			App: in.App, Package: in.Package, Label: in.Label, VersionCode: in.VersionCode, VersionName: in.VersionName, Signers: in.Signers, Installer: in.Installer, System: in.System, Enabled: in.Enabled,
			InstalledAt: in.InstalledAt, UpdatedAt: in.UpdatedAt, Colour: old.Colour, ColourCode: old.ColourCode,
		}) {
			continue
		}
		if err := s.o.Queries.AppFacePut(ctx, in); err != nil {
			return err
		}
	}
	for _, r := range rows {
		if !packages[r.Package] || r.User > 0 && profiles && !users[r.User] {
			if err := s.o.Queries.AppFaceDrop(ctx, r.App); err != nil {
				return err
			}
		}
	}
	s.mu.Lock()
	s.storage, s.refreshed = storage, s.o.Now()
	s.mu.Unlock()
	s.colours(ctx)
	s.bell.ring()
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
	n, err := s.o.Queries.AppFaceCopy(ctx, db.AppFaceCopyParams{App: deviceapi.FormatAppTarget(pkg, user), Package: pkg, User: int64(user), InstalledAt: s.o.Now().UnixMilli()})
	if err == nil && n > 0 {
		s.bell.ring()
	}
}

// Removed forgets an app and its copies at once.
func (s *Service) Removed(ctx context.Context, pkg string) {
	if err := s.o.Queries.AppFaceDropPackage(ctx, pkg); err == nil {
		s.bell.ring()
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

// Installed are the packages of the phone's main user, as last seen.
func (s *Service) Installed(ctx context.Context) []deviceapi.Package {
	rows, err := s.o.Queries.AppFaceList(ctx)
	if err != nil {
		return nil
	}
	out := make([]deviceapi.Package, 0, len(rows))
	for _, r := range rows {
		if r.User == 0 {
			out = append(out, deviceapi.Package{Package: r.Package, VersionCode: r.VersionCode, VersionName: r.VersionName, Signers: signersOf(r.Signers), System: r.System != 0, Enabled: r.Enabled != 0})
		}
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
