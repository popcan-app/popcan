package devicesapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

type Browsers interface {
	OpenWindow(ctx context.Context, display int, url string, newWindow bool, slot ...string) (deviceapi.BrowserWindow, bool, error)
	CloseWindow(ctx context.Context, display int) error
}

type BrowserOpened struct {
	Display int    `json:"display"`
	TaskID  int    `json:"taskId"`
	Created bool   `json:"created" doc:"Whether a new Chromium window was opened. False with newWindow means that Chromium takes no more and the newest window of the display got the address"`
	Watched bool   `json:"watched" doc:"Whether Popcan reopens this window at the same URL when it goes by itself"`
	Slot    string `json:"slot,omitempty" doc:"Chromium profile slot for this window"`
}

func (h *Handler) registerBrowser(s *api.Server) {
	path := "/api/v1/device/displays/{display}/browser"
	api.Register(s, op("devices-browser-open", http.MethodPost, path, "Open a URL in the display's Chromium window", scopeWrite),
		func(ctx context.Context, in *struct {
			DisplayPath
			Body struct {
				URL       string `json:"url" minLength:"1" maxLength:"2048" doc:"An http or https URL"`
				NewWindow bool   `json:"newWindow,omitempty" doc:"Open another window even if the display has one"`
				Slot      string `json:"slot,omitempty" maxLength:"32" pattern:"^[A-Za-z0-9_-]*$" doc:"Isolated Chromium profile slot (1-32 ASCII letters, digits, - or _); defaults to display_<id>"`
			}
		},
		) (*struct{ Body BrowserOpened }, error) {
			if h.browsers == nil {
				return nil, huma.Error501NotImplemented("browser windows are not wired")
			}
			h.m.Touch()
			ctx, cancel := context.WithTimeout(ctx, callWait)
			defer cancel()
			w, watched, err := h.browsers.OpenWindow(ctx, in.Display, in.Body.URL, in.Body.NewWindow, in.Body.Slot)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body BrowserOpened }{Body: BrowserOpened{Display: w.Display, TaskID: w.TaskID, Created: w.Created, Watched: watched, Slot: w.Slot}}, nil
		})
	api.Register(s, op("devices-browser-close", http.MethodDelete, path, "Close the display's Chromium window", scopeWrite),
		func(ctx context.Context, in *DisplayPath) (*Empty, error) {
			if h.browsers == nil {
				return nil, huma.Error501NotImplemented("browser windows are not wired")
			}
			h.m.Touch()
			ctx, cancel := context.WithTimeout(ctx, callWait)
			defer cancel()
			return &Empty{}, Err(h.browsers.CloseWindow(ctx, in.Display))
		})
}
