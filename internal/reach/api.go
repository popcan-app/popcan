package reach

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type Check struct {
	Ticket string `json:"ticket"`
	URL    string `json:"url" doc:"The WebSocket the browser opens; it sends one message there and waits for the answer"`
}

func Register(s *api.Server, h *Service) {
	s.PrefixSchemas(reflect.TypeFor[Check]().PkgPath(), "Address")
	tags := []string{"Settings"}
	api.Register(s, huma.Operation{OperationID: "address-check", Method: http.MethodPost, Path: "/api/v1/address/checks", Summary: "Start a check of the panel's or the pages' address from the owner's browser (owner only)", Tags: tags},
		func(ctx context.Context, in *struct {
			Body struct {
				Kind string `json:"kind" enum:"panel,pages"`
			}
		},
		) (*struct{ Body Check }, error) {
			id, at, err := h.Start(ctx, in.Body.Kind)
			if err != nil {
				return nil, huma.Error409Conflict(err.Error())
			}
			return &struct{ Body Check }{Body: Check{Ticket: id, URL: at}}, nil
		})
	api.Register(s, huma.Operation{OperationID: "address-check-result", Method: http.MethodGet, Path: "/api/v1/address/checks/{ticket}", Summary: "What of a check arrived at this server (owner only)", Tags: tags},
		func(_ context.Context, in *struct {
			Ticket string `path:"ticket" maxLength:"64"`
		},
		) (*struct{ Body Result }, error) {
			r, err := h.Result(in.Ticket)
			if errors.Is(err, ErrUnknown) {
				return nil, huma.Error404NotFound(err.Error())
			}
			return &struct{ Body Result }{Body: r}, api.Err(err)
		})
}
