package deviceapitest

import (
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func (s *Server) installed(pkg string) bool {
	return slices.ContainsFunc(s.st.Packages, func(p deviceapi.Package) bool { return p.Package == pkg }) ||
		slices.ContainsFunc(s.st.Apps, func(a deviceapi.App) bool { return a.Package == pkg })
}

func (s *Server) appControl() {
	act := func(method string, f func(pkg string)) {
		s.handlers[method] = func(c *Call) (any, error) {
			var p struct {
				Package string `json:"package"`
			}
			if err := decode(c, &p); err != nil || p.Package == "" {
				return nil, bad()
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if !s.installed(p.Package) {
				return nil, notFound()
			}
			f(p.Package)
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
			}
			if decode(c, &p) == nil && p.Package != "" {
				s.mu.Lock()
				if s.st.Running == nil {
					s.st.Running = map[string]bool{}
				}
				s.st.Running[p.Package] = true
				s.mu.Unlock()
			}
		}
		return out, err
	}
	s.handlers["apps.running"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
		}
		_ = decode(c, &p)
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []deviceapi.Process{}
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
}
