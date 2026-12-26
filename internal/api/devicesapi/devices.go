package devicesapi

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

type DeviceBody struct{ Body fleet.Device }

func (h *Handler) registerDevices(s *api.Server) {
	api.Register(s, op("device-get", http.MethodGet, "/api/v1/device", "Get the phone", scopeRead),
		func(ctx context.Context, _ *Empty) (*DeviceBody, error) {
			d, err := h.m.Glance(ctx)
			if err != nil {
				return nil, Err(err)
			}
			return &DeviceBody{Body: d}, nil
		})
	api.Register(s, op("device-fault", http.MethodGet, "/api/v1/device/fault", "Why a phone that should be on is not up, with the last lines its container wrote", scopeRead),
		func(ctx context.Context, _ *Empty) (*struct{ Body fleet.PhoneFault }, error) {
			f, err := h.m.Fault(ctx)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body fleet.PhoneFault }{Body: f}, nil
		})
	api.Register(s, op("device-update", http.MethodPatch, "/api/v1/device", "Rename the phone or change its resources", scopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Name      *string            `json:"name,omitempty" minLength:"1" maxLength:"64"`
				Resources *devices.Resources `json:"resources,omitempty"`
			}
		},
		) (*DeviceBody, error) {
			d, err := h.m.Update(ctx, fleet.UpdateInput{Name: in.Body.Name, Resources: in.Body.Resources})
			if err != nil {
				return nil, Err(err)
			}
			return &DeviceBody{Body: d}, nil
		})
	for _, a := range []struct {
		id, path, summary string
		f                 func(context.Context) error
		owner             bool
	}{
		{"device-start", "start", "Turn on the phone (owner session only)", h.m.Start, true},
		{"device-stop", "stop", "Stop the phone (owner session only)", h.m.Stop, true},
		{"device-restart", "restart", "Restart the phone; refused while the owner has it turned off", h.m.Restart, false},
	} {
		api.Register(s, op(a.id, http.MethodPost, "/api/v1/device/"+a.path, a.summary, scopeWrite),
			func(ctx context.Context, _ *Empty) (*DeviceBody, error) {
				if a.owner {
					if err := api.OwnerOnly(ctx); err != nil {
						return nil, err
					}
				}
				if err := a.f(ctx); err != nil {
					return nil, Err(err)
				}
				d, err := h.m.Get(ctx)
				if err != nil {
					return nil, Err(err)
				}
				return &DeviceBody{Body: d}, nil
			})
	}
}
