package devicesapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

// restartWait bounds a profile's stop, its start and its wait for the storage.
const restartWait = 90 * time.Second

type ProfileUserPath struct {
	User int `path:"user" minimum:"1" maximum:"999"`
}

func (h *Handler) registerProfiles(s *api.Server) {
	api.Register(s, op("devices-profiles-list", http.MethodGet, "/api/v1/device/profiles", "List Android profiles", scopeRead),
		func(ctx context.Context, _ *Empty) (*struct{ Body []deviceapi.AndroidProfile }, error) {
			var out []deviceapi.AndroidProfile
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				if !c.Hello().Has(deviceapi.FeatureProfiles) {
					return huma.Error501NotImplemented("this device cannot manage profiles")
				}
				var err error
				out, err = c.Profiles(ctx)
				return err
			})
			if err != nil {
				return nil, err
			}
			if out == nil {
				out = []deviceapi.AndroidProfile{}
			}
			return &struct{ Body []deviceapi.AndroidProfile }{Body: out}, nil
		})

	api.Register(s, op("devices-profiles-create", http.MethodPost, "/api/v1/device/profiles", "Create or look up an Android profile", scopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Name string `json:"name,omitempty" maxLength:"64"`
			}
		},
		) (*struct{ Body deviceapi.AndroidProfile }, error) {
			var out deviceapi.AndroidProfile
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				if !c.Hello().Has(deviceapi.FeatureProfiles) {
					return huma.Error501NotImplemented("this device cannot manage profiles")
				}
				var err error
				out, err = c.EnsureProfile(ctx, in.Body.Name)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AndroidProfile }{Body: out}, nil
		})

	api.Register(s, op("devices-profiles-restart", http.MethodPost, "/api/v1/device/profiles/{user}/restart", "Stop an Android profile with its apps and start it again", scopeWrite),
		func(ctx context.Context, in *ProfileUserPath) (*struct{ Body deviceapi.AndroidProfile }, error) {
			var out deviceapi.AndroidProfile
			err := h.within(ctx, restartWait, func(ctx context.Context, c *deviceapi.Client) error {
				if !c.Hello().Has(deviceapi.FeatureProfiles) {
					return huma.Error501NotImplemented("this device cannot manage profiles")
				}
				var err error
				out, err = c.RestartProfile(ctx, in.User)
				return err
			})
			if err != nil {
				return nil, err
			}
			return &struct{ Body deviceapi.AndroidProfile }{Body: out}, nil
		})

	api.Register(s, op("devices-profiles-remove", http.MethodDelete, "/api/v1/device/profiles/{user}", "Remove an Android profile", scopeWrite),
		func(ctx context.Context, in *ProfileUserPath) (*Empty, error) {
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				if !c.Hello().Has(deviceapi.FeatureProfiles) {
					return huma.Error501NotImplemented("this device cannot manage profiles")
				}
				return c.RemoveProfile(ctx, in.User)
			})
			if err == nil && h.copied != nil {
				h.copied(ctx, "", in.User)
			}
			return &Empty{}, err
		})

	api.Register(s, op("devices-profiles-install", http.MethodPost, "/api/v1/device/profiles/{user}/apps", "Install an existing app into an Android profile", scopeWrite),
		func(ctx context.Context, in *struct {
			ProfileUserPath
			Body struct {
				Package string `json:"package" maxLength:"256" pattern:"^[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z0-9_]+)+$"`
			}
		},
		) (*Empty, error) {
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				if !c.Hello().Has(deviceapi.FeatureProfiles) {
					return huma.Error501NotImplemented("this device cannot manage profiles")
				}
				return c.InstallProfileApp(ctx, in.Body.Package, in.User)
			})
			if err == nil && h.copied != nil {
				h.copied(ctx, in.Body.Package, in.User)
			}
			return &Empty{}, err
		})
}
