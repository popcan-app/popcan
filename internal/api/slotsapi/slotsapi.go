package slotsapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/slots"
)

func Register(s *api.Server, m *slots.Manager) {
	api.Register(s, api.Scoped(huma.Operation{OperationID: "slots-get", Method: http.MethodGet, Path: "/api/v1/devices/{id}/slots", Summary: "Displays, leases and the queue of a device", Tags: []string{"Slots"}}, "devices.read"),
		func(_ context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{ Body slots.Snapshot }, error) {
			return &struct{ Body slots.Snapshot }{Body: m.Snapshot(in.ID)}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "slots-action", Method: http.MethodPost, Path: "/api/v1/devices/{id}/slots/{display}/{action}", Summary: "Pause, resume, stop, take over or release a display", Tags: []string{"Slots"}}, "devices.write"),
		func(_ context.Context, in *struct {
			ID      string `path:"id" maxLength:"64"`
			Display int    `path:"display" minimum:"0" maximum:"64"`
			Action  string `path:"action" enum:"pause,resume,stop,takeover,release"`
		},
		) (*struct{}, error) {
			err := m.OwnerAction(in.ID, in.Display, slots.Action(in.Action))
			if errors.Is(err, slots.ErrUnknown) {
				return nil, huma.Error404NotFound("nothing holds that display")
			}
			return &struct{}{}, api.Err(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "slots-presence", Method: http.MethodPost, Path: "/api/v1/devices/{id}/presence", Summary: "Tell the scheduler the owner is using display 0", Tags: []string{"Slots"}}, "devices.write"),
		func(_ context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{}, error) {
			m.OwnerActivity(in.ID)
			return &struct{}{}, nil
		})
}
