package deviceapitest

import (
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func (s *Server) installed(pkg string) bool {
	return slices.ContainsFunc(s.st.Packages, func(p deviceapi.Package) bool { return p.Package == pkg }) ||
		slices.ContainsFunc(s.st.Apps, func(a deviceapi.App) bool { return a.Package == pkg })
}

func (s *Server) installedFor(pkg string, user int) bool {
	if user == 0 {
		return s.installed(pkg)
	}
	return slices.ContainsFunc(s.st.Packages, func(p deviceapi.Package) bool { return p.Package == pkg && slices.Contains(p.Users, user) })
}

func (s *Server) startStorage() *bool {
	ok := s.st.StorageFails == 0
	if !ok {
		s.st.StorageFails--
	}
	return &ok
}

func (s *Server) closeApp(c *Call) (any, error) {
	var p struct {
		Package string `json:"package"`
		User    int    `json:"user"`
		Watched []int  `json:"watched"`
	}
	if err := decode(c, &p); err != nil || p.Package == "" || slices.ContainsFunc(p.Watched, func(d int) bool { return d < 0 }) {
		return nil, bad()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Package == deviceapi.SystemApp || p.Package == "org.chromium.chrome" && p.User == 0 {
		return nil, &deviceapi.Error{Code: "rejected"}
	}
	if !s.installedFor(p.Package, p.User) {
		return nil, notFound()
	}
	target := deviceapi.FormatAppTarget(p.Package, p.User)
	s.st.CloseCalls = append(s.st.CloseCalls, target)
	kept := s.st.Kept[target]
	for _, d := range p.Watched {
		if t, ok := deviceapi.Foreground(s.st.Tasks, d); ok && t.User == p.User && (t.Package == p.Package || strings.HasPrefix(t.Top, p.Package+"/")) {
			kept = deviceapi.KeptFront
		}
	}
	if kept != "" {
		return map[string]any{"package": p.Package, "user": p.User, "closed": false, "tasks": 0, "running": true, "kept": kept}, nil
	}
	before := len(s.st.Tasks)
	s.st.Tasks = slices.DeleteFunc(slices.Clone(s.st.Tasks), func(t deviceapi.Task) bool { return t.Package == p.Package && t.User == p.User })
	delete(s.st.Frozen, target)
	delete(s.st.Running, p.Package)
	return map[string]any{"package": p.Package, "user": p.User, "closed": true, "tasks": before - len(s.st.Tasks), "running": false}, nil
}

func (s *Server) appControl() {
	act := func(method string, f func(pkg string)) {
		s.handlers[method] = func(c *Call) (any, error) {
			var p struct {
				Package string `json:"package"`
				User    int    `json:"user"`
			}
			if err := decode(c, &p); err != nil || p.Package == "" || !deviceapi.ValidProfileUser(p.User) {
				return nil, bad()
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if !s.installedFor(p.Package, p.User) {
				return nil, notFound()
			}
			f(deviceapi.FormatAppTarget(p.Package, p.User))
			return map[string]string{"package": p.Package}, nil
		}
	}
	mark := func(pkg, what string) {
		if s.st.Cleared == nil {
			s.st.Cleared = map[string]string{}
		}
		s.st.Cleared[pkg] = what
	}
	act("apps.stop", func(pkg string) { delete(s.st.Running, pkg) })
	act("apps.clearData", func(pkg string) {
		delete(s.st.Running, pkg)
		mark(pkg, "data")
	})
	act("apps.clearCache", func(pkg string) { mark(pkg, "cache") })
	launch := s.handlers["display.launch"]
	s.handlers["display.launch"] = func(c *Call) (any, error) {
		out, err := launch(c)
		if err == nil {
			var p struct {
				Package string `json:"package"`
				User    int    `json:"user"`
				Display int    `json:"display"`
			}
			if decode(c, &p) == nil && p.Package != "" {
				s.mu.Lock()
				if s.st.Running == nil {
					s.st.Running = map[string]bool{}
				}
				s.st.Running[p.Package] = true
				end, ends := s.st.Ends[p.Package]
				tells := slices.Contains(s.st.Features, deviceapi.FeatureAppEnded)
				s.mu.Unlock()
				start := deviceapi.AppStarted{Package: p.Package, User: p.User, Display: p.Display}
				switch {
				case !tells || ends && end.Kind == "":
				case ends:
					end.AppStarted = start
					c.After(func() { s.Emit(deviceapi.EventAppEnded, end) })
				default:
					c.After(func() { s.Emit(deviceapi.EventAppStarted, start) })
				}
			}
		}
		return out, err
	}
	s.handlers["apps.running"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
			User    *int   `json:"user"`
		}
		_ = decode(c, &p)
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []deviceapi.Process{}
		if p.User != nil && *p.User > 0 {
			if s.st.Stopping[*p.User] > 0 {
				s.st.Stopping[*p.User]--
				out = append(out, deviceapi.Process{Process: "com.example.notes", PID: 900, UID: *p.User*100000 + 10071, Packages: []string{"com.example.notes"}})
			}
			return map[string]any{"processes": out}, nil
		}
		pid := 1000
		for _, a := range s.st.Apps {
			if !s.st.Running[a.Package] || (p.Package != "" && p.Package != a.Package) {
				continue
			}
			pid++
			out = append(out, deviceapi.Process{Process: a.Package, PID: pid, UID: 10000 + pid, Packages: []string{a.Package}, Importance: 100})
		}
		return map[string]any{"processes": out}, nil
	}
	s.handlers["apps.freeze"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
			User    int    `json:"user"`
			Frozen  *bool  `json:"frozen"`
		}
		if err := decode(c, &p); err != nil || p.Package == "" {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.installed(p.Package) {
			return nil, notFound()
		}
		fz := true
		if p.Frozen != nil {
			fz = *p.Frozen
		}
		if s.st.Frozen == nil {
			s.st.Frozen = map[string]bool{}
		}
		s.st.Frozen[deviceapi.FormatAppTarget(p.Package, p.User)] = fz
		return map[string]any{"package": p.Package, "user": p.User, "frozen": fz, "pids": []int{1001}}, nil
	}
	s.handlers["apps.close"] = s.closeApp
	s.handlers["profiles.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		ps := slices.Clone(s.st.Profiles)
		if len(ps) == 0 {
			ps = []deviceapi.AndroidProfile{{User: 0, Type: "owner", Name: "Owner", Running: true}}
		}
		return map[string]any{"profiles": ps}, nil
	}
	s.handlers["profiles.ensure"] = func(c *Call) (any, error) {
		var p struct {
			User int    `json:"user"`
			Name string `json:"name"`
		}
		if err := decode(c, &p); err != nil {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.st.Profiles) == 0 {
			s.st.Profiles = []deviceapi.AndroidProfile{{User: 0, Type: "owner", Name: "Owner", Running: true}}
		}
		if p.User > 0 {
			for i, pr := range s.st.Profiles {
				if pr.User == p.User {
					if s.st.Stopping[p.User] == 0 && !pr.Running {
						pr.Storage = s.startStorage()
					}
					pr.Running, pr.Created = true, false
					s.st.Profiles[i] = pr
					return pr, nil
				}
			}
			return nil, notFound()
		}
		if p.Name != "" {
			for _, pr := range s.st.Profiles {
				if pr.User > 0 && pr.Name == p.Name {
					pr.Created = false
					return pr, nil
				}
			}
		}
		next := 10
		for _, pr := range s.st.Profiles {
			if pr.User >= next {
				next = pr.User + 1
			}
		}
		pr := deviceapi.AndroidProfile{User: next, Type: "clone", Name: p.Name, Running: true, Created: true, Storage: s.startStorage()}
		s.st.Profiles = append(s.st.Profiles, pr)
		return pr, nil
	}
	s.handlers["profiles.stop"] = func(c *Call) (any, error) {
		var p struct {
			User int `json:"user"`
		}
		if err := decode(c, &p); err != nil || p.User <= 0 {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Profiles, func(pr deviceapi.AndroidProfile) bool { return pr.User == p.User })
		if i < 0 {
			return nil, notFound()
		}
		none := false
		s.st.Profiles[i].Running, s.st.Profiles[i].Storage = false, &none
		if s.st.Stopping == nil {
			s.st.Stopping = map[int]int{}
		}
		s.st.Stopping[p.User] = 2
		return map[string]any{"user": p.User, "stopped": true, "stoppedUsers": []int{p.User}}, nil
	}
	s.handlers["profiles.remove"] = func(c *Call) (any, error) {
		var p struct {
			User int `json:"user"`
		}
		if err := decode(c, &p); err != nil || p.User <= 0 {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Profiles, func(pr deviceapi.AndroidProfile) bool { return pr.User == p.User })
		if i < 0 {
			return nil, notFound()
		}
		s.st.Profiles = slices.Delete(s.st.Profiles, i, i+1)
		for j := range s.st.Packages {
			s.st.Packages[j].Users = slices.DeleteFunc(slices.Clone(s.st.Packages[j].Users), func(u int) bool { return u == p.User })
		}
		c.After(func() { s.netRemoveUser(p.User) })
		return map[string]any{"user": p.User, "removed": true}, nil
	}
	s.handlers["profiles.install"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
			User    int    `json:"user"`
		}
		if err := decode(c, &p); err != nil || p.Package == "" || p.User <= 0 {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.installed(p.Package) {
			return nil, notFound()
		}
		for j, x := range s.st.Packages {
			if x.Package == p.Package && !slices.Contains(x.Users, p.User) {
				s.st.Packages[j].Users = append(storeUsers(x), p.User)
			}
		}
		c.After(func() { s.netCopy(p.Package, p.User) })
		return p, nil
	}
}
