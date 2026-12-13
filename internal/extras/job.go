package extras

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	readyPoll   = 500 * time.Millisecond
	installWait = 10 * time.Minute
)

var (
	errNotReady    = errors.New("extras: device not ready")
	errSource      = errors.New("extras: source unavailable")
	errDownload    = errors.New("extras: download failed")
	errChecksum    = errors.New("extras: checksum mismatch")
	errInstall     = errors.New("extras: install failed")
	errSignatures  = errors.New("extras: signature override failed")
	errUnsupported = errors.New("extras: the device image cannot do this")
	errRestart     = errors.New("extras: restart failed")
	errRemove      = errors.New("extras: remove failed")
	errBackup      = errors.New("extras: backup before the update failed")
	errDevice      = errors.New("extras: the device did not answer")
	errIndexSigner = errors.New("extras: the source lists no version by the pinned signer")
)

type signerError struct {
	pkg     string
	signers []string
}

func (e *signerError) Error() string { return ErrSigner.Error() }

func (e *signerError) Unwrap() error { return ErrSigner }

func errorCode(err error) string {
	for _, c := range []struct {
		err  error
		code string
	}{
		{ErrSigner, "signer"},
		{errIndexSigner, "sourceSigner"},
		{errSource, "source"},
		{errDownload, "download"},
		{errChecksum, "checksum"},
		{errInstall, "install"},
		{errSignatures, "signatures"},
		{errUnsupported, "unsupported"},
		{errRestart, "restart"},
		{errRemove, "remove"},
		{errBackup, "backup"},
		{context.DeadlineExceeded, "timeout"},
	} {
		if errors.Is(err, c.err) {
			return c.code
		}
	}
	if err != nil {
		return "failed"
	}
	return ""
}

type facts struct {
	pkgs     map[string]deviceapi.Package
	features []string
	sys      deviceapi.SystemPackages
	sig      deviceapi.SignatureState
	access   map[string][]deviceapi.AppAccessSet
}

func (f facts) has(feature string) bool { return slices.Contains(f.features, feature) }

func (f facts) overridden(pkg string) bool {
	g, ok := f.sig.Find(pkg)
	return ok && g.Granted && f.sig.Active
}

func (s *Service) read(ctx context.Context, device string) (facts, error) {
	var f facts
	err := s.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		f.features = c.Hello().Features
		ps, err := c.Packages(ctx, false)
		if err != nil {
			return err
		}
		f.pkgs = map[string]deviceapi.Package{}
		for _, p := range ps {
			f.pkgs[p.Package] = p
		}
		if f.has(deviceapi.FeatureSystemPackages) {
			if f.sys, err = c.SystemPackages(ctx); err != nil {
				return err
			}
		}
		if f.has(deviceapi.FeatureSignatures) {
			if f.sig, err = c.Signatures(ctx); err != nil {
				return err
			}
		}
		f.access, err = s.access(ctx, device, c, f.pkgs)
		return err
	})
	return f, err
}

func (s *Service) waitReady(ctx context.Context, device string) error {
	ctx, cancel := context.WithTimeout(ctx, s.o.ReadyWait)
	defer cancel()
	t := time.NewTicker(s.o.ReadyPoll)
	defer t.Stop()
	for {
		d, err := s.o.Fleet.Get(ctx, device)
		if err == nil && d.Ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return errNotReady
		case <-t.C:
		}
	}
}

func (s *Service) restart(ctx context.Context, device string) error {
	if err := s.o.Fleet.Restart(ctx, device); err != nil {
		return errRestart
	}
	return s.waitReady(ctx, device)
}

func pick(vs []appupdates.Version, x Extra) (appupdates.Version, bool) {
	for _, v := range vs {
		if slices.ContainsFunc(v.Signers, x.listedBy) {
			return v, true
		}
	}
	return appupdates.Version{}, false
}

func (s *Service) versions(x Extra) (map[string]appupdates.Version, error) {
	got, err, _ := s.index.Do(x.Name, func() (any, error) {
		wanted := map[string]bool{}
		for _, p := range x.Packages {
			wanted[p] = true
		}
		idx, err := s.o.Repos.Index(s.ctx, x.Repo, wanted)
		if err != nil {
			return nil, errSource
		}
		out := map[string]appupdates.Version{}
		for _, p := range x.Packages {
			if len(idx[p]) == 0 {
				return nil, errSource
			}
			v, ok := pick(idx[p], x)
			if !ok {
				return nil, errIndexSigner
			}
			out[p] = v
		}
		s.remember(x.Name, out)
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return got.(map[string]appupdates.Version), nil
}

func (s *Service) fresh(x Extra) (map[string]appupdates.Version, error) {
	s.mu.Lock()
	l := s.latest[x.Name]
	ok := l != nil && l.versions != nil && s.o.Now().Sub(l.at) < indexFresh
	s.mu.Unlock()
	if ok {
		return l.versions, nil
	}
	return s.versions(x)
}

func (s *Service) forget(name string) {
	s.mu.Lock()
	if l := s.latest[name]; l != nil && !l.busy {
		l.at = time.Time{}
	}
	s.mu.Unlock()
}

func (s *Service) run(ctx context.Context, device string, x Extra, want string) error {
	if err := s.waitReady(ctx, device); err != nil {
		return err
	}
	if want == WantRemove {
		return s.remove(ctx, device, x)
	}
	return s.install(ctx, device, x, want == WantUpdate)
}

func (s *Service) install(ctx context.Context, device string, x Extra, update bool) error {
	f, err := s.read(ctx, device)
	if err != nil {
		return errDevice
	}
	if x.System && !f.has(deviceapi.FeatureSystemPackages) || x.Spoof && !f.has(deviceapi.FeatureSignatures) || !f.has(deviceapi.FeaturePackageSigners) {
		return errUnsupported
	}
	vs, err := s.fresh(x)
	if err != nil {
		if update || downloads(f, x) {
			return err
		}
		vs = nil
	}
	type step struct {
		pkg, target string
	}
	var steps []step
	replaces := false
	for _, pkg := range x.Packages {
		target, ok := plan(f, x, pkg, vs[pkg], update)
		if !ok {
			continue
		}
		steps = append(steps, step{pkg, target})
		_, installed := f.pkgs[pkg]
		replaces = replaces || installed && target == deviceapi.TargetUser
	}
	if replaces && s.o.BeforeUpdate != nil {
		if err := s.o.BeforeUpdate(ctx, device, "app:"+x.Packages[0]); err != nil {
			return errBackup
		}
	}
	for _, st := range steps {
		if err := s.put(ctx, device, vs[st.pkg], x, st.target); err != nil {
			if errors.Is(err, errChecksum) || errors.Is(err, errDownload) {
				s.forget(x.Name)
			}
			return err
		}
	}
	if x.System {
		if f, err = s.read(ctx, device); err != nil {
			return errDevice
		}
		if pendingFor(f.sys, x.Packages) {
			if err := s.restart(ctx, device); err != nil {
				return err
			}
		}
	}
	if x.Spoof {
		if err := s.spoof(ctx, device, x); err != nil {
			return err
		}
	}
	s.after(ctx, device, x)
	return nil
}

func plan(f facts, x Extra, pkg string, v appupdates.Version, update bool) (string, bool) {
	p, installed := f.pkgs[pkg]
	if x.System {
		sp, staged := f.sys.Find(pkg)
		switch {
		case !staged || sp.State == "pending-remove":
			return deviceapi.TargetSystem, true
		case sp.State == "pending-install":
			return deviceapi.TargetSystem, sp.VersionCode < v.VersionCode
		case update && installed && p.VersionCode < v.VersionCode:
			return deviceapi.TargetUser, true
		}
		return "", false
	}
	if !installed || update && p.VersionCode < v.VersionCode {
		return deviceapi.TargetUser, true
	}
	return "", false
}

func downloads(f facts, x Extra) bool {
	for _, pkg := range x.Packages {
		if _, ok := plan(f, x, pkg, appupdates.Version{}, false); ok {
			return true
		}
	}
	return false
}

func pendingFor(sys deviceapi.SystemPackages, pkgs []string) bool {
	for _, p := range pkgs {
		if sp, ok := sys.Find(p); ok && sp.State != "active" {
			return true
		}
	}
	return false
}

func (s *Service) spoof(ctx context.Context, device string, x Extra) error {
	var sig deviceapi.SignatureState
	err := s.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		var err error
		if sig, err = c.Signatures(ctx); err != nil {
			return err
		}
		if !sig.Available {
			return errUnsupported
		}
		var missing []string
		for _, p := range x.Packages {
			if sp, ok := sig.Find(p); !ok || !sp.Chosen || !sp.Granted {
				missing = append(missing, p)
			}
		}
		if sig.Enabled {
			for _, p := range missing {
				if sig, err = c.GrantSignature(ctx, p); err != nil {
					return err
				}
			}
			return nil
		}
		chosen := slices.Clone(x.Packages)
		for _, p := range sig.Packages {
			if p.Chosen && installed(p) && !slices.Contains(chosen, p.Package) {
				chosen = append(chosen, p.Package)
			}
		}
		slices.Sort(chosen)
		sig, err = c.SetSignatures(ctx, true, chosen)
		return err
	})
	switch {
	case errors.Is(err, errUnsupported):
		return err
	case err != nil:
		return errSignatures
	case sig.RestartRequired:
		return s.restart(ctx, device)
	}
	return nil
}

func installed(p deviceapi.SignaturePackage) bool { return p.Installed == nil || *p.Installed }

func (s *Service) after(ctx context.Context, device string, x Extra) {
	_ = s.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		ps, err := c.Packages(ctx, false)
		if err != nil {
			return err
		}
		pkgs := map[string]deviceapi.Package{}
		for _, p := range ps {
			if _, ok := x.Access[p.Package]; ok {
				pkgs[p.Package] = p
			}
		}
		todo, err := s.access(ctx, device, c, pkgs)
		if err != nil {
			return err
		}
		for _, pkg := range slices.Sorted(maps.Keys(todo)) {
			for _, set := range todo[pkg] {
				if _, err := c.SetAppAccess(ctx, pkg, set); err != nil {
					s.o.Log.Warn("extra access not applied", "device", device, "extra", x.Name, "package", pkg, "err", err)
				}
			}
		}
		return nil
	})
}

func (s *Service) put(ctx context.Context, device string, v appupdates.Version, x Extra, target string) error {
	body, err := s.o.Repos.Fetch(ctx, x.Repo, v)
	if err != nil {
		return errDownload
	}
	defer body.Close()
	upload := "extra-" + v.SHA256[:16]
	res, err := s.o.Fleet.Upload(ctx, device, deviceapi.UploadHeader{ID: upload, Name: v.Package + ".apk", Size: v.Size}, body)
	if err != nil {
		return errDownload
	}
	discard := func() {
		_ = s.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error { return c.Discard(ctx, upload) })
	}
	if res.SHA256 != v.SHA256 || res.Size != v.Size {
		discard()
		return errChecksum
	}
	var info deviceapi.PackageInfo
	if err := s.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		var err error
		info, err = c.PackageInfo(ctx, upload)
		return err
	}); err != nil {
		discard()
		return errInstall
	}
	if info.Package != v.Package || !slices.Contains(info.Signers, x.Signer) {
		discard()
		return &signerError{pkg: info.Package, signers: info.Signers}
	}
	o, err := s.installUpload(ctx, device, deviceapi.InstallRequest{Uploads: []string{upload}, Target: target})
	if err != nil {
		return err
	}
	if o.Package != v.Package {
		return errInstall
	}
	return nil
}

func (s *Service) installUpload(ctx context.Context, device string, req deviceapi.InstallRequest) (deviceapi.PackageOutcome, error) {
	events, cancel, err := s.o.Fleet.Subscribe(ctx, device)
	if err != nil {
		return deviceapi.PackageOutcome{}, errDevice
	}
	defer cancel()
	var job string
	if err := s.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		var err error
		job, err = c.Install(ctx, req)
		return err
	}); err != nil {
		return deviceapi.PackageOutcome{}, errInstall
	}
	if job == "" {
		job = req.Uploads[0]
	}
	t := time.NewTimer(installWait)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return deviceapi.PackageOutcome{}, ctx.Err()
		case <-t.C:
			return deviceapi.PackageOutcome{}, context.DeadlineExceeded
		case ev, ok := <-events:
			if !ok {
				return deviceapi.PackageOutcome{}, errDevice
			}
			if ev.Name != "packages.installed" && ev.Name != "packages.failed" {
				continue
			}
			o, err := deviceapi.DecodePackageOutcome(ev.Data)
			if err != nil || o.ID != job {
				continue
			}
			if ev.Name == "packages.failed" {
				return o, errInstall
			}
			return o, nil
		}
	}
}

func (s *Service) remove(ctx context.Context, device string, x Extra) error {
	f, err := s.read(ctx, device)
	if err != nil {
		return errDevice
	}
	restart := false
	err = s.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		for _, pkg := range x.Packages {
			sp, staged := f.sys.Find(pkg)
			switch {
			case staged && sp.State != "pending-remove":
				r, err := c.RemoveSystemPackage(ctx, pkg)
				if err != nil {
					return err
				}
				restart = restart || r.RebootRequired
			case staged:
				restart = true
			default:
				if _, ok := f.pkgs[pkg]; ok {
					if err := c.Uninstall(ctx, pkg, false); err != nil && deviceapi.Code(err) != "not_found" {
						return err
					}
				}
			}
		}
		if !x.Spoof || !f.has(deviceapi.FeatureSignatures) || !f.sig.Available {
			return nil
		}
		others := false
		for _, p := range f.sig.Packages {
			if p.Chosen && installed(p) && !slices.Contains(x.Packages, p.Package) {
				others = true
			}
		}
		var sig deviceapi.SignatureState
		var err error
		if !others && f.sig.Enabled {
			sig, err = c.SetSignatures(ctx, false, nil)
		} else {
			sig = f.sig
			for _, p := range x.Packages {
				if sp, ok := f.sig.Find(p); ok && sp.Chosen {
					if sig, err = c.RevokeSignature(ctx, p); err != nil {
						break
					}
				}
			}
		}
		if err != nil {
			return err
		}
		restart = restart || sig.RestartRequired
		return nil
	})
	if err != nil {
		return errRemove
	}
	if restart {
		return s.restart(ctx, device)
	}
	return nil
}
