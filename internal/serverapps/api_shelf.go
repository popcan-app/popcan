package serverapps

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type webp struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Body         []byte
}

func shown(b []byte, err error) (*webp, error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &webp{ContentType: "image/webp", CacheControl: "private, max-age=86400", Body: b}, nil
}

func registerShelf(s *api.Server, svc ShelfService, op operation) {
	at := func(id, path, summary string) huma.Operation {
		o := op(id, http.MethodGet, "", summary, ScopeRead)
		o.Path = "/api/v1/server-shelf" + path
		return o
	}
	api.Register(s, at("server-shelf-list", "", "The apps Popcan checked itself, by what they are for"),
		func(ctx context.Context, _ *none) (*body[ServerShelf], error) { return answer(svc.Shelf(ctx)) })
	api.Register(s, at("server-shelf-get", "/{app}", "One checked app with its file, which is installed like any other"),
		func(ctx context.Context, in *AppPath) (*body[ServerAppOffered], error) {
			return answer(svc.Offered(ctx, in.App))
		})
	api.Register(s, at("server-shelf-more", "/more", "Apps of a public list that Popcan did not test, and the categories of the shop. Nobody outside is asked"),
		func(ctx context.Context, _ *none) (*body[ServerShelfMore], error) { return answer(svc.More(ctx)) })
	api.Register(s, at("server-shelf-more-get", "/more/{app}", "One app Popcan did not test, with its file, which is checked and installed like any other"),
		func(ctx context.Context, in *AppPath) (*body[ServerAppMoreOffered], error) {
			return answer(svc.MoreOffered(ctx, in.App))
		})
	image := func(id, path, summary string) huma.Operation {
		o := at(id, path, summary)
		o.Responses = map[string]*huma.Response{"200": {Description: "WebP", Content: map[string]*huma.MediaType{"image/webp": {}}}}
		return o
	}
	api.Register(s, image("server-shelf-icon", "/icons/{app}", "The icon of an app of the shop"),
		func(_ context.Context, in *AppPath) (*webp, error) { return shown(svc.Icon(in.App)) })
	api.Register(s, image("server-shelf-picture", "/pictures/{app}/{number}", "A picture of an app of the shop"),
		func(_ context.Context, in *struct {
			AppPath
			Number int `path:"number" minimum:"1" maximum:"3"`
		},
		) (*webp, error) {
			return shown(svc.Picture(in.App, in.Number))
		})
	api.Register(s, op("server-apps-card-seen", http.MethodPost, "/{app}/card/seen", "Say that the owner has seen how to sign in to an app for the first time (owner only)", ""),
		func(ctx context.Context, in *AppPath) (*body[ServerAppDetail], error) {
			return answer(svc.SeeCard(ctx, in.App))
		})
}
