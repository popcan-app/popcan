package netapi

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/network"
)

func registerDNSStats(s *api.Server, n *network.Service) {
	api.Register(s, operation("net-dns-stats", http.MethodGet, "/dns/stats", "Today's DNS lookups", "network.read"),
		func(ctx context.Context, in *struct {
			Device   string `query:"device" maxLength:"64"`
			Page     int    `query:"page" minimum:"0" maximum:"10000"`
			PageSize int    `query:"pageSize" minimum:"0" maximum:"100"`
		},
		) (*struct{ Body network.DNSStats }, error) {
			if in.PageSize == 0 {
				in.PageSize = 10
			}
			v, err := n.DNSStats(ctx, in.Device, in.Page, in.PageSize)
			return &struct{ Body network.DNSStats }{Body: v}, api.Err(err)
		})
	api.Register(s, operation("net-dns-log", http.MethodGet, "/dns/log", "Recent DNS lookups, newest first", "network.read"),
		func(_ context.Context, in *struct {
			Device  string `query:"device" maxLength:"64"`
			Blocked bool   `query:"blocked"`
			After   uint64 `query:"after"`
			Limit   int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body []network.DNSLogEntry }, error) {
			return &struct{ Body []network.DNSLogEntry }{Body: n.DNSLog(in.Device, in.Blocked, in.After, in.Limit)}, nil
		})
	api.Register(s, operation("net-dns-allow", http.MethodPost, "/dns/allow", "Always allow a domain", "network.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Domain string `json:"domain" minLength:"1" maxLength:"253"`
			}
		},
		) (*struct{ Body DNSSettings }, error) {
			v, err := n.AllowDomain(ctx, in.Body.Domain)
			if err != nil {
				return nil, invalid(err)
			}
			d, err := withLists(ctx, n, v)
			return &struct{ Body DNSSettings }{Body: d}, api.Err(err)
		})
}
