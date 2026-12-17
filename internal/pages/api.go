package pages

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("page not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid press")
	case errors.Is(err, ErrKeyUsed):
		return huma.Error409Conflict("the key belongs to another press")
	}
	return api.Err(err)
}

func Register(a *api.Server, s *Service) {
	tags := []string{"Pages"}
	owner := func(ctx context.Context) error {
		if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
			return huma.Error403Forbidden("only the owner's own session can press it")
		}
		return nil
	}
	api.Register(a, api.Scoped(huma.Operation{OperationID: "pages-list", Method: http.MethodGet, Path: "/api/v1/pages", Summary: "Pages that skills draw from their data", Tags: tags}, "data.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []PageInfo }, error) {
			l, err := s.List(ctx)
			return &struct{ Body []PageInfo }{Body: l}, errHTTP(err)
		})
	api.Register(a, api.Scoped(huma.Operation{OperationID: "pages-get", Method: http.MethodGet, Path: "/api/v1/pages/{skill}/{name}", Summary: "A page as it was drawn last; reading it draws nothing", Tags: tags}, "data.read"),
		func(ctx context.Context, in *struct {
			Skill string `path:"skill" maxLength:"64"`
			Name  string `path:"name" maxLength:"64"`
		},
		) (*struct{ Body PageShown }, error) {
			p, err := s.Get(ctx, in.Skill, in.Name)
			return &struct{ Body PageShown }{Body: p}, errHTTP(err)
		})
	api.Register(a, api.Scoped(huma.Operation{OperationID: "pages-tap", Method: http.MethodPost, Path: "/api/v1/pages/{skill}/{name}/tap", Summary: "Run the function behind a button of a page, once for a key (owner session only)", Tags: tags, MaxBodyBytes: 64 << 10}, "data.write"),
		func(ctx context.Context, in *struct {
			Skill string `path:"skill" maxLength:"64"`
			Name  string `path:"name" maxLength:"64"`
			Body  PagePress
		},
		) (*struct{ Body PageAnswer }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			r, err := s.Press(ctx, in.Skill, in.Name, in.Body)
			return &struct{ Body PageAnswer }{Body: r}, errHTTP(err)
		})
	api.Register(a, api.Scoped(huma.Operation{OperationID: "pages-ask", Method: http.MethodPost, Path: "/api/v1/pages/{skill}/{name}/ask", Summary: "Open a chat with the agent about picked rows of a page (owner session only)", Tags: tags, MaxBodyBytes: 64 << 10}, "data.write"),
		func(ctx context.Context, in *struct {
			Skill string `path:"skill" maxLength:"64"`
			Name  string `path:"name" maxLength:"64"`
			Body  PageQuestion
		},
		) (*struct{ Body PageAnswer }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			r, err := s.Ask(ctx, in.Skill, in.Name, in.Body)
			return &struct{ Body PageAnswer }{Body: r}, errHTTP(err)
		})
}
