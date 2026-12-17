package devicesapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

const installWait = 5 * time.Minute

type PackagePath struct {
	Package string `path:"package" maxLength:"256" pattern:"^[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z0-9_]+)+$"`
}

type InstallResult struct {
	Installed   bool   `json:"installed"`
	Package     string `json:"package,omitempty"`
	VersionCode int64  `json:"versionCode,omitempty"`
	VersionName string `json:"versionName,omitempty"`
	Code        string `json:"code,omitempty" doc:"Failure code from the device when not installed"`
}

func (h *Handler) registerApps(s *api.Server) {
	api.Register(s, op("devices-apps-list", http.MethodGet, "/api/v1/device/apps", "List launchable apps", scopeRead),
		func(ctx context.Context, in *struct {
			Hidden bool `query:"hidden"`
		},
		) (*struct{ Body []deviceapi.App }, error) {
			var out []deviceapi.App
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.Apps(ctx, in.Hidden)
				return err
			})
			if err != nil {
				return nil, err
			}
			if out == nil {
				out = []deviceapi.App{}
			}
			return &struct{ Body []deviceapi.App }{Body: out}, nil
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
		f                 func(*deviceapi.Client, context.Context, string) error
	}{
		{"devices-apps-clear-data", "clear-data", "Delete an app's data", (*deviceapi.Client).ClearAppData},
		{"devices-apps-clear-cache", "clear-cache", "Delete an app's cache", (*deviceapi.Client).ClearAppCache},
	} {
		api.Register(s, op(a.id, http.MethodPost, "/api/v1/device/apps/{package}/"+a.path, a.summary, scopeWrite),
			func(ctx context.Context, in *PackagePath) (*Empty, error) {
				return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return a.f(c, ctx, in.Package) })
			})
	}

	api.Register(s, op("devices-packages-list", http.MethodGet, "/api/v1/device/packages", "List installed packages", scopeRead),
		func(ctx context.Context, in *struct {
			ThirdParty bool `query:"thirdParty"`
		},
		) (*struct{ Body []deviceapi.Package }, error) {
			var out []deviceapi.Package
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.Packages(ctx, in.ThirdParty)
				return err
			})
			if err != nil {
				return nil, err
			}
			if out == nil {
				out = []deviceapi.Package{}
			}
			return &struct{ Body []deviceapi.Package }{Body: out}, nil
		})

	api.Register(s, op("devices-packages-install", http.MethodPost, "/api/v1/device/packages", "Install uploaded files and wait for the outcome", scopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Uploads   []string `json:"uploads" minItems:"1" maxItems:"64"`
				Splits    string   `json:"splits,omitempty" enum:"device,all"`
				Downgrade bool     `json:"downgrade,omitempty"`
			}
		},
		) (*struct{ Body InstallResult }, error) {
			for _, u := range in.Body.Uploads {
				if !deviceapi.ValidUploadID(u) || deviceapi.IsOwnUpload(u) {
					return nil, huma.Error422UnprocessableEntity("invalid upload id")
				}
			}
			r, err := h.install(ctx, deviceapi.InstallRequest{Uploads: in.Body.Uploads, Splits: in.Body.Splits, Downgrade: in.Body.Downgrade})
			if err != nil {
				return nil, err
			}
			return &struct{ Body InstallResult }{Body: r}, nil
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

func (h *Handler) install(ctx context.Context, req deviceapi.InstallRequest) (InstallResult, error) {
	events, cancel, err := h.m.Subscribe(ctx)
	if err != nil {
		return InstallResult{}, Err(err)
	}
	defer cancel()
	var job string
	if err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		job, err = c.Install(ctx, req)
		return err
	}); err != nil {
		return InstallResult{}, err
	}
	if job == "" {
		job = req.Uploads[0]
	}
	t := time.NewTimer(installWait)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return InstallResult{}, Err(ctx.Err())
		case <-t.C:
			return InstallResult{}, huma.Error504GatewayTimeout("install did not finish in time")
		case ev, ok := <-events:
			if !ok {
				return InstallResult{}, huma.Error502BadGateway("device connection lost during install")
			}
			if ev.Name != "packages.installed" && ev.Name != "packages.failed" {
				continue
			}
			o, err := deviceapi.DecodePackageOutcome(ev.Data)
			if err != nil || o.ID != job {
				continue
			}
			done := ev.Name == "packages.installed"
			r := InstallResult{Installed: done || o.Installed, Package: o.Package, VersionCode: o.VersionCode, VersionName: o.VersionName}
			if !done {
				r.Code = o.Code
			}
			return r, nil
		}
	}
}
