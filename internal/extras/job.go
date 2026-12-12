package extras

import (
	"context"
	"errors"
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
)

func errorCode(err error) string {
	for _, c := range []struct {
		err  error
		code string
	}{
		{ErrSigner, "signer"},
		{errSource, "source"},
		{errDownload, "download"},
		{errChecksum, "checksum"},
		{errInstall, "install"},
		{errSignatures, "signatures"},
		{errUnsupported, "unsupported"},
		{errRestart, "restart"},
		{errRemove, "remove"},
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
}

func (f facts) has(feature string) bool { return slices.Contains(f.features, feature) }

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
		return nil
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

func pick(vs []appupdates.Version, signer string) (appupdates.Version, bool) {
	for _, v := range vs {
		if slices.Contains(v.Signers, signer) {
			return v, true
		}
	}
	return appupdates.Version{}, false
}

func (s *Service) versions(ctx context.Context, x Extra) (map[string]appupdates.Version, error) {
	wanted := map[string]bool{}
	for _, p := range x.Packages {
		wanted[p] = true
	}
	idx, err := s.o.Repos.Index(ctx, x.Repo, wanted)
	if err != nil {
		return nil, errSource
	}
	out := map[string]appupdates.Version{}
	for _, p := range x.Packages {
		if len(idx[p]) == 0 {
			return nil, errSource
		}
		v, ok := pick(idx[p], x.Signer)
		if !ok {
			return nil, ErrSigner
		}
		out[p] = v
	}
	s.remember(x.Name, out)
	return out, nil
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
	vs, err := s.versions(ctx, x)
	if err != nil {
		return err
	}
	f, err := s.read(ctx, device)
	if err != nil {
		return errNotReady
	}
	if x.System && !f.has(deviceapi.FeatureSystemPackages) || x.Spoof && !f.has(deviceapi.FeatureSignatures) {
		return errUnsupported
	}
	for _, pkg := range x.Packages {
		v := vs[pkg]
		target, ok := plan(f, x, pkg, v, update)
		if !ok {
			continue
		}
		if err := s.put(ctx, device, v, x.Repo, target); err != nil {
			return err
		}
	}
	if x.System {
		if f, err = s.read(ctx, device); err != nil {
			return errNotReady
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
		missing := !sig.Enabled
		chosen := []string{}
		for _, p := range sig.Packages {
			if p.Chosen {
				chosen = append(chosen, p.Package)
			}
		}
		for _, p := range x.Packages {
			if sp, ok := sig.Find(p); !ok || !sp.Chosen || !sp.Granted {
				missing = true
			}
			if !slices.Contains(chosen, p) {
				chosen = append(chosen, p)
			}
		}
		if missing {
			slices.Sort(chosen)
			sig, err = c.SetSignatures(ctx, true, chosen)
		}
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

func (s *Service) after(ctx context.Context, device string, x Extra) {
	on := true
	_ = s.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		for _, p := range x.Battery {
			_, _ = c.SetAppAccess(ctx, p, deviceapi.AppAccessSet{Battery: "unrestricted"})
		}
		for _, p := range x.InstallUnknown {
			_, _ = c.SetAppAccess(ctx, p, deviceapi.AppAccessSet{InstallUnknown: &on})
		}
		return nil
	})
}

func (s *Service) put(ctx context.Context, device string, v appupdates.Version, repo, target string) error {
	body, err := s.o.Repos.Fetch(ctx, repo, v)
	if err != nil {
		return errDownload
	}
	defer body.Close()
	upload := "extra-" + v.SHA256[:16]
	res, err := s.o.Fleet.Upload(ctx, device, deviceapi.UploadHeader{ID: upload, Name: v.Package + ".apk", Size: v.Size}, body)
	if err != nil {
		return errDownload
	}
	if res.SHA256 != v.SHA256 || res.Size != v.Size {
		_ = s.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error { return c.Discard(ctx, upload) })
		return errChecksum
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
		return deviceapi.PackageOutcome{}, errNotReady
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
				return deviceapi.PackageOutcome{}, errNotReady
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
		return errNotReady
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
			if p.Chosen && !slices.Contains(x.Packages, p.Package) {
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
