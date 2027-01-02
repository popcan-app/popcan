package devicesapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/signin"
)

type DisplayPath struct {
	Display int `path:"display" minimum:"0" maximum:"1000000"`
}

type Settings struct {
	Rotation *string             `json:"rotation,omitempty" enum:"auto,0,1,2,3"`
	Locales  *string             `json:"locales,omitempty" maxLength:"200" pattern:"^[A-Za-z0-9,_-]*$"`
	Timezone *string             `json:"timezone,omitempty" maxLength:"64" pattern:"^[A-Za-z0-9/_+-]+$" doc:"Stays until the server's own time zone is changed"`
	Hour24   *bool               `json:"hour24,omitempty"`
	Theme    *deviceapi.Theme    `json:"theme,omitempty"`
	Airplane *bool               `json:"airplane,omitempty"`
	Wifi     *bool               `json:"wifi,omitempty"`
	Battery  *deviceapi.Battery  `json:"battery,omitempty"`
	Location *deviceapi.Location `json:"location,omitempty"`
	Reset    []string            `json:"reset,omitempty" maxItems:"2" enum:"battery,location"`
}

type NotificationPath struct {
	Key  string `path:"key" minLength:"1" maxLength:"512"`
	User int    `query:"user" minimum:"0" maximum:"999" doc:"The user of the notification, when it has one"`
}

func unsupportedMain(display int, err error) error {
	if display == 0 && (deviceapi.Code(err) == "not_found" || deviceapi.Code(err) == "unsupported") {
		return huma.Error501NotImplemented("the main screen cannot be captured; create a Popcan display")
	}
	return err
}

type Touched struct {
	Status int
}

func touchOp(id, path, summary string) huma.Operation {
	o := op(id, http.MethodPost, path, summary, scopeWrite)
	o.Responses = map[string]*huma.Response{
		"202":     {Description: "Sent, and not known whether it has an effect, as always without `wait`: an app that opens or closes at that moment may lose it, which is not reported"},
		"204":     {Description: "It landed: only with `wait`"},
		"default": {Description: "Error", Content: map[string]*huma.MediaType{"application/problem+json": {Schema: &huma.Schema{Ref: "#/components/schemas/ErrorModel"}}}},
	}
	return o
}

func (h *Handler) touched(ctx context.Context, display int, wait bool, f func(context.Context, *deviceapi.Client) (bool, error)) (*Touched, error) {
	h.use(display)
	out := &Touched{Status: http.StatusAccepted}
	return out, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		pending, err := f(ctx, c)
		if wait && !pending {
			out.Status = http.StatusNoContent
		}
		if deviceapi.Code(err) == "rejected" {
			return huma.Error409Conflict(refused(wait))
		}
		return err
	})
}

func refused(wait bool) string {
	if wait {
		return "nothing on the display took it; look at the screen before trying again"
	}
	return "nothing on the display took it; send it with \"wait\": true, which waits for an app that is still opening and answers once it landed"
}

// use says that somebody works on a display by hand, before the phone is told.
func (h *Handler) use(display int) {
	if h.used != nil {
		h.used(display)
	}
}

func (h *Handler) registerControl(s *api.Server) {
	api.Register(s, op("devices-state", http.MethodGet, "/api/v1/device/state", "Read the device state", scopeRead),
		func(ctx context.Context, _ *Empty) (*known[deviceapi.DeviceState], error) {
			return read(ctx, h, "state", func(ctx context.Context, c *deviceapi.Client) (deviceapi.DeviceState, error) { return c.State(ctx) })
		})
	api.Register(s, op("devices-settings", http.MethodPatch, "/api/v1/device/settings", "Change device settings", scopeWrite),
		func(ctx context.Context, in *struct {
			Body Settings
		},
		) (*Empty, error) {
			b := in.Body
			return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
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
	registerList(s, h, "devices-displays-list", "/api/v1/device/displays", "List displays", func(ctx context.Context, c *deviceapi.Client) ([]deviceapi.Display, error) {
		return c.Displays(ctx)
	})
	api.Register(s, op("devices-displays-create", http.MethodPost, "/api/v1/device/displays", "Create a Popcan display", scopeWrite),
		func(ctx context.Context, in *struct {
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
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				d, err = c.CreateDisplay(ctx, deviceapi.DisplaySpec{Width: b.Width, Height: b.Height, DPI: b.DPI, Name: b.Name, Decorations: b.Decorations})
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.Display }{Body: d}, nil
		})
	api.Register(s, op("devices-displays-remove", http.MethodDelete, "/api/v1/device/displays/{display}", "Remove a Popcan display", scopeWrite),
		func(ctx context.Context, in *DisplayPath) (*Empty, error) {
			if in.Display == 0 {
				return nil, huma.Error409Conflict("the main screen cannot be removed")
			}
			return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return c.RemoveDisplay(ctx, in.Display) })
		})

	shot := op("devices-screenshot", http.MethodGet, "/api/v1/device/displays/{display}/screenshot", "Take a screenshot of a display", scopeRead)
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
		err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
			var err error
			f, err = h.hidden(ctx).Shot(ctx, c, in.Display, in.MaxSize)
			if errors.Is(err, signin.ErrUnsafe) {
				return huma.Error409Conflict("a secret Popcan typed may be on this screen and could not be blacked out")
			}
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

	api.Register(s, touchOp("devices-input-tap", "/api/v1/device/displays/{display}/tap", "Tap a point"),
		func(ctx context.Context, in *struct {
			DisplayPath
			Body struct {
				X    int  `json:"x" minimum:"0" maximum:"100000"`
				Y    int  `json:"y" minimum:"0" maximum:"100000"`
				Wait bool `json:"wait,omitempty"`
			}
		},
		) (*Touched, error) {
			return h.touched(ctx, in.Display, in.Body.Wait, func(ctx context.Context, c *deviceapi.Client) (bool, error) {
				return c.SendTap(ctx, in.Display, in.Body.X, in.Body.Y, in.Body.Wait)
			})
		})
	api.Register(s, touchOp("devices-input-swipe", "/api/v1/device/displays/{display}/swipe", "Swipe between two points"),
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
		) (*Touched, error) {
			b := in.Body
			return h.touched(ctx, in.Display, b.Wait, func(ctx context.Context, c *deviceapi.Client) (bool, error) {
				return c.SendSwipe(ctx, deviceapi.Swipe{Display: in.Display, X1: b.X1, Y1: b.Y1, X2: b.X2, Y2: b.Y2, MS: b.MS, Wait: b.Wait})
			})
		})
	api.Register(s, touchOp("devices-input-key", "/api/v1/device/displays/{display}/key", "Press a key"),
		func(ctx context.Context, in *struct {
			DisplayPath
			Body struct {
				Code int  `json:"code" minimum:"1" maximum:"400" doc:"Android KEYCODE_* value"`
				Meta int  `json:"meta,omitempty" minimum:"0" maximum:"1048576"`
				Wait bool `json:"wait,omitempty"`
			}
		},
		) (*Touched, error) {
			return h.touched(ctx, in.Display, in.Body.Wait, func(ctx context.Context, c *deviceapi.Client) (bool, error) {
				return false, c.Key(ctx, in.Display, in.Body.Code, in.Body.Meta, in.Body.Wait)
			})
		})
	api.Register(s, op("devices-input-text", http.MethodPost, "/api/v1/device/text", "Type text into the focused field", scopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Text    string `json:"text" minLength:"1" maxLength:"65536"`
				Display int    `json:"display,omitempty" minimum:"0" doc:"Where a program's text goes, the main screen without it. The owner's goes to the app that has the keyboard"`
			}
		},
		) (*Empty, error) {
			return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				return c.Commit(ctx, in.Body.Display, in.Body.Text)
			})
		})

	api.Register(s, op("devices-ui-tree", http.MethodGet, "/api/v1/device/ui", "Read the accessibility tree", scopeRead),
		func(ctx context.Context, in *struct {
			Display int  `query:"display" minimum:"-1" maximum:"1000000" default:"-1"`
			Compact bool `query:"compact"`
		},
		) (*struct{ Body deviceapi.Tree }, error) {
			var t deviceapi.Tree
			var disp *int
			if in.Display >= 0 {
				disp = &in.Display
			}
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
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
			return &struct{ Body deviceapi.Tree }{Body: h.hidden(ctx).Tree(t)}, nil
		})
	api.Register(s, op("devices-ui-find", http.MethodPost, "/api/v1/device/ui/find", "Find elements by selector", scopeRead),
		func(ctx context.Context, in *struct {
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
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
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
			return &struct{ Body []deviceapi.Node }{Body: h.hidden(ctx).Nodes(out, "")}, nil
		})
	api.Register(s, op("devices-ui-act", http.MethodPost, "/api/v1/device/ui/act", "Act on an element", scopeWrite),
		func(ctx context.Context, in *struct {
			Body deviceapi.ActRequest
		},
		) (*struct{ Body deviceapi.ActResult }, error) {
			if err := in.Body.Validate(); err != nil {
				return nil, Err(err)
			}
			if in.Body.Display != nil {
				h.use(*in.Body.Display)
			}
			var r deviceapi.ActResult
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				r, err = c.Act(ctx, in.Body)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.ActResult }{Body: r}, nil
		})

	api.Register(s, op("devices-notifications-list", http.MethodGet, "/api/v1/device/notifications", "List notifications", scopeRead),
		func(ctx context.Context, _ *Empty) (*known[[]deviceapi.Notification], error) {
			list, err := read(ctx, h, "notifications", h.notifications)
			if err != nil {
				return nil, err
			}
			if list.Body == nil {
				list.Body = []deviceapi.Notification{}
			}
			return list, nil
		})
	api.Register(s, op("devices-notifications-open", http.MethodPost, "/api/v1/device/notifications/{key}/open", "Open a notification", scopeWrite),
		func(ctx context.Context, in *NotificationPath) (*Empty, error) {
			h.use(0)
			return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				if h.launched != nil {
					list, err := c.Notifications(ctx)
					if err != nil {
						return err
					}
					for _, n := range list {
						if n.Key == in.Key && n.User == in.User {
							h.launched(ctx, deviceapi.FormatAppTarget(n.Package, n.User))
						}
					}
				}
				return c.OpenNotification(ctx, in.Key, in.User)
			})
		})
	api.Register(s, op("devices-notifications-action", http.MethodPost, "/api/v1/device/notifications/{key}/action", "Run a notification action", scopeWrite),
		func(ctx context.Context, in *struct {
			NotificationPath
			Body struct {
				Index  int               `json:"index" minimum:"0" maximum:"16"`
				Inputs map[string]string `json:"inputs,omitempty" maxProperties:"8"`
			}
		},
		) (*Empty, error) {
			return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				return c.NotificationAction(ctx, in.Key, in.User, in.Body.Index, in.Body.Inputs)
			})
		})
	api.Register(s, op("devices-notifications-dismiss", http.MethodDelete, "/api/v1/device/notifications/{key}", "Dismiss a notification", scopeWrite),
		func(ctx context.Context, in *NotificationPath) (*Empty, error) {
			return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				return c.DismissNotification(ctx, in.Key, in.User)
			})
		})
	api.Register(s, op("devices-notifications-clear", http.MethodDelete, "/api/v1/device/notifications", "Dismiss every clearable notification", scopeWrite),
		func(ctx context.Context, _ *Empty) (*Empty, error) {
			return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return c.DismissNotifications(ctx) })
		})
}

func (h *Handler) notifications(ctx context.Context, c *deviceapi.Client) ([]deviceapi.Notification, error) {
	list, err := c.Notifications(ctx)
	if p, _ := api.PrincipalFrom(ctx); err != nil || p.Kind == "owner" {
		return list, err
	}
	out := []deviceapi.Notification{}
	for _, n := range list {
		if h.notice == nil {
			break
		}
		if n, ok := h.notice(ctx, n); ok {
			out = append(out, n)
		}
	}
	return out, nil
}
