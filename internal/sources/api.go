package sources

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/runs"
)

type SourceRun struct {
	Run string `json:"run"`
}

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrRunning), errors.Is(err, ErrNotReady):
		return huma.Error409Conflict(strings.TrimPrefix(err.Error(), "sources: "))
	case errors.Is(err, runs.ErrQueueFull):
		return huma.Error429TooManyRequests("too many runs are waiting; try again soon")
	}
	return api.Err(err)
}

func Register(a *api.Server, s *Service) {
	tags := []string{"Skills"}
	api.Register(a, api.Scoped(huma.Operation{
		OperationID: "skills-sources", Method: http.MethodGet, Path: "/api/v1/skills/{slug}/sources", Tags: tags,
		Summary: "The sources of a widget module: when each last answered, when it runs next, and its state",
	}, "skills.read"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
		},
		) (*struct{ Body []SourceStatus }, error) {
			l, err := s.List(ctx, in.Slug)
			return &struct{ Body []SourceStatus }{Body: l}, errHTTP(err)
		})
	api.Register(a, api.Scoped(huma.Operation{
		OperationID: "skills-source-run", Method: http.MethodPost, Path: "/api/v1/skills/{slug}/sources/{source}/run", Tags: tags,
		Summary: "Run a source of a widget module now (owner session only)",
	}, "skills.run"),
		func(ctx context.Context, in *struct {
			Slug   string `path:"slug" maxLength:"64"`
			Source string `path:"source" maxLength:"64"`
		},
		) (*struct{ Body SourceRun }, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("only the owner's own session can run a source now")
			}
			id, err := s.Run(ctx, in.Slug, in.Source)
			return &struct{ Body SourceRun }{Body: SourceRun{Run: id}}, errHTTP(err)
		})
}
