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
	DeviceID
	Snapshot string `path:"snapshot" pattern:"^[a-z0-9][a-z0-9-]{0,63}$"`
}

func (h *Handler) registerDevices(s *api.Server) {
	api.Register(s, op("devices-list", http.MethodGet, "/api/v1/devices", "List devices", scopeRead),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []fleet.Device }, error) {
			list, err := h.m.List(ctx)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body []fleet.Device }{Body: list}, nil
		})
	api.Register(s, op("devices-get", http.MethodGet, "/api/v1/devices/{id}", "Get a device", scopeRead),
		func(ctx context.Context, in *DeviceID) (*DeviceBody, error) {
			d, err := h.m.Get(ctx, in.ID)
			if err != nil {
				return nil, Err(err)
			}
			return &DeviceBody{Body: d}, nil
		})
	api.Register(s, op("devices-create", http.MethodPost, "/api/v1/devices", "Create a device", scopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Name      string            `json:"name" minLength:"1" maxLength:"64"`
				Kind      devices.Kind      `json:"kind" enum:"phone,tablet"`
				Resources devices.Resources `json:"resources,omitzero"`
				Identity  map[string]string `json:"identity,omitempty" maxProperties:"32"`
				Start     bool              `json:"start,omitempty"`
				Extras    []string          `json:"extras,omitempty" maxItems:"2" enum:"microg,aurora" doc:"Services to install once the device runs (owner only)"`
				Consent   map[string]int    `json:"consent,omitempty" maxProperties:"2" doc:"Warning version the owner accepted, per extra"`
			}
		},
		) (*DeviceBody, error) {
			if err := h.checkExtras(ctx, in.Body.Extras, in.Body.Consent); err != nil {
				return nil, err
			}
			d, err := h.m.Create(ctx, fleet.CreateInput{Name: in.Body.Name, Kind: in.Body.Kind, Resources: in.Body.Resources, Identity: in.Body.Identity})
			if err != nil {
				return nil, Err(err)
			}
			if in.Body.Start {
				if err := h.m.Start(ctx, d.ID); err != nil {
					return nil, Err(err)
				}
				if d, err = h.m.Get(ctx, d.ID); err != nil {
					return nil, Err(err)
				}
			}
			if err := h.planExtras(ctx, d.ID, in.Body.Extras, in.Body.Consent); err != nil {
				return nil, err
			}
			return &DeviceBody{Body: d}, nil
		})
	api.Register(s, op("devices-update", http.MethodPatch, "/api/v1/devices/{id}", "Rename a device or change its resources", scopeWrite),
		func(ctx context.Context, in *struct {
			DeviceID
			Body struct {
				Name      *string            `json:"name,omitempty" minLength:"1" maxLength:"64"`
				Resources *devices.Resources `json:"resources,omitempty"`
			}
		},
		) (*DeviceBody, error) {
			d, err := h.m.Update(ctx, in.ID, fleet.UpdateInput{Name: in.Body.Name, Resources: in.Body.Resources})
			if err != nil {
				return nil, Err(err)
			}
			return &DeviceBody{Body: d}, nil
		})
	for _, a := range []struct {
		id, path, summary string
		f                 func(context.Context, string) error
	}{
		{"devices-start", "start", "Start a device", h.m.Start},
		{"devices-stop", "stop", "Stop a device", h.m.Stop},
		{"devices-restart", "restart", "Restart a device", h.m.Restart},
	} {
		api.Register(s, op(a.id, http.MethodPost, "/api/v1/devices/{id}/"+a.path, a.summary, scopeWrite),
			func(ctx context.Context, in *DeviceID) (*DeviceBody, error) {
				if err := a.f(ctx, in.ID); err != nil {
					return nil, Err(err)
				}
				d, err := h.m.Get(ctx, in.ID)
				if err != nil {
					return nil, Err(err)
				}
				return &DeviceBody{Body: d}, nil
			})
	}
	api.Register(s, op("devices-delete", http.MethodDelete, "/api/v1/devices/{id}", "Delete a device and its data", scopeWrite),
		func(ctx context.Context, in *DeviceID) (*Empty, error) {
			return &Empty{}, Err(h.m.Delete(ctx, in.ID))
		})

	api.Register(s, op("devices-snapshots-list", http.MethodGet, "/api/v1/devices/{id}/snapshots", "List snapshots of a device", scopeRead),
		func(ctx context.Context, in *DeviceID) (*struct{ Body []Snapshot }, error) {
			list, err := h.m.Snapshots(ctx, in.ID)
			if err != nil {
				return nil, Err(err)
			}
			out := make([]Snapshot, 0, len(list))
			for _, s := range list {
				out = append(out, snapshot(s))
			}
			return &struct{ Body []Snapshot }{Body: out}, nil
		})
	api.Register(s, op("devices-snapshots-create", http.MethodPost, "/api/v1/devices/{id}/snapshots", "Snapshot a stopped device", scopeWrite),
		func(ctx context.Context, in *struct {
			DeviceID
			Body struct {
				Name string `json:"name" minLength:"1" maxLength:"64"`
			}
		},
		) (*struct{ Body Snapshot }, error) {
			s, err := h.m.CreateSnapshot(ctx, in.ID, in.Body.Name)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Snapshot }{Body: snapshot(s)}, nil
		})
	api.Register(s, op("devices-snapshots-restore", http.MethodPost, "/api/v1/devices/{id}/snapshots/{snapshot}/restore", "Restore a stopped device from a snapshot", scopeWrite),
		func(ctx context.Context, in *SnapshotPath) (*Empty, error) {
			return &Empty{}, Err(h.m.RestoreSnapshot(ctx, in.ID, in.Snapshot))
		})
	api.Register(s, op("devices-snapshots-delete", http.MethodDelete, "/api/v1/devices/{id}/snapshots/{snapshot}", "Delete a snapshot", scopeWrite),
		func(ctx context.Context, in *SnapshotPath) (*Empty, error) {
			return &Empty{}, Err(h.m.DeleteSnapshot(ctx, in.ID, in.Snapshot))
		})
}

func snapshot(s devices.Snapshot) Snapshot {
	return Snapshot{ID: s.ID, Name: s.Name, Created: s.Created.UTC()}
}
