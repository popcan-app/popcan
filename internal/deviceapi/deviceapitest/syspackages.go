package deviceapitest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const maxSystemPackages = 32

type SystemState struct {
	Packages   []deviceapi.SystemPackage
	Disabled   bool
	Signatures deviceapi.SignatureState
	APKs       map[string]deviceapi.Package
	Boots      int
	Staged     int
}

func (s *Server) uploadedPackage(id string) deviceapi.Package {
	if p, ok := s.st.System.APKs[s.sums[id]]; ok {
		p.Enabled = true
		return p
	}
	pkg := "com.example." + strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r
		}
		return -1
	}, strings.ToLower(id))
	return deviceapi.Package{Package: pkg, VersionName: "1.0", VersionCode: 1, Enabled: true}
}

func (s *Server) markUpdatedOnData(pkg string) {
	for i, p := range s.st.System.Packages {
		if p.Package == pkg && p.State == "active" {
			s.st.System.Packages[i].UpdatedOnData = true
		}
	}
}

func (s *Server) rebootRequired() bool {
	return slices.ContainsFunc(s.st.System.Packages, func(p deviceapi.SystemPackage) bool { return p.State != "active" })
}

func (s *Server) stageSystem(c *Call, id string, apk deviceapi.Package) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.st.Features, deviceapi.FeatureSystemPackages) {
		return nil, &deviceapi.Error{Code: "unsupported"}
	}
	if apk.Package == "android" || apk.Package == SystemApp {
		return nil, &deviceapi.Error{Code: "blocked"}
	}
	i := slices.IndexFunc(s.st.System.Packages, func(p deviceapi.SystemPackage) bool { return p.Package == apk.Package })
	if i < 0 && len(s.st.System.Packages) >= maxSystemPackages {
		return nil, &deviceapi.Error{Code: "storage"}
	}
	s.st.System.Staged++
	sp := deviceapi.SystemPackage{ID: fmt.Sprintf("sys-%d", s.st.System.Staged), Package: apk.Package, State: "pending-install", VersionCode: apk.VersionCode, VersionName: apk.VersionName, Files: 1, Bytes: 1}
	if i < 0 {
		s.st.System.Packages = append(s.st.System.Packages, sp)
	} else {
		s.st.System.Packages[i] = sp
	}
	c.After(func() {
		s.Emit("packages.installed", map[string]any{"id": id, "package": apk.Package, "format": "apk", "versionCode": apk.VersionCode, "versionName": apk.VersionName, "splits": []string{}, "ms": 10, "target": deviceapi.TargetSystem, "systemId": sp.ID, "rebootRequired": true})
	})
	return map[string]any{"id": id, "queued": 0}, nil
}

func (s *Server) boot() {
	s.mu.Lock()
	defer s.mu.Unlock()
	sys := &s.st.System
	kept := sys.Packages[:0:0]
	for _, p := range sys.Packages {
		switch {
		case sys.Disabled:
			s.st.Packages = slices.DeleteFunc(s.st.Packages, func(x deviceapi.Package) bool { return x.Package == p.Package })
			kept = append(kept, p)
		case p.State == "pending-remove":
			s.st.Packages = slices.DeleteFunc(s.st.Packages, func(x deviceapi.Package) bool { return x.Package == p.Package })
			s.st.Apps = slices.DeleteFunc(s.st.Apps, func(x deviceapi.App) bool { return x.Package == p.Package })
		default:
			p.State, p.Privileged, p.UpdatedOnData = "active", true, false
			s.st.Packages = slices.DeleteFunc(s.st.Packages, func(x deviceapi.Package) bool { return x.Package == p.Package })
			s.st.Packages = append(s.st.Packages, deviceapi.Package{Package: p.Package, VersionName: p.VersionName, VersionCode: p.VersionCode, System: true, Enabled: true})
			kept = append(kept, p)
		}
	}
	sys.Packages = kept
	sig := &sys.Signatures
	sig.Active = sig.Available && sig.Enabled
	sig.RestartRequired = false
	sys.Boots++
}

func (s *Server) installedPackage(pkg string) bool {
	return slices.ContainsFunc(s.st.Packages, func(p deviceapi.Package) bool { return p.Package == pkg })
}

func (s *Server) signatureState() deviceapi.SignatureState {
	sig := s.st.System.Signatures
	sig.RestartRequired = sig.Enabled != sig.Active
	sig.Packages = slices.Clone(sig.Packages)
	for i, p := range sig.Packages {
		in := s.installedPackage(p.Package)
		sig.Packages[i].Installed = &in
	}
	if sig.Packages == nil {
		sig.Packages = []deviceapi.SignaturePackage{}
	}
	return sig
}

func (s *Server) chooseSignature(pkg string, granted bool) {
	sig := &s.st.System.Signatures
	i := slices.IndexFunc(sig.Packages, func(p deviceapi.SignaturePackage) bool { return p.Package == pkg })
	if i < 0 {
		sig.Packages = append(sig.Packages, deviceapi.SignaturePackage{Package: pkg, Requested: true, Declared: true})
		i = len(sig.Packages) - 1
	}
	sig.Packages[i].Chosen, sig.Packages[i].Granted = granted, granted
}

func (s *Server) systemHandlers() {
	gate := func(feature string, h Handler) Handler {
		return func(c *Call) (any, error) {
			if !s.has(feature) {
				return nil, &deviceapi.Error{Code: "unknown_method"}
			}
			return h(c)
		}
	}
	type ref struct {
		Package  string   `json:"package"`
		Enabled  bool     `json:"enabled"`
		Packages []string `json:"packages"`
	}
	s.handlers["packages.system.list"] = gate(deviceapi.FeatureSystemPackages, func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		ps := slices.Clone(s.st.System.Packages)
		if ps == nil {
			ps = []deviceapi.SystemPackage{}
		}
		return map[string]any{"packages": ps, "rebootRequired": s.rebootRequired(), "disabled": s.st.System.Disabled}, nil
	})
	s.handlers["packages.system.remove"] = gate(deviceapi.FeatureSystemPackages, func(c *Call) (any, error) {
		var p ref
		if err := decode(c, &p); err != nil || p.Package == "" {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		sys := &s.st.System
		i := slices.IndexFunc(sys.Packages, func(x deviceapi.SystemPackage) bool { return x.Package == p.Package })
		if i < 0 {
			return nil, notFound()
		}
		state := "pending-remove"
		if sys.Packages[i].State == "pending-install" {
			state = "dropped"
			sys.Packages = slices.Delete(sys.Packages, i, i+1)
		} else {
			sys.Packages[i].UpdatedOnData = false
			sys.Packages[i].State = state
		}
		return map[string]any{"package": p.Package, "state": state, "rebootRequired": s.rebootRequired()}, nil
	})
	sigs := func(f func(p ref) error) Handler {
		return gate(deviceapi.FeatureSignatures, func(c *Call) (any, error) {
			var p ref
			if err := decode(c, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if !s.st.System.Signatures.Available {
				return nil, &deviceapi.Error{Code: "unsupported"}
			}
			if err := f(p); err != nil {
				return nil, err
			}
			st := s.signatureState()
			c.After(func() { s.Emit("signatures.changed", st) })
			return st, nil
		})
	}
	s.handlers["signatures.state"] = gate(deviceapi.FeatureSignatures, func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.signatureState(), nil
	})
	s.handlers["signatures.set"] = sigs(func(p ref) error {
		sig := &s.st.System.Signatures
		if !p.Enabled {
			sig.Enabled = false
			for i := range sig.Packages {
				sig.Packages[i].Chosen, sig.Packages[i].Granted = false, false
			}
			return nil
		}
		for _, pkg := range p.Packages {
			if !s.installedPackage(pkg) {
				return notFound()
			}
		}
		sig.Enabled = true
		for _, pkg := range p.Packages {
			s.chooseSignature(pkg, true)
		}
		return nil
	})
	one := func(granted bool) func(p ref) error {
		return func(p ref) error {
			if !s.st.System.Signatures.Enabled {
				return &deviceapi.Error{Code: "rejected"}
			}
			if !s.installedPackage(p.Package) {
				return notFound()
			}
			s.chooseSignature(p.Package, granted)
			return nil
		}
	}
	s.handlers["signatures.grant"] = sigs(one(true))
	s.handlers["signatures.revoke"] = sigs(one(false))
}
