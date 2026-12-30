package link

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "popcan.app"

func apiErr(err error) error {
	var busy *Busy
	var phrase *PhraseError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &phrase):
		msg := phrase.Reason
		if phrase.Position > 0 {
			msg += ":" + strconv.Itoa(phrase.Position)
		}
		return huma.Error422UnprocessableEntity("invalid recovery phrase ("+msg+")", &huma.ErrorDetail{Location: "body.phrase", Message: msg})
	case errors.Is(err, ErrHasIdentity):
		return huma.Error409Conflict("this server already has a popcan.app ID")
	case errors.As(err, &busy):
		return huma.ErrorWithHeaders(huma.Error503ServiceUnavailable("popcan.app asks to retry later"), http.Header{"Retry-After": {retrySeconds(err)}})
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrOff):
		return huma.Error409Conflict("the popcan.app link is switched off")
	case errors.Is(err, ErrNoIdentity):
		return huma.Error409Conflict("this server has no popcan.app ID")
	case errors.Is(err, ErrMerged):
		return huma.Error409Conflict("this popcan.app ID was merged into another")
	case errors.Is(err, ErrDeleted):
		return huma.Error410Gone("this popcan.app ID was deleted")
	case errors.Is(err, ErrInput):
		return huma.Error422UnprocessableEntity("invalid input")
	case errors.Is(err, ErrUnpinned):
		return huma.Error503ServiceUnavailable("this build has no popcan.app root key")
	case errors.Is(err, ErrNotBuilt):
		return api.Coded(http.StatusNotImplemented, "not-built", "not built yet")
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

type Auth struct {
	SignIns api.SignIns
	Window  func(context.Context) time.Duration
}

func (a Auth) recent(ctx context.Context, now time.Time) error {
	if a.SignIns == nil || a.Window == nil {
		return huma.Error403Forbidden("only the owner's own session can do this")
	}
	return api.RecentOwner(ctx, a.SignIns, a.Window(ctx), now)
}

type LinkIDReplace struct {
	Replace bool `json:"replace,omitempty"`
}

type idReplaceIn struct {
	Body *LinkIDReplace
}

func (in *idReplaceIn) replace() bool { return in.Body != nil && in.Body.Replace }

type LinkExportRequested struct {
	RequestedAt int64 `json:"requestedAt"`
}

func Register(s *api.Server, svc *Service, auth Auth) {
	api.Register(s, op("link-status", http.MethodGet, "/api/v1/link", "State of the popcan.app link", "link.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body LinkStatus }, error) {
			return &struct{ Body LinkStatus }{Body: svc.Status(ctx)}, nil
		})
	api.Register(s, op("link-refresh", http.MethodPost, "/api/v1/link/refresh", "Fetch news, achievements and offers from popcan.app now", "link.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body LinkStatus }, error) {
			if err := svc.Refresh(ctx); err != nil && !errors.Is(err, ErrNoService) {
				return nil, apiErr(err)
			}
			return &struct{ Body LinkStatus }{Body: svc.Status(ctx)}, nil
		})
	api.Register(s, op("link-news", http.MethodGet, "/api/v1/link/news", "News from popcan.app, pinned first, newest first", "link.read"),
		func(ctx context.Context, in *struct {
			Locale string `query:"locale" maxLength:"35"`
			Filter string `query:"filter" enum:"all,unread,info,warning,critical,release,image,tip,product" default:"all"`
		},
		) (*struct{ Body LinkNews }, error) {
			return &struct{ Body LinkNews }{Body: svc.News(ctx, in.Locale, in.Filter)}, nil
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
	api.Register(s, op("link-hosting", http.MethodGet, "/api/v1/link/hosting", "Hosting providers and plans from popcan.app", "link.read"),
		func(ctx context.Context, in *struct {
			Locale string `query:"locale" maxLength:"35"`
			Sort   string `query:"sort" enum:"popular,price" default:"popular"`
		},
		) (*struct{ Body LinkHosting }, error) {
			return &struct{ Body LinkHosting }{Body: svc.Hosting(ctx, in.Locale, in.Sort)}, nil
		})
	api.Register(s, op("link-asset", http.MethodGet, "/api/v1/link/assets/{sha256}", "An image the signed bundle references (news image, achievement preview, provider logo)", "link.read"),
		func(ctx context.Context, in *struct {
			SHA256 string `path:"sha256" minLength:"64" maxLength:"64" pattern:"^[0-9a-f]{64}$"`
		},
		) (*huma.StreamResponse, error) {
			raw, ct, err := svc.Asset(ctx, in.SHA256)
			if err != nil {
				return nil, apiErr(err)
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				hc.SetHeader("Content-Type", ct)
				hc.SetHeader("Content-Length", strconv.Itoa(len(raw)))
				hc.SetHeader("Cache-Control", "private, max-age=86400, immutable")
				hc.SetHeader("Content-Security-Policy", "default-src 'none'; sandbox")
				hc.SetHeader("X-Content-Type-Options", "nosniff")
				_, _ = hc.BodyWriter().Write(raw)
			}}, nil
		})
	api.Register(s, op("link-support", http.MethodGet, "/api/v1/link/support", "Support amounts and this ID's support status", "link.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body LinkSupport }, error) {
			return &struct{ Body LinkSupport }{Body: svc.Support(ctx)}, nil
		})
	api.Register(s, op("link-support-pay", http.MethodPost, "/api/v1/link/support/pay", "A link to the payment site carrying a pay token signed by this server's ID", "link.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Scope []string `json:"scope,omitempty" maxItems:"3" enum:"checkout,history,cancel"`
			}
		},
		) (*struct{ Body LinkPayLink }, error) {
			if err := auth.recent(ctx, svc.opt.Now()); err != nil {
				return nil, err
			}
			l, err := svc.PayLink(ctx, in.Body.Scope)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body LinkPayLink }{Body: l}, nil
		})
	api.Register(s, op("link-id-delete", http.MethodPost, "/api/v1/link/id/delete", "Ask popcan.app to delete this server's ID and its data", "link.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := auth.recent(ctx, svc.opt.Now()); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.DeleteID(ctx))
		})
	api.Register(s, op("link-id-merge", http.MethodPost, "/api/v1/link/id/merge", "Merge another popcan.app ID, given by its phrase, into this server's ID", "link.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Phrase string `json:"phrase" minLength:"1" maxLength:"1024"`
			}
		},
		) (*struct{}, error) {
			if err := auth.recent(ctx, svc.opt.Now()); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.MergeFrom(ctx, in.Body.Phrase))
		})
	api.Register(s, op("link-id-export-request", http.MethodPost, "/api/v1/link/id/export", "Ask popcan.app for a sealed export of this server's ID data", "link.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body LinkExportRequested }, error) {
			if err := auth.recent(ctx, svc.opt.Now()); err != nil {
				return nil, err
			}
			at, err := svc.RequestExport(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body LinkExportRequested }{Body: LinkExportRequested{RequestedAt: at}}, nil
		})
	api.Register(s, op("link-id-export-download", http.MethodGet, "/api/v1/link/id/export", "Download the export once popcan.app has sealed it (404 while pending)", "link.write"),
		func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
			if err := auth.recent(ctx, svc.opt.Now()); err != nil {
				return nil, err
			}
			raw, err := svc.ReadExport(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				hc.SetHeader("Content-Type", "application/json")
				hc.SetHeader("Content-Length", strconv.Itoa(len(raw)))
				hc.SetHeader("Content-Disposition", `attachment; filename="popcan-id-export.json"`)
				hc.SetHeader("Cache-Control", "no-store")
				hc.SetHeader("X-Content-Type-Options", "nosniff")
				_, _ = hc.BodyWriter().Write(raw)
			}}, nil
		})
	api.Register(s, op("link-id-create", http.MethodPost, "/api/v1/link/id/create", "Create this server's popcan.app ID; the recovery phrase is in this response only", "link.write"),
		func(ctx context.Context, in *idReplaceIn) (*struct {
			CacheControl string `header:"Cache-Control"`
			Body         LinkCreatedID
		}, error,
		) {
			if err := auth.recent(ctx, svc.opt.Now()); err != nil {
				return nil, err
			}
			out, err := svc.CreateID(ctx, in.replace())
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct {
				CacheControl string `header:"Cache-Control"`
				Body         LinkCreatedID
			}{CacheControl: "no-store", Body: out}, nil
		})
	api.Register(s, op("link-id-words", http.MethodPost, "/api/v1/link/id/words", "The recovery phrase of this server's popcan.app ID, for the owner to write down", "link.write"),
		func(ctx context.Context, _ *struct{}) (*wordsOut, error) {
			if err := auth.recent(ctx, svc.opt.Now()); err != nil {
				return nil, err
			}
			out, err := svc.Words(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &wordsOut{CacheControl: "no-store", Body: out}, nil
		})
	api.Register(s, op("link-id-kept", http.MethodPost, "/api/v1/link/id/kept", "Note that the owner has written the recovery phrase down", "link.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.KeepWords(ctx))
		})
	api.Register(s, op("link-id-restore", http.MethodPost, "/api/v1/link/id/restore", "Restore this server's popcan.app ID from its recovery phrase", "link.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Phrase  string `json:"phrase" minLength:"1" maxLength:"1024"`
				Replace bool   `json:"replace,omitempty"`
			}
		},
		) (*struct{ Body LinkID }, error) {
			if err := auth.recent(ctx, svc.opt.Now()); err != nil {
				return nil, err
			}
			out, err := svc.RestoreID(ctx, in.Body.Phrase, in.Body.Replace)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body LinkID }{Body: out}, nil
		})
	api.Register(s, op("link-id-forget", http.MethodPost, "/api/v1/link/id/forget", "Forget this server's popcan.app ID here; popcan.app keeps it", "link.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := auth.recent(ctx, svc.opt.Now()); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.ForgetID(ctx))
		})
}
