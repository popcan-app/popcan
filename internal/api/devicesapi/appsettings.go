package devicesapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

// AppCopyPath names an app, or its copy in an Android profile.
type AppCopyPath struct {
	PackagePath
	User int `query:"user" minimum:"0" maximum:"999" doc:"The Android profile whose copy is meant; 0 is the main app. Images that keep no settings per copy answer 501"`
}

func (p AppCopyPath) target() string { return deviceapi.FormatAppTarget(p.Package, p.User) }

type PermissionPath struct {
	AppCopyPath
	Group string `path:"group" enum:"contacts,phone,sms,calendar,camera,mic,location,files,notifications,nearby,activity,sensors"`
}

func (h *Handler) registerAppSettings(s *api.Server) {
	base := "/api/v1/device/apps/{package}"
	api.Register(s, op("devices-apps-permissions", http.MethodGet, base+"/permissions", "Android permission levels of an app", scopeRead),
		func(ctx context.Context, in *AppCopyPath) (*struct{ Body deviceapi.AppPermissions }, error) {
			var out deviceapi.AppPermissions
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.AppPermissions(ctx, in.Package, in.User)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AppPermissions }{Body: out}, nil
		})
	api.Register(s, op("devices-apps-permissions-set", http.MethodPut, base+"/permissions/{group}", "Change one permission group of an app", scopeWrite),
		func(ctx context.Context, in *struct {
			PermissionPath
			Body struct {
				Level string `json:"level" enum:"allow,use,ask,deny,default" doc:"default drops the owner's choice and lets the permission policy decide; images without the policy reject it"`
			}
		},
		) (*struct{ Body deviceapi.AppPermissions }, error) {
			if in.Body.Level == deviceapi.PermissionDefault && !h.feature(ctx, deviceapi.FeaturePermissionPolicy) {
				return nil, huma.Error501NotImplemented("the device image has no permission policy")
			}
			var out deviceapi.AppPermissions
			call := func() error {
				return h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
					var err error
					out, err = c.SetAppPermission(ctx, in.Package, in.User, in.Group, in.Body.Level)
					return err
				})
			}
			if err := h.choose(call, func(call func() error) error {
				return h.perms.Choose(ctx, in.target(), in.Group, in.Body.Level, call)
			}); err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AppPermissions }{Body: out}, nil
		})
	api.Register(s, op("devices-apps-enabled-set", http.MethodPut, base+"/enabled", "Enable or disable an app", scopeWrite),
		func(ctx context.Context, in *struct {
			PackagePath
			Body struct {
				Enabled bool `json:"enabled"`
			}
		},
		) (*Empty, error) {
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				return c.SetAppEnabled(ctx, in.Package, in.Body.Enabled)
			})
			if err == nil && h.switched != nil {
				h.switched(context.WithoutCancel(ctx))
			}
			return &Empty{}, err
		})
	api.Register(s, op("devices-apps-size", http.MethodGet, base+"/size", "Bytes an app takes for its code, data and cache", scopeRead),
		func(ctx context.Context, in *AppCopyPath) (*struct{ Body deviceapi.AppSize }, error) {
			var out deviceapi.AppSize
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.AppSize(ctx, in.Package, in.User)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AppSize }{Body: out}, nil
		})
	api.Register(s, op("devices-apps-access", http.MethodGet, base+"/access", "Battery use, background data, overlay, unknown sources and links of an app", scopeRead),
		func(ctx context.Context, in *AppCopyPath) (*struct{ Body deviceapi.AppAccess }, error) {
			var out deviceapi.AppAccess
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.AppAccess(ctx, in.Package, in.User)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AppAccess }{Body: out}, nil
		})
	api.Register(s, op("devices-apps-access-set", http.MethodPatch, base+"/access", "Change the special access of an app", scopeWrite),
		func(ctx context.Context, in *struct {
			AppCopyPath
			Body deviceapi.AppAccessSet
		},
		) (*struct{ Body deviceapi.AppAccess }, error) {
			var out deviceapi.AppAccess
			call := func() error {
				return h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
					var err error
					out, err = c.SetAppAccess(ctx, in.Package, in.User, in.Body)
					return err
				})
			}
			if err := h.choose(call, func(call func() error) error {
				return h.perms.ChooseAccess(ctx, in.target(), in.Body, call)
			}); err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AppAccess }{Body: out}, nil
		})
}

func (h *Handler) choose(call func() error, record func(func() error) error) error {
	if h.perms == nil {
		return call()
	}
	var called error
	err := record(func() error {
		called = call()
		return called
	})
	if err != nil && called == nil {
		h.log.Warn("permission choice", "err", err)
	}
	if called != nil {
		return called
	}
	return Err(err)
}
