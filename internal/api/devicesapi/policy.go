package devicesapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
)

type Policy interface {
	AgentsAllowed(ctx context.Context, pkg string) (bool, error)
	SetAgentsAllowed(ctx context.Context, pkg string, allowed bool) error
}

type AppForwarding interface {
	AppForwarding(ctx context.Context, pkg string) (bool, error)
	SetAppForwarding(ctx context.Context, pkg, label string, on bool) error
}

type AppPolicy struct {
	Agents  bool `json:"agents" doc:"Agents may open the app, tap it and read its screen"`
	Forward bool `json:"forward" doc:"Its notifications go to Inbox. A copy has its own answer where the image tells its notifications apart"`
}

type AppPolicyPatch struct {
	Agents  *bool  `json:"agents,omitempty"`
	Forward *bool  `json:"forward,omitempty"`
	Label   string `json:"label,omitempty" maxLength:"200" doc:"The app's label, shown in Inbox's mute list"`
}

type AppTargetPath struct {
	Package string `path:"package" maxLength:"260"`
}

func (h *Handler) appPolicy(ctx context.Context, target string) (AppPolicy, string, error) {
	sender, user, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return AppPolicy{}, "", Err(devices.ErrInvalid)
	}
	if _, err := h.m.Get(ctx); err != nil {
		return AppPolicy{}, "", Err(err)
	}
	if h.policy == nil || h.forwarding == nil {
		return AppPolicy{}, "", huma.Error501NotImplemented("app rules are not available")
	}
	agents, err := h.policy.AgentsAllowed(ctx, target)
	if err != nil {
		return AppPolicy{}, "", Err(devices.ErrInvalid)
	}
	if h.feature(ctx, deviceapi.FeatureNotificationUsers) {
		sender = deviceapi.FormatAppTarget(sender, user)
	}
	fwd, err := h.forwarding.AppForwarding(ctx, sender)
	if err != nil {
		return AppPolicy{}, "", Err(err)
	}
	return AppPolicy{Agents: agents, Forward: fwd}, sender, nil
}

func (h *Handler) registerPolicy(s *api.Server) {
	api.Register(s, op("devices-apps-policy", http.MethodGet, "/api/v1/device/apps/{package}/policy", "An app's Popcan rules", scopeRead),
		func(ctx context.Context, in *AppTargetPath) (*struct{ Body AppPolicy }, error) {
			p, _, err := h.appPolicy(ctx, in.Package)
			if err != nil {
				return nil, err
			}
			return &struct{ Body AppPolicy }{Body: p}, nil
		})
	api.Register(s, op("devices-apps-policy-set", http.MethodPatch, "/api/v1/device/apps/{package}/policy", "Change an app's Popcan rules", scopeWrite),
		func(ctx context.Context, in *struct {
			AppTargetPath
			Body AppPolicyPatch
		},
		) (*struct{ Body AppPolicy }, error) {
			_, sender, err := h.appPolicy(ctx, in.Package)
			if err != nil {
				return nil, err
			}
			if in.Body.Agents != nil {
				if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
					return nil, huma.Error403Forbidden("only the owner's own session can change what agents may do")
				}
				if err := h.policy.SetAgentsAllowed(ctx, in.Package, *in.Body.Agents); err != nil {
					return nil, Err(devices.ErrInvalid)
				}
			}
			if in.Body.Forward != nil {
				if err := h.forwarding.SetAppForwarding(ctx, sender, in.Body.Label, *in.Body.Forward); err != nil {
					return nil, Err(err)
				}
			}
			p, _, err := h.appPolicy(ctx, in.Package)
			if err != nil {
				return nil, err
			}
			return &struct{ Body AppPolicy }{Body: p}, nil
		})
}
