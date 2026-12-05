package netapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
)

type TestResult struct {
	Rule   int    `json:"rule"`
	RuleID string `json:"ruleId,omitempty"`
	Exit   string `json:"exit"`
}

func invalid(err error) error {
	switch {
	case errors.Is(err, routing.ErrDNS), errors.Is(err, routing.ErrRule), errors.Is(err, routing.ErrConfig), errors.Is(err, network.ErrName):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, network.ErrNotFound):
		return huma.Error404NotFound("no such connection")
	}
	return api.Err(err)
}

func Register(s *api.Server, n *network.Service) {
	tags := []string{"Network"}
	op := func(id, method, path, summary, scope string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: "/api/v1/network" + path, Summary: summary, Tags: tags}, scope)
	}
	api.Register(s, op("net-resolvers", http.MethodGet, "/resolvers", "DNS resolver presets", "network.read"),
		func(context.Context, *struct{}) (*struct{ Body []routing.Resolver }, error) {
			return &struct{ Body []routing.Resolver }{Body: routing.Resolvers}, nil
		})
	api.Register(s, op("net-dns-get", http.MethodGet, "/dns", "DNS settings", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body routing.DNS }, error) {
			d, err := n.DNS(ctx)
			return &struct{ Body routing.DNS }{Body: d}, api.Err(err)
		})
	api.Register(s, op("net-dns-put", http.MethodPut, "/dns", "Change DNS settings", "network.write"),
		func(ctx context.Context, in *struct{ Body routing.DNS }) (*struct{ Body routing.DNS }, error) {
			d, err := n.SetDNS(ctx, in.Body)
			if err != nil {
				return nil, invalid(err)
			}
			return &struct{ Body routing.DNS }{Body: d}, nil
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
		func(ctx context.Context, in *struct{ Body routing.Rules }) (*struct{ Body network.RulesView }, error) {
			v, err := n.SetRules(ctx, in.Body)
			if err != nil {
				return nil, invalid(err)
			}
			return &struct{ Body network.RulesView }{Body: v}, nil
		})
	api.Register(s, op("net-rules-test", http.MethodPost, "/rules/test", "Which exit a request would take", "network.read"),
		func(ctx context.Context, in *struct {
			Body struct {
				Device string `json:"device" maxLength:"64"`
				App    string `json:"app" maxLength:"255"`
				Host   string `json:"host" maxLength:"253"`
			}
		},
		) (*struct{ Body TestResult }, error) {
			v, err := n.Rules(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			q := routing.Request{Device: in.Body.Device, App: in.Body.App, Host: in.Body.Host, Time: time.Now()}
			i := routing.Match(v.Rules, q)
			out := TestResult{Rule: i, Exit: routing.Exit(v.Rules, q)}
			if i >= 0 {
				out.RuleID = v.Rules.Rules[i].ID
			}
			return &struct{ Body TestResult }{Body: out}, nil
		})
	api.Register(s, op("net-exits", http.MethodGet, "/exits", "VPN connections", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []network.Exit }, error) {
			v, err := n.Exits(ctx)
			return &struct{ Body []network.Exit }{Body: v}, api.Err(err)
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
	api.Register(s, op("net-exit-update", http.MethodPatch, "/exits/{id}", "Rename, connect or disconnect a VPN connection", "network.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Name    *string `json:"name,omitempty" maxLength:"80"`
				Enabled *bool   `json:"enabled,omitempty"`
			}
		},
		) (*struct{ Body network.Exit }, error) {
			e, err := n.UpdateExit(ctx, in.ID, in.Body.Name, in.Body.Enabled)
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
}
