package extras

import (
	"context"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (s *Service) remember(name string, vs map[string]appupdates.Version) {
	s.mu.Lock()
	s.latest[name] = &latest{at: s.o.Now(), versions: vs}
	s.mu.Unlock()
}

func (s *Service) known(name string) (map[string]appupdates.Version, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.latest[name]
	stale := !ok || s.o.Now().Sub(l.at) >= indexFresh
	if stale && (!ok || !l.busy) && s.ctx.Err() == nil {
		if !ok {
			l = &latest{}
			s.latest[name] = l
		}
		l.busy = true
		x, _ := s.extra(name)
		s.wg.Go(func() { s.refresh(x) })
	}
	if !ok {
		return nil, false
	}
	return l.versions, l.versions != nil
}

func (s *Service) refresh(x Extra) {
	_, err := s.versions(x)
	if err != nil {
		s.mu.Lock()
		if l := s.latest[x.Name]; l != nil {
			l.busy, l.at = false, s.o.Now()
		}
		s.mu.Unlock()
	}
}

func (s *Service) Statuses(ctx context.Context) ([]Status, error) {
	d, err := s.o.Fleet.Get(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.o.Queries.DeviceExtraList(ctx, fleet.PhoneID)
	if err != nil {
		return nil, err
	}
	var f *facts
	if d.Ready {
		if got, err := s.read(ctx); err == nil {
			f = &got
		}
	}
	busy := s.busy()
	out := make([]Status, 0, len(s.cat))
	for _, x := range s.cat {
		st := Status{Name: x.Name, Warning: x.Warning, Packages: []PackageState{}, Problems: []string{}, State: StateUnknown}
		if i := slices.IndexFunc(rows, func(r db.DeviceExtra) bool { return r.Extra == x.Name }); i >= 0 {
			st.Want, st.Error, st.Consent = rows[i].Want, rows[i].Error, int(rows[i].Consent)
		}
		if f != nil {
			describe(&st, x, *f)
		}
		if vs, ok := s.known(x.Name); ok && st.VersionCode > 0 {
			if v := vs[x.Packages[0]]; v.VersionCode > st.VersionCode {
				st.Update = &Version{VersionName: v.VersionName, VersionCode: v.VersionCode}
			}
		}
		switch {
		case strings.HasPrefix(busy, x.Name+":"):
			st.State = StateInstalling
			if strings.HasSuffix(busy, ":"+WantRemove) {
				st.State = StateRemoving
			}
		case st.Want != "" && st.State == StateUnknown:
			st.State = StatePending
		}
		out = append(out, st)
	}
	return out, nil
}

func describe(st *Status, x Extra, f facts) {
	present := 0
	for _, pkg := range x.Packages {
		ps := PackageState{Package: pkg}
		if p, ok := f.pkgs[pkg]; ok {
			ps.Installed, ps.VersionName, ps.VersionCode = true, p.VersionName, p.VersionCode
		}
		if sp, ok := f.sys.Find(pkg); ok {
			ps.System, ps.UpdatedOnData = sp.State, sp.UpdatedOnData
			if !ps.Installed {
				ps.VersionName, ps.VersionCode = sp.VersionName, sp.VersionCode
			}
		}
		if ps.Installed || ps.System != "" {
			present++
		}
		st.Packages = append(st.Packages, ps)
	}
	if present == 0 {
		st.State = StateAbsent
		return
	}
	main := st.Packages[0]
	st.VersionName, st.VersionCode = main.VersionName, main.VersionCode
	problems := []string{}
	add := func(p string) {
		if !slices.Contains(problems, p) {
			problems = append(problems, p)
		}
	}
	restart := false
	for _, ps := range st.Packages {
		if !ps.Installed && ps.System == "" {
			add("missing")
		}
		if p, ok := f.pkgs[ps.Package]; ok && len(p.Signers) > 0 && !x.installedBy(p.Signers, x.Spoof && f.overridden(ps.Package)) {
			add("signer")
		}
		if !x.System {
			continue
		}
		sp, staged := f.sys.Find(ps.Package)
		switch {
		case !staged:
			add("notSystem")
		case sp.State != "active":
			restart = true
		case !sp.Privileged:
			add("notPrivileged")
		}
		if x.Spoof {
			if g, ok := f.sig.Find(ps.Package); ok && sp.State == "active" && !g.Granted {
				add("notGranted")
			}
		}
	}
	for pkg := range x.Access {
		if len(f.access[pkg]) > 0 {
			add("access")
		}
	}
	if x.System && f.sys.Disabled {
		add("systemDisabled")
	}
	if x.Spoof {
		switch {
		case f.sig.RestartRequired:
			restart = true
		case !f.sig.Active:
			add("signatureOff")
		}
	}
	st.Problems = problems
	switch {
	case restart && !slices.Contains(problems, "missing"):
		st.State = StateNeedsRestart
	case len(problems) > 0:
		st.State = StateBroken
	default:
		st.State = StateInstalled
	}
}
