package devicesapi

import (
	"context"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

type DeviceBody struct{ Body fleet.Device }

type Snapshot struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
}

type SnapshotPath struct {
	Snapshot string `path:"snapshot" pattern:"^[a-z0-9][a-z0-9-]{0,63}$"`
}

func (h *Handler) registerDevices(s *api.Server) {
	api.Register(s, op("device-get", http.MethodGet, "/api/v1/device", "Get the phone", scopeRead),
		func(ctx context.Context, _ *Empty) (*DeviceBody, error) {
			d, err := h.m.Get(ctx)
			if err != nil {
				return nil, Err(err)
			}
			return &DeviceBody{Body: d}, nil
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
		{"device-start", "start", "Start the phone", h.m.Start, false},
		{"device-stop", "stop", "Stop the phone (owner session only)", h.m.Stop, true},
		{"device-restart", "restart", "Restart the phone", h.m.Restart, false},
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

	api.Register(s, op("devices-snapshots-list", http.MethodGet, "/api/v1/device/snapshots", "List snapshots of the phone", scopeRead),
		func(ctx context.Context, _ *Empty) (*struct{ Body []Snapshot }, error) {
			list, err := h.m.Snapshots(ctx)
			if err != nil {
				return nil, Err(err)
			}
			out := make([]Snapshot, 0, len(list))
			for _, s := range list {
				out = append(out, snapshot(s))
			}
			return &struct{ Body []Snapshot }{Body: out}, nil
		})
	api.Register(s, op("devices-snapshots-create", http.MethodPost, "/api/v1/device/snapshots", "Snapshot the stopped phone", scopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Name string `json:"name" minLength:"1" maxLength:"64" doc:"Any name but Before image update, which only the server's own update snapshots carry"`
			}
		},
		) (*struct{ Body Snapshot }, error) {
			s, err := h.m.CreateSnapshot(ctx, in.Body.Name)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Snapshot }{Body: snapshot(s)}, nil
		})
	api.Register(s, op("devices-snapshots-restore", http.MethodPost, "/api/v1/device/snapshots/{snapshot}/restore", "Restore the stopped phone from a snapshot (owner session only)", scopeWrite),
		func(ctx context.Context, in *SnapshotPath) (*Empty, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &Empty{}, Err(h.m.RestoreSnapshot(ctx, in.Snapshot))
		})
	api.Register(s, op("devices-snapshots-delete", http.MethodDelete, "/api/v1/device/snapshots/{snapshot}", "Delete a snapshot (owner session only)", scopeWrite),
		func(ctx context.Context, in *SnapshotPath) (*Empty, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &Empty{}, Err(h.m.DeleteSnapshot(ctx, in.Snapshot))
		})
}

func snapshot(s devices.Snapshot) Snapshot {
	return Snapshot{ID: s.ID, Name: s.Name, Created: s.Created.UTC()}
}
