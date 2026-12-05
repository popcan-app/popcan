package settingsapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/settings"
)

func ownerOnly(ctx context.Context, st *settings.Store, key string) error {
	for _, d := range st.Defs() {
		if d.Key == key && d.Owner {
			if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
				return huma.Error403Forbidden("only the owner can change this setting")
			}
		}
	}
	return nil
}

type Setting struct {
	settings.Def
	Value string `json:"value"`
	IsSet bool   `json:"isSet"`
}

func Register(s *api.Server, st *settings.Store) {
	api.Register(s, api.Scoped(huma.Operation{OperationID: "settings-list", Method: http.MethodGet, Path: "/api/v1/settings", Summary: "List settings", Tags: []string{"Settings"}}, "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Setting }, error) {
			defs := st.Defs()
			out := make([]Setting, 0, len(defs))
			for _, d := range defs {
				v := st.Get(ctx, d.Key)
				it := Setting{Def: d, Value: v, IsSet: v != ""}
				if d.Secret {
					it.Value = ""
				}
				out = append(out, it)
			}
			return &struct{ Body []Setting }{Body: out}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "settings-put", Method: http.MethodPut, Path: "/api/v1/settings/{key}", Summary: "Change a setting", Tags: []string{"Settings"}}, "settings.write"),
		func(ctx context.Context, in *struct {
			Key  string `path:"key" maxLength:"100"`
			Body struct {
				Value string `json:"value" maxLength:"4096"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx, st, in.Key); err != nil {
				return nil, err
			}
			err := st.Set(ctx, in.Key, in.Body.Value)
			switch {
			case errors.Is(err, settings.ErrUnknown):
				return nil, huma.Error404NotFound("unknown setting")
			case errors.Is(err, settings.ErrInvalid):
				return nil, huma.Error422UnprocessableEntity("invalid value")
			}
			return &struct{}{}, api.Err(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "settings-reset", Method: http.MethodDelete, Path: "/api/v1/settings/{key}", Summary: "Reset a setting to its default", Tags: []string{"Settings"}}, "settings.write"),
		func(ctx context.Context, in *struct {
			Key string `path:"key" maxLength:"100"`
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx, st, in.Key); err != nil {
				return nil, err
			}
			if err := st.Reset(ctx, in.Key); errors.Is(err, settings.ErrUnknown) {
				return nil, huma.Error404NotFound("unknown setting")
			} else if err != nil {
				return nil, api.Err(err)
			}
			return &struct{}{}, nil
		})
}
