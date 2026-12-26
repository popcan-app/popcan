package deviceapitest

import (
	"fmt"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

type BrowserTab struct {
	TaskID int    `json:"taskId"`
	URL    string `json:"url"`
	Slot   string `json:"slot,omitempty"`
}

func (s *Server) browserHandlers() {
	s.handlers["browser.open"] = func(c *Call) (any, error) {
		var p struct {
			Display   int    `json:"display"`
			URL       string `json:"url"`
			NewWindow bool   `json:"newWindow"`
			Slot      string `json:"slot"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if p.Slot != "" && !deviceapi.ValidBrowserSlot(p.Slot) {
			return nil, bad()
		}
		slot := p.Slot
		if slot == "" {
			slot = fmt.Sprintf("display_%d", p.Display)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.st.Browsers == nil {
			s.st.Browsers = map[int]BrowserTab{}
		}
		tab, ok := s.st.Browsers[p.Display]
		if s.st.BrowserFull && !ok {
			return nil, &deviceapi.Error{Code: "too_many_windows"}
		}
		created := !ok || p.NewWindow && !s.st.BrowserFull
		if created {
			s.browserTask++
			tab.TaskID = 98 + s.browserTask
		}
		tab.URL = p.URL
		tab.Slot = slot
		s.st.Browsers[p.Display] = tab
		return deviceapi.BrowserWindow{Display: p.Display, TaskID: tab.TaskID, Created: created, Slot: slot}, nil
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
