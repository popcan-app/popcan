package mesh

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func (h *Hub) register(s *api.Server) {
	api.Register(s, api.Scoped(huma.Operation{
		OperationID: "servers-devices", Method: http.MethodGet, Path: "/api/v1/servers/devices",
		Summary:     "Devices of the servers that joined this one",
		Description: "A device id of another server, `<device>.<server>`, works in the `/api/v1/devices/{id}` operations the other server allows its main server: state, screen, input, power, apps and notifications.",
		Tags:        []string{"Servers"},
	}, scopeRead),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []ServerDevices }, error) {
			list, err := h.Devices(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body []ServerDevices }{Body: list}, nil
		})
}
