package netapi

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/network"
)

type TrafficToday struct {
	Items                       []network.TrafficItem `json:"items"`
	Total                       int64                 `json:"total"`
	MeasuredDirectOnlyForRouted bool                  `json:"measuredDirectOnlyForRouted"`
}

func registerTraffic(s *api.Server, n *network.Service) {
	api.Register(s, operation("net-traffic-today", http.MethodGet, "/traffic/today", "Where traffic went today", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body TrafficToday }, error) {
			items, total, err := n.TrafficToday(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body TrafficToday }{Body: TrafficToday{Items: items, Total: total, MeasuredDirectOnlyForRouted: true}}, nil
		})
}
