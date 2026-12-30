package serverapps

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type picture struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Body         []byte
}

func shown(b []byte, kind string, err error) (*picture, error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &picture{ContentType: kind, CacheControl: "private, max-age=86400", Body: b}, nil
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
	image := func(id, path, summary string, kinds ...string) huma.Operation {
		o := at(id, path, summary)
		ok := &huma.Response{Description: "The picture", Content: map[string]*huma.MediaType{}}
		for _, k := range kinds {
			ok.Content[k] = &huma.MediaType{}
		}
		o.Responses = map[string]*huma.Response{"200": ok}
		return o
	}
	api.Register(s, image("server-shelf-icon", "/icons/{app}", "The icon of an app of the shop", "image/webp"),
		func(ctx context.Context, in *AppPath) (*picture, error) {
			b, err := svc.Icon(ctx, in.App)
			return shown(b, "image/webp", err)
		})
	api.Register(s, image("server-shelf-picture", "/pictures/{app}/{number}", "A picture of an app of the shop. This server gets it from its repository at the first request and keeps it", "image/jpeg", "image/png"),
		func(ctx context.Context, in *struct {
			AppPath
			Number int `path:"number" minimum:"1" maximum:"3"`
		},
		) (*picture, error) {
			return shown(svc.Picture(ctx, in.App, in.Number))
		})
	notice := at("server-shelf-notice", "/notice", "The notice the owner agrees to before the first look at the shop, and whether they did")
	api.Register(s, notice,
		func(ctx context.Context, _ *none) (*body[ServerShelfNotice], error) {
			return answer(svc.ShopNotice(ctx), nil)
		})
	agree := op("server-shelf-notice-agree", http.MethodPost, "", "Agree to the notice of the shop (owner only)", "")
	agree.Path = "/api/v1/server-shelf/notice"
	api.Register(s, agree,
		func(ctx context.Context, in *struct{ Body ServerShelfAgree }) (*body[ServerShelfNotice], error) {
			return answer(svc.AgreeShopNotice(ctx, in.Body.Version))
		})
	api.Register(s, op("server-apps-card-seen", http.MethodPost, "/{app}/card/seen", "Say that the owner has seen how to sign in to an app for the first time (owner only)", ""),
		func(ctx context.Context, in *AppPath) (*body[ServerAppDetail], error) {
			return answer(svc.SeeCard(ctx, in.App))
		})
}
