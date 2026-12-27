package deviceapitest

import (
	"fmt"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

type BrowserTab struct {
	TaskID  int    `json:"taskId"`
	URL     string `json:"url"`
	Session string `json:"session,omitempty"`
}

func (s *Server) browserHandlers() {
	s.handlers["browser.open"] = func(c *Call) (any, error) {
		var p struct {
			Display   int    `json:"display"`
			URL       string `json:"url"`
			NewWindow bool   `json:"newWindow"`
			Session   string `json:"session"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if p.Session != "" && !deviceapi.ValidBrowserSession(p.Session) {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.st.Browsers == nil {
			s.st.Browsers = map[int]BrowserTab{}
		}
		tab, ok := s.st.Browsers[p.Display]
		if p.Session != "" {
			s.session(p.Session)
		}
		if s.st.BrowserFull && !ok {
			return nil, &deviceapi.Error{Code: "too_many_windows"}
		}
		created := !ok || p.NewWindow && !s.st.BrowserFull
		if created {
			s.browserTask++
			tab.TaskID = 98 + s.browserTask
		}
		tab.URL = p.URL
		tab.Session = p.Session
		s.st.Browsers[p.Display] = tab
		return deviceapi.BrowserWindow{Display: p.Display, TaskID: tab.TaskID, Created: created, Session: p.Session}, nil
	}
	s.handlers["browser.close"] = func(c *Call) (any, error) {
		var p struct {
			Display int `json:"display"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		tab, ok := s.st.Browsers[p.Display]
		delete(s.st.Browsers, p.Display)
		s.mu.Unlock()
		if ok {
			c.After(func() { s.emitBrowserClosed(p.Display, tab.TaskID, "closed") })
		}
		return nil, nil
	}
	s.handlers["browser.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []deviceapi.BrowserWindow{}
		for _, d := range slices.Sorted(maps.Keys(s.st.Browsers)) {
			out = append(out, deviceapi.BrowserWindow{Display: d, TaskID: s.st.Browsers[d].TaskID, Routed: true})
		}
		return map[string]any{"windows": out}, nil
	}
}

func (s *Server) BrowserGone(display int) {
	s.mu.Lock()
	tab, ok := s.st.Browsers[display]
	delete(s.st.Browsers, display)
	s.mu.Unlock()
	if ok {
		s.emitBrowserClosed(display, tab.TaskID, "gone")
	}
}

func (s *Server) emitBrowserClosed(display, taskID int, reason string) {
	s.mu.Lock()
	on := slices.Contains(s.st.Features, deviceapi.FeatureBrowserClosed)
	s.mu.Unlock()
	if on {
		s.Emit("browser.closed", map[string]any{"display": display, "taskId": taskID, "reason": reason})
	}
}

// session is made by the first page in it, as the browser does. The caller holds the lock.
func (s *Server) session(name string) *deviceapi.BrowserSession {
	if s.st.BrowserSessions == nil {
		s.st.BrowserSessions = map[string]*deviceapi.BrowserSession{}
	}
	x := s.st.BrowserSessions[name]
	if x == nil {
		x = &deviceapi.BrowserSession{Name: name, Bytes: 4096, Sites: []string{}}
		s.st.BrowserSessions[name] = x
	}
	return x
}

func (s *Server) sessionHandlers() {
	s.handlers["browser.sessions.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.session("")
		out := []deviceapi.BrowserSession{}
		for _, n := range slices.Sorted(maps.Keys(s.st.BrowserSessions)) {
			x := *s.st.BrowserSessions[n]
			x.Pages = []deviceapi.SessionPage{}
			for _, d := range slices.Sorted(maps.Keys(s.st.Browsers)) {
				if tab := s.st.Browsers[d]; tab.Session == n {
					x.Pages = append(x.Pages, deviceapi.SessionPage{ID: fmt.Sprintf("chrome_devtools_remote/T%d", tab.TaskID), URL: tab.URL, Title: "Page", Display: &d})
				}
			}
			out = append(out, x)
		}
		return out, nil
	}
	s.handlers["browser.sessions.clear"] = func(c *Call) (any, error) {
		var p struct {
			Name string `json:"name"`
			Site string `json:"site"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.st.BrowserSessions[p.Name]; !ok && p.Name != "" {
			return nil, &deviceapi.Error{Code: "not_found"}
		}
		x := s.session(p.Name)
		x.Sites = slices.DeleteFunc(slices.Clone(x.Sites), func(h string) bool { return p.Site == "" || h == p.Site })
		return nil, nil
	}
	s.handlers["browser.sessions.remove"] = func(c *Call) (any, error) {
		var p struct {
			Names []string `json:"names"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if slices.Contains(p.Names, "") || slices.Contains(p.Names, deviceapi.SharedBrowser) {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, n := range p.Names {
			delete(s.st.BrowserSessions, n)
			maps.DeleteFunc(s.st.Browsers, func(_ int, tab BrowserTab) bool { return tab.Session == n })
		}
		return p.Names, nil
	}
}
