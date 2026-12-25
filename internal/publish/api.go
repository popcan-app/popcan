package publish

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
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNoLink):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, ErrWarning), errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrChanged):
		return api.Coded(http.StatusConflict, "changed", err.Error())
	case errors.Is(err, ErrUnseen):
		return api.Coded(http.StatusConflict, "preview", err.Error())
	case errors.Is(err, ErrNoAddress):
		return api.Coded(http.StatusConflict, "address", err.Error())
	case errors.Is(err, ErrTaken):
		return api.Coded(http.StatusConflict, "taken", err.Error())
	case errors.Is(err, ErrWaiting):
		return api.Coded(http.StatusConflict, "waiting", err.Error())
	case errors.Is(err, ErrPrivate), errors.Is(err, ErrTooMany):
		return huma.Error409Conflict(err.Error())
	}
	return api.Fail(err, "published pages failed")
}

type linkOut struct {
	Body struct {
		Link *SharedLink `json:"link,omitempty"`
	}
}

type previewOut struct {
	Body struct {
		URL string `json:"url" doc:"Opens the page of the workspace for an hour, for whoever has it"`
	}
}

// Register adds the operations. None has a scope, so they are the owner's session's alone: an agent may write a page and
// never publish one.
func Register(s *api.Server, svc *Service) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/shared-pages" + path, Summary: summary, Tags: []string{"Pages"}}
	}
	api.Register(s, op("shared-pages", http.MethodGet, "", "Pages for visitors, what of them is published and the links that open them (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body SharedPages }, error) {
			l, err := svc.List(ctx)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body SharedPages }{Body: l}, nil
		})
	api.Register(s, op("shared-page-publish", http.MethodPost, "/{name}/publish", "Give visitors the version of a page the owner saw; 409 with the code changed when the workspace holds another one, preview when they did not open its preview (owner only)"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
			Body struct {
				Version    string           `json:"version" maxLength:"64"`
				Understood bool             `json:"understood" doc:"The owner accepted the warning"`
				Ask        *bool            `json:"ask,omitempty" doc:"Ask the owner before each later update. Missing keeps what was chosen; at first it is off"`
				Link       *SharedLinkInput `json:"link,omitempty" doc:"A link to make with it"`
			}
		},
		) (*linkOut, error) {
			l, err := svc.Publish(ctx, in.Name, in.Body.Version, in.Body.Understood, in.Body.Ask, in.Body.Link)
			if err != nil {
				return nil, errHTTP(err)
			}
			out := &linkOut{}
			out.Body.Link = l
			return out, nil
		})
	api.Register(s, op("shared-page-updates-set", http.MethodPut, "/{name}/updates", "Choose whether the owner is asked before each update of a published page. New rights always ask. 409 with the code waiting when an update waits and version does not name it, changed when the workspace holds another one (owner only)"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
			Body struct {
				Ask     bool   `json:"ask"`
				Version string `json:"version,omitempty" maxLength:"64" doc:"The update that waits, which goes online when the question is turned off"`
			}
		},
		) (*struct{}, error) {
			return nil, errHTTP(svc.SetAsk(ctx, in.Name, in.Body.Ask, in.Body.Version))
		})
	api.Register(s, op("shared-page-withdraw", http.MethodDelete, "/{name}", "Make a page private and end all of its links at once (owner only)"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
		},
		) (*struct{}, error) {
			return nil, errHTTP(svc.Withdraw(ctx, in.Name))
		})
	api.Register(s, op("shared-page-link-create", http.MethodPost, "/{name}/links", "Make another link to a published page (owner only)"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
			Body SharedLinkInput
		},
		) (*linkOut, error) {
			l, err := svc.Link(ctx, in.Name, in.Body)
			if err != nil {
				return nil, errHTTP(err)
			}
			out := &linkOut{}
			out.Body.Link = l
			return out, nil
		})
	api.Register(s, op("shared-page-link-delete", http.MethodDelete, "/{name}/links/{id}", "End one link at once (owner only)"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
			ID   string `path:"id" maxLength:"40"`
		},
		) (*struct{}, error) {
			return nil, errHTTP(svc.Unlink(ctx, in.Name, in.ID))
		})
	api.Register(s, op("shared-page-preview", http.MethodPost, "/{name}/preview", "Open a page of the workspace in the owner's browser before it is published (owner only)"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
		},
		) (*previewOut, error) {
			at, err := svc.Preview(ctx, in.Name)
			if err != nil {
				return nil, errHTTP(err)
			}
			out := &previewOut{}
			out.Body.URL = at
			return out, nil
		})
}
