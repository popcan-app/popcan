package link

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "popcan.app"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrOff):
		return huma.Error409Conflict("the popcan.app link is switched off")
	case errors.Is(err, ErrUnpinned):
		return huma.Error503ServiceUnavailable("this build has no popcan.app root key")
	case errors.Is(err, ErrFetch), errors.Is(err, ErrDocument), errors.Is(err, ErrRollback):
		return huma.Error502BadGateway("popcan.app refused or unreachable")
	}
	return api.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

type localeIn struct {
	Locale string `query:"locale" maxLength:"35"`
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, op("link-status", http.MethodGet, "/api/v1/link", "State of the popcan.app link", "link.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body LinkStatus }, error) {
			return &struct{ Body LinkStatus }{Body: svc.Status(ctx)}, nil
		})
	api.Register(s, op("link-refresh", http.MethodPost, "/api/v1/link/refresh", "Fetch news and achievements from popcan.app now", "link.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body LinkStatus }, error) {
			if err := svc.Refresh(ctx); err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body LinkStatus }{Body: svc.Status(ctx)}, nil
		})
	api.Register(s, op("link-news", http.MethodGet, "/api/v1/link/news", "News from popcan.app, pinned first, newest first", "link.read"),
		func(ctx context.Context, in *localeIn) (*struct{ Body LinkNews }, error) {
			return &struct{ Body LinkNews }{Body: svc.News(ctx, in.Locale)}, nil
		})
	api.Register(s, op("link-news-read", http.MethodPost, "/api/v1/link/news/{id}/read", "Mark a news item read", "link.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.MarkRead(ctx, in.ID))
		})
	api.Register(s, op("link-achievements", http.MethodGet, "/api/v1/link/achievements", "Achievements from the signed catalog and this ID's state", "link.read"),
		func(ctx context.Context, in *localeIn) (*struct{ Body LinkAchievements }, error) {
			return &struct{ Body LinkAchievements }{Body: svc.Achievements(ctx, in.Locale)}, nil
		})
	api.Register(s, op("link-support", http.MethodGet, "/api/v1/link/support", "Support amounts and this ID's support status", "link.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body LinkSupport }, error) {
			return &struct{ Body LinkSupport }{Body: svc.Support(ctx)}, nil
		})
}
