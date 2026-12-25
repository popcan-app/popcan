package deviceapitest

import (
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const SystemApp = "app.popcan.system"

// What an app or its copy may do is kept under its name as deviceapi.FormatAppTarget writes it.
func (s *Server) permissionsOf(target string) deviceapi.AppPermissions {
	if p, ok := s.st.Permissions[target]; ok {
		return p
	}
	pkg, _, _ := strings.Cut(target, "@")
	return deviceapi.AppPermissions{
		Package: pkg,
		Permissions: []deviceapi.PermissionLevel{
			{Group: "camera", Level: "ask", Levels: []string{"allow", "use", "ask", "deny"}},
			{Group: "notifications", Level: "allow", Levels: []string{"allow", "deny"}},
			{Group: "location", Level: "use", Levels: []string{"allow", "use", "ask", "deny"}, Fixed: true},
		},
		NotRequested: []string{"contacts", "phone", "sms", "calendar", "mic", "files", "nearby"},
	}
}

func (s *Server) accessOf(target string) deviceapi.AppAccess {
	a, ok := s.st.Access[target]
	if !ok {
		pkg, _, _ := strings.Cut(target, "@")
		a = deviceapi.AppAccess{Package: pkg, Battery: "optimized", BackgroundData: true, VerifiedDomains: []string{"notes.example.com"}, OverlayRequested: true}
	}
	if slices.Contains(s.st.Features, deviceapi.FeatureLinkSelection) && a.Links == nil {
		on := a.OpenLinks && len(a.Domains) > 0 && len(a.VerifiedDomains)+len(a.SelectedDomains) == len(a.Domains)
		a.Links = &on
	}
	return a
}

// there says whether the user has the app. An image without users knows only the main one.
func (s *Server) there(pkg string, user int) bool {
	if user > 0 && slices.Contains(s.st.Features, deviceapi.FeatureAppUsers) {
		return s.installedFor(pkg, user)
	}
	return s.installed(pkg)
}

func (s *Server) appSettings() {
	type ref struct {
		Package        string `json:"package"`
		User           int    `json:"user"`
		Group          string `json:"group"`
		Level          string `json:"level"`
		Enabled        *bool  `json:"enabled"`
		Battery        string `json:"battery"`
		BackgroundData *bool  `json:"backgroundData"`
		Overlay        *bool  `json:"overlay"`
		InstallUnknown *bool  `json:"installUnknown"`
		OpenLinks      *bool  `json:"openLinks"`
		ExactAlarm     *bool  `json:"exactAlarm"`
		Hibernation    *bool  `json:"hibernation"`
		FullScreen     *bool  `json:"fullScreen"`
		AllFiles       *bool  `json:"allFiles"`
		Links          *bool  `json:"links"`
	}
	guard := func(feature string, f func(ref) (any, error)) Handler {
		return func(c *Call) (any, error) {
			var p ref
			if err := decode(c, &p); err != nil || p.Package == "" {
				return nil, bad()
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if !slices.Contains(s.st.Features, feature) {
				return nil, &deviceapi.Error{Code: "unknown_method"}
			}
			if !s.there(p.Package, p.User) && p.Package != SystemApp {
				return nil, notFound()
			}
			return f(p)
		}
	}
	rejected := &deviceapi.Error{Code: "rejected"}
	s.handlers["apps.permissions"] = guard(deviceapi.FeatureAppPermissions, func(p ref) (any, error) {
		return s.permissionsOf(deviceapi.FormatAppTarget(p.Package, p.User)), nil
	})
	s.handlers["apps.permissions.set"] = guard(deviceapi.FeatureAppPermissions, func(p ref) (any, error) {
		if p.Package == SystemApp {
			return nil, rejected
		}
		cur := s.permissionsOf(deviceapi.FormatAppTarget(p.Package, p.User))
		i := slices.IndexFunc(cur.Permissions, func(e deviceapi.PermissionLevel) bool { return e.Group == p.Group })
		switch {
		case i < 0:
			return nil, notFound()
		case cur.Permissions[i].Fixed:
			return nil, rejected
		case p.Level == deviceapi.PermissionDefault && !slices.Contains(s.st.Features, deviceapi.FeaturePermissionPolicy):
			return nil, bad()
		case p.Level != deviceapi.PermissionDefault && !slices.Contains(cur.Permissions[i].Levels, p.Level):
			return nil, bad()
		}
		cur.Permissions = slices.Clone(cur.Permissions)
		policy := slices.Contains(s.st.Features, deviceapi.FeaturePermissionPolicy)
		if p.Level == deviceapi.PermissionDefault {
			cur.Permissions[i].Origin = "popcan"
		} else {
			cur.Permissions[i].Level = p.Level
			if policy {
				cur.Permissions[i].Origin = "owner"
			}
		}
		if s.st.Permissions == nil {
			s.st.Permissions = map[string]deviceapi.AppPermissions{}
		}
		s.st.Permissions[deviceapi.FormatAppTarget(p.Package, p.User)] = cur
		return cur, nil
	})
	s.handlers["apps.enabled.set"] = guard(deviceapi.FeatureAppEnabled, func(p ref) (any, error) {
		if p.Enabled == nil {
			return nil, bad()
		}
		if p.Package == SystemApp {
			return nil, rejected
		}
		for i := range s.st.Packages {
			if s.st.Packages[i].Package == p.Package {
				s.st.Packages[i].Enabled = *p.Enabled
			}
		}
		return map[string]any{"package": p.Package, "enabled": *p.Enabled}, nil
	})
	s.handlers["apps.sizes"] = func(c *Call) (any, error) {
		var p struct {
			Packages []string `json:"packages"`
			User     int      `json:"user"`
		}
		if err := decode(c, &p); err != nil {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !slices.Contains(s.st.Features, deviceapi.FeatureAppSizes) {
			return nil, &deviceapi.Error{Code: "unknown_method"}
		}
		sizes := []deviceapi.AppSize{}
		for _, pkg := range p.Packages {
			if s.there(pkg, p.User) {
				sizes = append(sizes, deviceapi.AppSize{Package: pkg, App: 12 << 20, Data: int64(3+p.User) << 20, Cache: 1 << 20})
			}
		}
		return map[string]any{"sizes": sizes}, nil
	}
	s.handlers["apps.access"] = guard(deviceapi.FeatureAppAccess, func(p ref) (any, error) {
		return s.accessOf(deviceapi.FormatAppTarget(p.Package, p.User)), nil
	})
	s.handlers["apps.access.set"] = guard(deviceapi.FeatureAppAccess, func(p ref) (any, error) {
		if p.Package == SystemApp {
			return nil, rejected
		}
		a := s.accessOf(deviceapi.FormatAppTarget(p.Package, p.User))
		if p.Battery != "" {
			if !slices.Contains(deviceapi.BatteryModes, p.Battery) {
				return nil, bad()
			}
			a.Battery = p.Battery
		}
		if p.Overlay != nil && *p.Overlay && !a.OverlayRequested || p.InstallUnknown != nil && *p.InstallUnknown && !a.InstallUnknownRequested {
			return nil, rejected
		}
		set := func(dst *bool, v *bool) {
			if v != nil {
				*dst = *v
			}
		}
		set(&a.BackgroundData, p.BackgroundData)
		set(&a.Overlay, p.Overlay)
		set(&a.InstallUnknown, p.InstallUnknown)
		set(&a.OpenLinks, p.OpenLinks)
		if p.ExactAlarm != nil || p.Hibernation != nil || p.FullScreen != nil || p.AllFiles != nil {
			if !slices.Contains(s.st.Features, deviceapi.FeaturePermissionPolicy) {
				return nil, bad()
			}
			if p.ExactAlarm != nil && !a.ExactAlarmRequested || p.FullScreen != nil && !a.FullScreenRequested || p.AllFiles != nil && !a.AllFilesRequested {
				return nil, rejected
			}
			for _, x := range []struct {
				dst **bool
				v   *bool
			}{{&a.ExactAlarm, p.ExactAlarm}, {&a.Hibernation, p.Hibernation}, {&a.FullScreen, p.FullScreen}, {&a.AllFiles, p.AllFiles}} {
				if x.v != nil {
					v := *x.v
					*x.dst = &v
				}
			}
		}
		if p.Links != nil {
			if !slices.Contains(s.st.Features, deviceapi.FeatureLinkSelection) {
				return nil, bad()
			}
			if *p.Links && len(a.Domains) == 0 {
				return nil, rejected
			}
			a.SelectedDomains = []string{}
			if *p.Links {
				a.OpenLinks = true
				for _, d := range a.Domains {
					if !slices.Contains(a.VerifiedDomains, d) {
						a.SelectedDomains = append(a.SelectedDomains, d)
					}
				}
			}
		}
		if slices.Contains(s.st.Features, deviceapi.FeatureLinkSelection) {
			on := a.OpenLinks && len(a.Domains) > 0 && len(a.VerifiedDomains)+len(a.SelectedDomains) == len(a.Domains)
			a.Links = &on
		}
		if p.User == 0 && slices.Contains(s.st.Features, deviceapi.FeaturePermissionPolicy) {
			s.chooseAccess(p.Package, deviceapi.AccessChoice{ExactAlarm: p.ExactAlarm, Hibernation: p.Hibernation, FullScreen: p.FullScreen, AllFiles: p.AllFiles, Battery: p.Battery})
		}
		if s.st.Access == nil {
			s.st.Access = map[string]deviceapi.AppAccess{}
		}
		s.st.Access[deviceapi.FormatAppTarget(p.Package, p.User)] = a
		return a, nil
	})
	s.handlers["permissions.policy.get"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !slices.Contains(s.st.Features, deviceapi.FeaturePermissionPolicy) {
			return nil, &deviceapi.Error{Code: "unknown_method"}
		}
		return s.policy(), nil
	}
	s.handlers["permissions.policy.set"] = func(c *Call) (any, error) {
		var p deviceapi.PermissionPolicy
		if err := decode(c, &p); err != nil || !p.Valid() {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !slices.Contains(s.st.Features, deviceapi.FeaturePermissionPolicy) {
			return nil, &deviceapi.Error{Code: "unknown_method"}
		}
		s.st.Policy = &p
		s.st.PolicySets++
		return p, nil
	}
}

func (s *Server) policy() deviceapi.PermissionPolicy {
	if s.st.Policy == nil {
		return deviceapi.PermissionPolicy{Mode: "none", Special: slices.Clone(deviceapi.PermissionSpecials), Exclude: []string{}, Apps: map[string]map[string]string{}, Access: map[string]deviceapi.AccessChoice{}}
	}
	return *s.st.Policy
}

func (s *Server) chooseAccess(pkg string, c deviceapi.AccessChoice) {
	if c.Empty() {
		return
	}
	p := s.policy()
	access := maps.Clone(p.Access)
	if access == nil {
		access = map[string]deviceapi.AccessChoice{}
	}
	a := access[pkg]
	for _, x := range []struct{ dst, v **bool }{{&a.ExactAlarm, &c.ExactAlarm}, {&a.Hibernation, &c.Hibernation}, {&a.FullScreen, &c.FullScreen}, {&a.AllFiles, &c.AllFiles}} {
		if *x.v != nil {
			v := **x.v
			*x.dst = &v
		}
	}
	if c.Battery != "" {
		a.Battery = c.Battery
	}
	access[pkg] = a
	p.Access = access
	s.st.Policy = &p
}
