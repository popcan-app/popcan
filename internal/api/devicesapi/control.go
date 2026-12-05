package devicesapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

type DisplayPath struct {
	DeviceID
	Display int `path:"display" minimum:"0" maximum:"1000000"`
}

type Settings struct {
	Rotation *string             `json:"rotation,omitempty" enum:"auto,0,1,2,3"`
	Locales  *string             `json:"locales,omitempty" maxLength:"200" pattern:"^[A-Za-z0-9,_-]*$"`
	Timezone *string             `json:"timezone,omitempty" maxLength:"64" pattern:"^[A-Za-z0-9/_+-]+$"`
	Hour24   *bool               `json:"hour24,omitempty"`
	Theme    *deviceapi.Theme    `json:"theme,omitempty"`
	Airplane *bool               `json:"airplane,omitempty"`
	Wifi     *bool               `json:"wifi,omitempty"`
	Battery  *deviceapi.Battery  `json:"battery,omitempty"`
	Location *deviceapi.Location `json:"location,omitempty"`
	Reset    []string            `json:"reset,omitempty" maxItems:"2" enum:"battery,location"`
}

type NotificationPath struct {
	DeviceID
	Key string `path:"key" minLength:"1" maxLength:"512"`
}

type Health struct {
	Connected bool     `json:"connected"`
	Features  []string `json:"features"`
	Ready     bool     `json:"ready" doc:"The device finished booting: apps, packages, contacts, calendar and display launches answer at once"`
}

func unsupportedMain(display int, err error) error {
	if display == 0 && (deviceapi.Code(err) == "not_found" || deviceapi.Code(err) == "unsupported") {
		return huma.Error501NotImplemented("the main screen cannot be captured; create a Popcan display")
	}
	return err
}

func (h *Handler) registerControl(s *api.Server) {
	api.Register(s, op("devices-state", http.MethodGet, "/api/v1/devices/{id}/state", "Read the device state", scopeRead),
		func(ctx context.Context, in *DeviceID) (*struct{ Body deviceapi.DeviceState }, error) {
			var st deviceapi.DeviceState
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				st, err = c.State(ctx)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.DeviceState }{Body: st}, nil
		})
	api.Register(s, op("devices-settings", http.MethodPatch, "/api/v1/devices/{id}/settings", "Change device settings", scopeWrite),
		func(ctx context.Context, in *struct {
			DeviceID
			Body Settings
		},
		) (*Empty, error) {
			b := in.Body
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				steps := []func() error{}
				if b.Rotation != nil {
					steps = append(steps, func() error { return c.SetRotation(ctx, deviceapi.Rotation(*b.Rotation)) })
				}
				if b.Locales != nil {
					steps = append(steps, func() error { return c.SetLocale(ctx, *b.Locales) })
				}
				if b.Timezone != nil || b.Hour24 != nil {
					tz := ""
					if b.Timezone != nil {
						tz = *b.Timezone
					}
					steps = append(steps, func() error { return c.SetTime(ctx, tz, b.Hour24) })
				}
				if b.Theme != nil {
					steps = append(steps, func() error { return c.SetTheme(ctx, *b.Theme) })
				}
				if b.Airplane != nil || b.Wifi != nil {
					steps = append(steps, func() error { return c.SetNetwork(ctx, b.Airplane, b.Wifi) })
				}
				if b.Battery != nil {
					steps = append(steps, func() error { return c.SetBattery(ctx, *b.Battery) })
				}
				if b.Location != nil {
					steps = append(steps, func() error { return c.SetLocation(ctx, *b.Location) })
				}
				for _, r := range b.Reset {
					switch r {
					case "battery":
						steps = append(steps, func() error { return c.ResetBattery(ctx) })
					case "location":
						steps = append(steps, func() error { return c.ClearLocation(ctx) })
					}
				}
				for _, f := range steps {
					if err := f(); err != nil {
						return err
					}
				}
				return nil
			})
		})
	api.Register(s, op("devices-health", http.MethodGet, "/api/v1/devices/{id}/health", "Whether the server holds a live connection to the device", scopeRead),
		func(ctx context.Context, in *DeviceID) (*struct{ Body Health }, error) {
			d, err := h.m.Get(ctx, in.ID)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Health }{Body: Health{Connected: d.Connected, Ready: d.Ready, Features: d.Features}}, nil
		})

	registerList(s, h, "devices-displays-list", "/api/v1/devices/{id}/displays", "List displays", func(ctx context.Context, c *deviceapi.Client) ([]deviceapi.Display, error) {
		return c.Displays(ctx)
	})
	api.Register(s, op("devices-displays-create", http.MethodPost, "/api/v1/devices/{id}/displays", "Create a Popcan display", scopeWrite),
		func(ctx context.Context, in *struct {
			DeviceID
			Body struct {
				Width       int    `json:"width,omitempty" minimum:"0" maximum:"4096"`
				Height      int    `json:"height,omitempty" minimum:"0" maximum:"4096"`
				DPI         int    `json:"dpi,omitempty" minimum:"0" maximum:"1000"`
				Name        string `json:"name,omitempty" maxLength:"64"`
				Decorations bool   `json:"decorations,omitempty"`
			}
		},
		) (*struct{ Body deviceapi.Display }, error) {
			var d deviceapi.Display
			b := in.Body
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				d, err = c.CreateDisplay(ctx, deviceapi.DisplaySpec{Width: b.Width, Height: b.Height, DPI: b.DPI, Name: b.Name, Decorations: b.Decorations})
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.Display }{Body: d}, nil
		})
	api.Register(s, op("devices-displays-remove", http.MethodDelete, "/api/v1/devices/{id}/displays/{display}", "Remove a Popcan display", scopeWrite),
		func(ctx context.Context, in *DisplayPath) (*Empty, error) {
			if in.Display == 0 {
				return nil, huma.Error409Conflict("the main screen cannot be removed")
			}
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error { return c.RemoveDisplay(ctx, in.Display) })
		})

	shot := op("devices-screenshot", http.MethodGet, "/api/v1/devices/{id}/displays/{display}/screenshot", "Take a screenshot of a display", scopeRead)
	shot.Responses = map[string]*huma.Response{"200": {Description: "The frame", Content: map[string]*huma.MediaType{"image/png": {}, "image/jpeg": {}}}}
	api.Register(s, shot, func(ctx context.Context, in *struct {
		DisplayPath
		Format  string `query:"format" enum:"png,jpeg" default:"png"`
		MaxSize int    `query:"maxSize" minimum:"0" maximum:"4096"`
		Quality int    `query:"quality" minimum:"0" maximum:"100" default:"80"`
	},
	) (*struct {
		ContentType  string `header:"Content-Type"`
		CacheControl string `header:"Cache-Control"`
		Body         []byte
	}, error,
	) {
		var f deviceapi.Frame
		err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
			var err error
			f, err = c.Screenshot(ctx, in.Display, in.MaxSize)
			return unsupportedMain(in.Display, err)
		})
		if err != nil {
			return nil, Err(err)
		}
		ct, body := "image/png", f.PNG
		if in.Format == "jpeg" {
			j, err := deviceapi.ToJPEG(f.PNG, in.Quality)
			if err != nil {
				return nil, huma.Error502BadGateway("device sent an unreadable frame")
			}
			ct, body = "image/jpeg", j
		}
		return &struct {
			ContentType  string `header:"Content-Type"`
			CacheControl string `header:"Cache-Control"`
			Body         []byte
		}{ContentType: ct, CacheControl: "no-store", Body: body}, nil
	})

	api.Register(s, op("devices-input-tap", http.MethodPost, "/api/v1/devices/{id}/displays/{display}/tap", "Tap a point", scopeWrite),
		func(ctx context.Context, in *struct {
			DisplayPath
			Body struct {
				X    int  `json:"x" minimum:"0" maximum:"100000"`
				Y    int  `json:"y" minimum:"0" maximum:"100000"`
				Wait bool `json:"wait,omitempty"`
			}
		},
		) (*Empty, error) {
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				return c.Tap(ctx, in.Display, in.Body.X, in.Body.Y, in.Body.Wait)
			})
		})
	api.Register(s, op("devices-input-swipe", http.MethodPost, "/api/v1/devices/{id}/displays/{display}/swipe", "Swipe between two points", scopeWrite),
		func(ctx context.Context, in *struct {
			DisplayPath
			Body struct {
				X1   int  `json:"x1" minimum:"0" maximum:"100000"`
				Y1   int  `json:"y1" minimum:"0" maximum:"100000"`
				X2   int  `json:"x2" minimum:"0" maximum:"100000"`
				Y2   int  `json:"y2" minimum:"0" maximum:"100000"`
				MS   int  `json:"ms,omitempty" minimum:"0" maximum:"10000"`
				Wait bool `json:"wait,omitempty"`
			}
		},
		) (*Empty, error) {
			b := in.Body
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				return c.Swipe(ctx, deviceapi.Swipe{Display: in.Display, X1: b.X1, Y1: b.Y1, X2: b.X2, Y2: b.Y2, MS: b.MS, Wait: b.Wait})
			})
		})
	api.Register(s, op("devices-input-key", http.MethodPost, "/api/v1/devices/{id}/displays/{display}/key", "Press a key", scopeWrite),
		func(ctx context.Context, in *struct {
			DisplayPath
			Body struct {
				Code int  `json:"code" minimum:"1" maximum:"400" doc:"Android KEYCODE_* value"`
				Meta int  `json:"meta,omitempty" minimum:"0" maximum:"1048576"`
				Wait bool `json:"wait,omitempty"`
			}
		},
		) (*Empty, error) {
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				return c.Key(ctx, in.Display, in.Body.Code, in.Body.Meta, in.Body.Wait)
			})
		})
	api.Register(s, op("devices-input-text", http.MethodPost, "/api/v1/devices/{id}/text", "Type text into the focused field", scopeWrite),
		func(ctx context.Context, in *struct {
			DeviceID
			Body struct {
				Text string `json:"text" minLength:"1" maxLength:"65536"`
			}
		},
		) (*Empty, error) {
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error { return c.Commit(ctx, in.Body.Text) })
		})

	api.Register(s, op("devices-ui-tree", http.MethodGet, "/api/v1/devices/{id}/ui", "Read the accessibility tree", scopeRead),
		func(ctx context.Context, in *struct {
			DeviceID
			Display int  `query:"display" minimum:"-1" maximum:"1000000" default:"-1"`
			Compact bool `query:"compact"`
		},
		) (*struct{ Body deviceapi.Tree }, error) {
			var t deviceapi.Tree
			var disp *int
			if in.Display >= 0 {
				disp = &in.Display
			}
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				t, err = c.Tree(ctx, disp, in.Compact)
				return err
			})
			if err != nil {
				return nil, err
			}
			if t.Windows == nil {
				t.Windows = []deviceapi.Window{}
			}
			return &struct{ Body deviceapi.Tree }{Body: t}, nil
		})
	api.Register(s, op("devices-ui-find", http.MethodPost, "/api/v1/devices/{id}/ui/find", "Find elements by selector", scopeRead),
		func(ctx context.Context, in *struct {
			DeviceID
			Body struct {
				Selector deviceapi.Selector `json:"selector"`
				Limit    int                `json:"limit,omitempty" minimum:"0" maximum:"200"`
			}
		},
		) (*struct{ Body []deviceapi.Node }, error) {
			if err := in.Body.Selector.Validate(); err != nil {
				return nil, Err(err)
			}
			var out []deviceapi.Node
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.Find(ctx, in.Body.Selector, in.Body.Limit)
				return err
			})
			if err != nil {
				return nil, err
			}
			if out == nil {
				out = []deviceapi.Node{}
			}
			return &struct{ Body []deviceapi.Node }{Body: out}, nil
		})
	api.Register(s, op("devices-ui-act", http.MethodPost, "/api/v1/devices/{id}/ui/act", "Act on an element", scopeWrite),
		func(ctx context.Context, in *struct {
			DeviceID
			Body deviceapi.ActRequest
		},
		) (*struct{ Body deviceapi.ActResult }, error) {
			if err := in.Body.Validate(); err != nil {
				return nil, Err(err)
			}
			var r deviceapi.ActResult
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				r, err = c.Act(ctx, in.Body)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.ActResult }{Body: r}, nil
		})

	registerList(s, h, "devices-notifications-list", "/api/v1/devices/{id}/notifications", "List notifications", func(ctx context.Context, c *deviceapi.Client) ([]deviceapi.Notification, error) {
		return c.Notifications(ctx)
	})
	api.Register(s, op("devices-notifications-open", http.MethodPost, "/api/v1/devices/{id}/notifications/{key}/open", "Open a notification", scopeWrite),
		func(ctx context.Context, in *NotificationPath) (*Empty, error) {
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error { return c.OpenNotification(ctx, in.Key) })
		})
	api.Register(s, op("devices-notifications-action", http.MethodPost, "/api/v1/devices/{id}/notifications/{key}/action", "Run a notification action", scopeWrite),
		func(ctx context.Context, in *struct {
			NotificationPath
			Body struct {
				Index  int               `json:"index" minimum:"0" maximum:"16"`
				Inputs map[string]string `json:"inputs,omitempty" maxProperties:"8"`
			}
		},
		) (*Empty, error) {
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				return c.NotificationAction(ctx, in.Key, in.Body.Index, in.Body.Inputs)
			})
		})
	api.Register(s, op("devices-notifications-dismiss", http.MethodDelete, "/api/v1/devices/{id}/notifications/{key}", "Dismiss a notification", scopeWrite),
		func(ctx context.Context, in *NotificationPath) (*Empty, error) {
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error { return c.DismissNotification(ctx, in.Key, false) })
		})
	api.Register(s, op("devices-notifications-clear", http.MethodDelete, "/api/v1/devices/{id}/notifications", "Dismiss every clearable notification", scopeWrite),
		func(ctx context.Context, in *DeviceID) (*Empty, error) {
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error { return c.DismissNotification(ctx, "", true) })
		})
}
