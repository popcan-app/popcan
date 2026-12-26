package serverapps

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func registerShelf(s *api.Server, svc ShelfService, op operation) {
	at := func(id, path, summary string) huma.Operation {
		o := op(id, http.MethodGet, "", summary, ScopeRead)
		o.Path = "/api/v1/server-shelf" + path
		return o
	}
	api.Register(s, at("server-shelf-list", "", "The apps Popcan checked itself, by what they are for"),
		func(ctx context.Context, _ *none) (*body[[]ServerAppOffer], error) { return answer(svc.Shelf(ctx)) })
	api.Register(s, at("server-shelf-get", "/{app}", "One checked app with its file, which is installed like any other"),
		func(ctx context.Context, in *AppPath) (*body[ServerAppOffered], error) {
			return answer(svc.Offered(ctx, in.App))
		})
	api.Register(s, op("server-apps-card-seen", http.MethodPost, "/{app}/card/seen", "Say that the owner has seen how to sign in to an app for the first time (owner only)", ""),
		func(ctx context.Context, in *AppPath) (*body[ServerAppDetail], error) {
			return answer(svc.SeeCard(ctx, in.App))
		})
}
