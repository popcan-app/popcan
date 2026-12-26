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
	network.DNSView
	Lists []network.Blocklist `json:"lists"`
}

type DNSInput struct {
	routing.DNS
	All     bool   `json:"all"`
	Version *int64 `json:"version,omitempty" minimum:"0" doc:"The version this change was made from; 409 stale when it moved. Left out, the change always wins"`
}

type SafetyInput struct {
	routing.Safety
	Version *int64 `json:"version,omitempty" minimum:"0" doc:"The version this change was made from; 409 stale when it moved. Left out, the change always wins"`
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
	case errors.Is(err, network.ErrFull):
		return huma.Error409Conflict("exits-full")
	case errors.Is(err, network.ErrSecrets):
		return huma.Error503ServiceUnavailable(err.Error())
	case errors.Is(err, routing.ErrDNS), errors.Is(err, routing.ErrRule), errors.Is(err, routing.ErrConfig), errors.Is(err, network.ErrName), errors.Is(err, network.ErrPlace),
		errors.Is(err, routing.ErrOpenVPN), errors.Is(err, routing.ErrOpenVPNUnsupported), errors.Is(err, network.ErrLogin),
		errors.Is(err, network.ErrExit), errors.Is(err, network.ErrPackage), errors.Is(err, network.ErrLimit):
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
	v, err := n.DNSView(ctx)
	if err != nil {
		return DNSSettings{}, err
	}
	return withLists(ctx, n, v)
}

func withLists(ctx context.Context, n *network.Service, v network.DNSView) (DNSSettings, error) {
	lists, err := n.Blocklists(ctx)
	if err != nil {
		return DNSSettings{}, err
	}
	return DNSSettings{DNSView: v, Lists: lists}, nil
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
			v, err := n.SetDNSSettings(ctx, in.Body.DNS, in.Body.All, in.Body.Version)
			if err != nil {
				return nil, invalid(err)
			}
			d, err := withLists(ctx, n, v)
			return &struct{ Body DNSSettings }{Body: d}, api.Err(err)
		})
	api.Register(s, op("net-safety-get", http.MethodGet, "/safety", "VPN safety settings", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body network.SafetyView }, error) {
			v, err := n.SafetyView(ctx)
			return &struct{ Body network.SafetyView }{Body: v}, api.Err(err)
		})
	api.Register(s, op("net-safety-put", http.MethodPut, "/safety", "Change VPN safety settings", "network.write"),
		func(ctx context.Context, in *struct{ Body SafetyInput }) (*struct{ Body network.SafetyView }, error) {
			v, err := n.SetSafety(ctx, in.Body.Safety, in.Body.Version)
			if err != nil {
				return nil, invalid(err)
			}
			return &struct{ Body network.SafetyView }{Body: v}, nil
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
	api.Register(s, op("net-exit-import-openvpn", http.MethodPost, "/exits/openvpn", "Import an OpenVPN profile", "network.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name     string `json:"name" maxLength:"80"`
				Profile  string `json:"profile" maxLength:"65536"`
				Username string `json:"username,omitempty" maxLength:"256" doc:"For profiles with auth-user-pass; kept with the password in Stash"`
				Password string `json:"password,omitempty" maxLength:"256"`
			}
		},
		) (*struct{ Body network.Exit }, error) {
			e, err := n.ImportOpenVPN(ctx, in.Body.Name, in.Body.Profile, in.Body.Username, in.Body.Password)
			if err != nil {
				return nil, invalid(err)
			}
			return &struct{ Body network.Exit }{Body: e}, nil
		})
	api.Register(s, op("net-exit-update", http.MethodPatch, "/exits/{id}", "Rename, reconfigure, connect or disconnect a VPN connection", "network.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Name     *string   `json:"name,omitempty" maxLength:"80"`
				Enabled  *bool     `json:"enabled,omitempty"`
				Config   *string   `json:"config,omitempty" maxLength:"65536" doc:"A WireGuard config or an OpenVPN profile, by the connection's kind"`
				Username *string   `json:"username,omitempty" maxLength:"256" doc:"OpenVPN connections only"`
				Password *string   `json:"password,omitempty" maxLength:"256" doc:"OpenVPN connections only; empty keeps the stored one"`
				Country  *string   `json:"country,omitempty" maxLength:"2" doc:"Where the exit comes out: two capital letters, or empty"`
				Tags     *[]string `json:"tags,omitempty" maxItems:"8" doc:"Lowercase words skills may name to ask for this exit"`
			}
		},
		) (*struct{ Body network.Exit }, error) {
			e, err := n.ChangeExit(ctx, in.ID, network.ExitChange{Name: in.Body.Name, Enabled: in.Body.Enabled, Config: in.Body.Config, Username: in.Body.Username, Password: in.Body.Password, Country: in.Body.Country, Tags: in.Body.Tags})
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
