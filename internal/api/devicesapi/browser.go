package devicesapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

type Browsers interface {
	OpenWindow(ctx context.Context, device string, display int, url string, newWindow bool) (deviceapi.BrowserWindow, bool, error)
	CloseWindow(ctx context.Context, device string, display int) error
}

type BrowserOpened struct {
	Display int  `json:"display"`
	TaskID  int  `json:"taskId"`
	Created bool `json:"created" doc:"Whether the display had no Chromium window and got a new one"`
	Watched bool `json:"watched" doc:"Whether Popcan reopens this window at the same URL when it goes by itself"`
}

func (h *Handler) registerBrowser(s *api.Server) {
	path := "/api/v1/devices/{id}/displays/{display}/browser"
	api.Register(s, op("devices-browser-open", http.MethodPost, path, "Open a URL in the display's Chromium window", scopeWrite),
		func(ctx context.Context, in *struct {
			DisplayPath
			Body struct {
				URL       string `json:"url" minLength:"1" maxLength:"2048" doc:"An http or https URL"`
				NewWindow bool   `json:"newWindow,omitempty" doc:"Open another window even if the display has one"`
			}
		},
		) (*struct{ Body BrowserOpened }, error) {
			if h.browsers == nil {
				return nil, huma.Error501NotImplemented("browser windows are not wired")
			}
			h.m.Touch(in.ID)
			ctx, cancel := context.WithTimeout(ctx, callWait)
			defer cancel()
			w, watched, err := h.browsers.OpenWindow(ctx, in.ID, in.Display, in.Body.URL, in.Body.NewWindow)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body BrowserOpened }{Body: BrowserOpened{Display: w.Display, TaskID: w.TaskID, Created: w.Created, Watched: watched}}, nil
		})
	api.Register(s, op("devices-browser-close", http.MethodDelete, path, "Close the display's Chromium window", scopeWrite),
		func(ctx context.Context, in *DisplayPath) (*Empty, error) {
			if h.browsers == nil {
				return nil, huma.Error501NotImplemented("browser windows are not wired")
			}
			h.m.Touch(in.ID)
			ctx, cancel := context.WithTimeout(ctx, callWait)
			defer cancel()
			return &Empty{}, Err(h.browsers.CloseWindow(ctx, in.ID, in.Display))
		})
}
