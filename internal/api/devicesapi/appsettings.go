package devicesapi

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

type PermissionPath struct {
	PackagePath
	Group string `path:"group" enum:"contacts,phone,sms,calendar,camera,mic,location,files,notifications,nearby"`
}

func (h *Handler) registerAppSettings(s *api.Server) {
	base := "/api/v1/devices/{id}/apps/{package}"
	api.Register(s, op("devices-apps-permissions", http.MethodGet, base+"/permissions", "Android permission levels of an app", scopeRead),
		func(ctx context.Context, in *PackagePath) (*struct{ Body deviceapi.AppPermissions }, error) {
			var out deviceapi.AppPermissions
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.AppPermissions(ctx, in.Package)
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
				Level string `json:"level" enum:"allow,use,ask,deny"`
			}
		},
		) (*struct{ Body deviceapi.AppPermissions }, error) {
			var out deviceapi.AppPermissions
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.SetAppPermission(ctx, in.Package, in.Group, in.Body.Level)
				return err
			})
			if err != nil {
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
			return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				return c.SetAppEnabled(ctx, in.Package, in.Body.Enabled)
			})
		})
	api.Register(s, op("devices-apps-size", http.MethodGet, base+"/size", "Bytes an app takes for its code, data and cache", scopeRead),
		func(ctx context.Context, in *PackagePath) (*struct{ Body deviceapi.AppSize }, error) {
			var out deviceapi.AppSize
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.AppSize(ctx, in.Package)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AppSize }{Body: out}, nil
		})
	api.Register(s, op("devices-apps-access", http.MethodGet, base+"/access", "Battery use, background data, overlay, unknown sources and links of an app", scopeRead),
		func(ctx context.Context, in *PackagePath) (*struct{ Body deviceapi.AppAccess }, error) {
			var out deviceapi.AppAccess
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.AppAccess(ctx, in.Package)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AppAccess }{Body: out}, nil
		})
	api.Register(s, op("devices-apps-access-set", http.MethodPatch, base+"/access", "Change the special access of an app", scopeWrite),
		func(ctx context.Context, in *struct {
			PackagePath
			Body deviceapi.AppAccessSet
		},
		) (*struct{ Body deviceapi.AppAccess }, error) {
			var out deviceapi.AppAccess
			err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.SetAppAccess(ctx, in.Package, in.Body)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AppAccess }{Body: out}, nil
		})
}
