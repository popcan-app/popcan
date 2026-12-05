package netapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
)

type DNSSettings struct {
	routing.DNS
	All   bool                `json:"all"`
	Lists []network.Blocklist `json:"lists"`
}

type DNSInput struct {
	routing.DNS
	All bool `json:"all"`
}

type RulesInput struct {
	routing.Rules
	Version int64 `json:"version" minimum:"0"`
}

func invalid(err error) error {
	if ir, ok := errors.AsType[*network.InvalidRules](err); ok {
		details := make([]error, 0, len(ir.Errors))
		for _, e := range ir.Errors {
			details = append(details, &huma.ErrorDetail{Location: e.Location, Message: e.Message})
		}
		return huma.Error422UnprocessableEntity("invalid rules", details...)
	}
	switch {
	case errors.Is(err, network.ErrStale):
		return huma.Error409Conflict("stale")
	case errors.Is(err, network.ErrDuplicateKey):
		return huma.Error409Conflict("duplicate-key")
	case errors.Is(err, routing.ErrDNS), errors.Is(err, routing.ErrRule), errors.Is(err, routing.ErrConfig), errors.Is(err, network.ErrName),
		errors.Is(err, network.ErrExit), errors.Is(err, network.ErrDevice), errors.Is(err, network.ErrPackage), errors.Is(err, network.ErrLimit):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, network.ErrNotFound):
		return huma.Error404NotFound("no such connection")
	}
	return api.Err(err)
}

func operation(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: "/api/v1/network" + path, Summary: summary, Tags: []string{"Network"}}, scope)
}

func dnsSettings(ctx context.Context, n *network.Service) (DNSSettings, error) {
	d, err := n.DNS(ctx)
	if err != nil {
		return DNSSettings{}, err
	}
	all, err := n.DNSAll(ctx)
	if err != nil {
		return DNSSettings{}, err
	}
	lists, err := n.Blocklists(ctx)
	if err != nil {
		return DNSSettings{}, err
	}
	return DNSSettings{DNS: d, All: all, Lists: lists}, nil
}

func Register(s *api.Server, n *network.Service) {
	op := operation
	api.Register(s, op("net-resolvers", http.MethodGet, "/resolvers", "DNS resolver presets", "network.read"),
		func(context.Context, *struct{}) (*struct{ Body []routing.Resolver }, error) {
			return &struct{ Body []routing.Resolver }{Body: routing.Resolvers}, nil
		})
	api.Register(s, op("net-dns-get", http.MethodGet, "/dns", "DNS settings", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body DNSSettings }, error) {
			d, err := dnsSettings(ctx, n)
			return &struct{ Body DNSSettings }{Body: d}, api.Err(err)
		})
	api.Register(s, op("net-dns-put", http.MethodPut, "/dns", "Change DNS settings", "network.write"),
		func(ctx context.Context, in *struct{ Body DNSInput }) (*struct{ Body DNSSettings }, error) {
			if _, err := n.SetDNSSettings(ctx, in.Body.DNS, in.Body.All); err != nil {
				return nil, invalid(err)
			}
			d, err := dnsSettings(ctx, n)
			return &struct{ Body DNSSettings }{Body: d}, api.Err(err)
		})
	api.Register(s, op("net-safety-get", http.MethodGet, "/safety", "VPN safety settings", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body routing.Safety }, error) {
			v, err := n.Safety(ctx)
			return &struct{ Body routing.Safety }{Body: v}, api.Err(err)
		})
	api.Register(s, op("net-safety-put", http.MethodPut, "/safety", "Change VPN safety settings", "network.write"),
		func(ctx context.Context, in *struct{ Body routing.Safety }) (*struct{}, error) {
			if err := n.SetSafety(ctx, in.Body); err != nil {
				return nil, invalid(err)
			}
			return &struct{}{}, nil
		})
	api.Register(s, op("net-rules-get", http.MethodGet, "/rules", "Routing rules", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body network.RulesView }, error) {
			v, err := n.Rules(ctx)
			return &struct{ Body network.RulesView }{Body: v}, api.Err(err)
		})
	api.Register(s, op("net-rules-put", http.MethodPut, "/rules", "Replace the routing rules", "network.write"),
		func(ctx context.Context, in *struct{ Body RulesInput }) (*struct{ Body network.RulesView }, error) {
			v, err := n.SetRules(ctx, in.Body.Rules, in.Body.Version)
			if err != nil {
				return nil, invalid(err)
			}
			return &struct{ Body network.RulesView }{Body: v}, nil
		})
	api.Register(s, op("net-exit-import", http.MethodPost, "/exits", "Import a WireGuard config", "network.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name   string `json:"name" maxLength:"80"`
				Config string `json:"config" maxLength:"16384"`
			}
		},
		) (*struct{ Body network.Exit }, error) {
			e, err := n.ImportWireGuard(ctx, in.Body.Name, in.Body.Config)
			if err != nil {
				return nil, invalid(err)
			}
			return &struct{ Body network.Exit }{Body: e}, nil
		})
	api.Register(s, op("net-exit-update", http.MethodPatch, "/exits/{id}", "Rename, reconfigure, connect or disconnect a VPN connection", "network.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Name    *string `json:"name,omitempty" maxLength:"80"`
				Enabled *bool   `json:"enabled,omitempty"`
				Config  *string `json:"config,omitempty" maxLength:"16384"`
			}
		},
		) (*struct{ Body network.Exit }, error) {
			e, err := n.UpdateExit(ctx, in.ID, in.Body.Name, in.Body.Enabled, in.Body.Config)
			if err != nil {
				return nil, invalid(err)
			}
			return &struct{ Body network.Exit }{Body: e}, nil
		})
	api.Register(s, op("net-exit-remove", http.MethodDelete, "/exits/{id}", "Remove a VPN connection", "network.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{}, error) {
			if err := n.RemoveExit(ctx, in.ID); err != nil {
				return nil, invalid(err)
			}
			return &struct{}{}, nil
		})
	api.Register(s, op("net-exit-config", http.MethodGet, "/exits/{id}/config", "A VPN connection's config without its keys", "network.read"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct {
			Body struct {
				Config string `json:"config"`
			}
		}, error,
		) {
			c, err := n.ExitConfig(ctx, in.ID)
			if err != nil {
				return nil, invalid(err)
			}
			out := &struct {
				Body struct {
					Config string `json:"config"`
				}
			}{}
			out.Body.Config = c
			return out, nil
		})
	registerDNSStats(s, n)
	registerTraffic(s, n)
}
