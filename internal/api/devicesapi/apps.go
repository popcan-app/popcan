package devicesapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

type PackagePath struct {
	Package string `path:"package" maxLength:"256" pattern:"^[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z0-9_]+)+$"`
}

func (h *Handler) registerApps(s *api.Server) {
	api.Register(s, op("devices-apps-list", http.MethodGet, "/api/v1/device/apps", "List launchable apps", scopeRead),
		func(ctx context.Context, in *struct {
			Hidden bool `query:"hidden"`
		},
		) (*known[[]deviceapi.App], error) {
			out, err := read(ctx, h, fmt.Sprint("apps ", in.Hidden), func(ctx context.Context, c *deviceapi.Client) ([]deviceapi.App, error) { return c.Apps(ctx, in.Hidden) })
			if err != nil {
				return nil, err
			}
			if out.Body == nil {
				out.Body = []deviceapi.App{}
			}
			return out, nil
		})

	icon := op("devices-apps-icon", http.MethodGet, "/api/v1/device/apps/{package}/icon", "Get an app icon", scopeRead)
	icon.Responses = map[string]*huma.Response{"200": {Description: "PNG icon", Content: map[string]*huma.MediaType{"image/png": {}}}}
	api.Register(s, icon, func(ctx context.Context, in *PackagePath) (*struct {
		ContentType  string `header:"Content-Type"`
		CacheControl string `header:"Cache-Control"`
		Body         []byte
	}, error,
	) {
		var png []byte
		err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
			var err error
			png, err = c.AppIcon(ctx, in.Package)
			return err
		})
		if err != nil {
			return nil, err
		}
		if _, err := deviceapi.PNGSize(png); err != nil {
			return nil, huma.Error502BadGateway("device sent an unreadable icon")
		}
		return &struct {
			ContentType  string `header:"Content-Type"`
			CacheControl string `header:"Cache-Control"`
			Body         []byte
		}{ContentType: "image/png", CacheControl: "private, max-age=300", Body: png}, nil
	})

	api.Register(s, op("devices-apps-launch", http.MethodPost, "/api/v1/device/apps/{package}/launch", "Launch an app on a display", scopeWrite),
		func(ctx context.Context, in *struct {
			PackagePath
			Body struct {
				Display  int    `json:"display" minimum:"0" maximum:"1000000"`
				User     int    `json:"user,omitempty" minimum:"0" maximum:"999"`
				Activity string `json:"activity,omitempty" maxLength:"256"`
				NewTask  bool   `json:"newTask,omitempty"`
			}
		},
		) (*struct {
			Body struct {
				Component string `json:"component"`
			}
		}, error,
		) {
			out := &struct {
				Body struct {
					Component string `json:"component"`
				}
			}{}
			if h.launched != nil {
				h.launched(ctx, deviceapi.FormatAppTarget(in.Package, in.Body.User))
			}
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out.Body.Component, err = c.Launch(ctx, deviceapi.LaunchRequest{Display: in.Body.Display, Package: in.Package, User: in.Body.User, Activity: in.Body.Activity, NewTask: in.Body.NewTask})
				return err
			})
			if err != nil {
				return nil, err
			}
			return out, nil
		})

	api.Register(s, op("devices-apps-stop", http.MethodPost, "/api/v1/device/apps/{package}/stop", "Force-stop an app", scopeWrite),
		func(ctx context.Context, in *struct {
			PackagePath
			User int `query:"user" minimum:"0" maximum:"999"`
		},
		) (*Empty, error) {
			return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return c.StopAppUser(ctx, in.Package, in.User) })
		})

	api.Register(s, op("devices-apps-freeze", http.MethodPost, "/api/v1/device/apps/{package}/freeze", "Freeze or unfreeze an app for a profile", scopeWrite),
		func(ctx context.Context, in *struct {
			PackagePath
			User int `query:"user" minimum:"0" maximum:"999"`
			Body struct {
				Frozen bool `json:"frozen"`
			}
		},
		) (*struct {
			Body struct {
				PIDs []int `json:"pids"`
			}
		}, error,
		) {
			var pids []int
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				if !c.Hello().Has(deviceapi.FeatureAppFreeze) {
					return huma.Error501NotImplemented("this device cannot freeze apps")
				}
				var err error
				pids, err = c.FreezeApp(ctx, in.Package, in.User, in.Body.Frozen)
				return err
			})
			if err != nil {
				return nil, err
			}
			if pids == nil {
				pids = []int{}
			}
			return &struct {
				Body struct {
					PIDs []int `json:"pids"`
				}
			}{Body: struct {
				PIDs []int `json:"pids"`
			}{PIDs: pids}}, nil
		})

	for _, a := range []struct {
		id, path, summary string
		f                 func(*deviceapi.Client, context.Context, string, int) error
	}{
		{"devices-apps-clear-data", "clear-data", "Delete an app's data", (*deviceapi.Client).ClearAppData},
		{"devices-apps-clear-cache", "clear-cache", "Delete an app's cache", (*deviceapi.Client).ClearAppCache},
	} {
		api.Register(s, op(a.id, http.MethodPost, "/api/v1/device/apps/{package}/"+a.path, a.summary, scopeWrite),
			func(ctx context.Context, in *struct {
				PackagePath
				User int `query:"user" minimum:"0" maximum:"999"`
			},
			) (*Empty, error) {
				return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return a.f(c, ctx, in.Package, in.User) })
			})
	}

	api.Register(s, op("devices-packages-list", http.MethodGet, "/api/v1/device/packages", "List installed packages", scopeRead),
		func(ctx context.Context, in *struct {
			ThirdParty bool `query:"thirdParty"`
		},
		) (*known[[]deviceapi.Package], error) {
			out, err := read(ctx, h, fmt.Sprint("packages ", in.ThirdParty), func(ctx context.Context, c *deviceapi.Client) ([]deviceapi.Package, error) {
				return c.Packages(ctx, in.ThirdParty)
			})
			if err != nil {
				return nil, err
			}
			if out.Body == nil {
				out.Body = []deviceapi.Package{}
			}
			return out, nil
		})

	api.Register(s, op("devices-packages-uninstall", http.MethodDelete, "/api/v1/device/packages/{package}", "Uninstall a package", scopeWrite),
		func(ctx context.Context, in *struct {
			PackagePath
			KeepData bool `query:"keepData"`
			User     int  `query:"user" minimum:"0" maximum:"999" doc:"An Android profile that loses the app while the others keep it; 0 removes it from every one"`
		},
		) (*Empty, error) {
			if in.User > 0 {
				err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return c.UninstallUser(ctx, in.Package, in.User) })
				if err == nil && h.switched != nil {
					h.switched(context.WithoutCancel(ctx))
				}
				return &Empty{}, err
			}
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return c.Uninstall(ctx, in.Package, in.KeepData) })
			if err == nil && h.uninstalled != nil {
				h.uninstalled(context.WithoutCancel(ctx), in.Package)
			}
			return &Empty{}, err
		})
}
