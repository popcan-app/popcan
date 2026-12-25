package help

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/errtext"
)

const (
	Cookie = "popcan_help"
	scope  = "devices.write"
)

type Links struct {
	Current *Link  `json:"current,omitempty"`
	Recent  []Link `json:"recent" doc:"Links that ended lately, newest first"`
}

type Created struct {
	Link Link   `json:"link"`
	Path string `json:"path" doc:"The page to send to the helper, with the link's secret; shown only now"`
}

type Visit struct {
	Mode    string `json:"mode" enum:"view,control"`
	Display int    `json:"display"`
	Expires int64  `json:"expires"`
	Private bool   `json:"private" doc:"The owner is signing in on this screen, so nobody else sees it until they finish"`
}

func owner(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("help links are made by the owner's panel session")
	}
	return nil
}

func httpErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrGone):
		return huma.Error410Gone(err.Error())
	case errors.Is(err, ErrStore):
		return huma.Error503ServiceUnavailable("The helper's screen is closed, but Popcan could not store that the link ended. It keeps trying while the help page is open.")
	}
	return api.Fail(err, "help failed")
}

func (s *Service) visit(l Link) Visit {
	return Visit{Mode: l.Mode, Display: l.Display, Expires: l.Expires, Private: s.d.Private(l.Display)}
}

func Register(s *api.Server, h *Service) {
	s.PrefixSchemas(reflect.TypeFor[Link]().PkgPath(), "Help")
	tags := []string{"Help"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "help-create", Method: http.MethodPost, Path: "/api/v1/help", Summary: "Make a one-time link that shows the phone's screen to a helper, with or without control; it ends the link before (owner only)", Tags: tags}, scope),
		func(ctx context.Context, in *struct {
			Body struct {
				Mode    string `json:"mode" enum:"view,control" doc:"view shows the screen; control also takes the helper's taps and typing"`
				Minutes int    `json:"minutes,omitempty" minimum:"1" maximum:"60" doc:"How long the link works; 15 when not given"`
				Display int    `json:"display,omitempty" minimum:"0"`
			}
		},
		) (*struct{ Body Created }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			l, tok, err := h.Create(in.Body.Mode, in.Body.Minutes, in.Body.Display)
			if err != nil {
				return nil, httpErr(err)
			}
			return &struct{ Body Created }{Body: Created{Link: l, Path: "/help/" + tok}}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "help-list", Method: http.MethodGet, Path: "/api/v1/help", Summary: "The help link and the ones that ended lately (owner only)", Tags: tags}, scope),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Links }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			cur, recent := h.Links()
			if recent == nil {
				recent = []Link{}
			}
			return &struct{ Body Links }{Body: Links{Current: cur, Recent: recent}}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "help-revoke", Method: http.MethodDelete, Path: "/api/v1/help/{id}", Summary: "Take a help link back and close the helper's screen (owner only)", Tags: tags}, scope),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return nil, httpErr(h.Revoke(in.ID))
		})
	api.Register(s, api.Public(huma.Operation{OperationID: "help-claim", Method: http.MethodPost, Path: "/api/v1/help/claim", Summary: "Open a help link: the first visitor gets a key for the screen in a cookie, anyone after them nothing", Tags: tags}),
		func(ctx context.Context, in *struct {
			Body struct {
				Token string `json:"token" minLength:"1" maxLength:"100"`
			}
		},
		) (*struct {
			SetCookie http.Cookie `header:"Set-Cookie"`
			Body      Visit
		}, error,
		) {
			l, key, err := h.Claim(in.Body.Token)
			if err != nil {
				return nil, httpErr(err)
			}
			age := int(time.Until(time.Unix(l.Expires, 0)).Seconds())
			r := api.RequestFrom(ctx)
			return &struct {
				SetCookie http.Cookie `header:"Set-Cookie"`
				Body      Visit
			}{SetCookie: api.CookieFor(r, Cookie, key, max(age, 1)), Body: h.visit(l)}, nil
		})
	api.Register(s, api.Public(huma.Operation{OperationID: "help-visit", Method: http.MethodGet, Path: "/api/v1/help/visit", Summary: "What the helper's key opens, while its link works", Tags: tags}),
		func(ctx context.Context, in *struct {
			Key       string `cookie:"popcan_help"`
			SecureKey string `cookie:"__Host-popcan_help"`
		},
		) (*struct{ Body Visit }, error) {
			key := in.Key
			if api.RequestFrom(ctx).Secure {
				key = in.SecureKey
			}
			l, ok := h.Helper(key)
			if !ok {
				return nil, huma.Error410Gone(ErrGone.Error())
			}
			return &struct{ Body Visit }{Body: h.visit(l)}, nil
		})
	s.Mux.HandleFunc("GET /api/v1/help/screen", func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			http.Error(w, "cross-origin request", http.StatusForbidden)
			return
		}
		key := api.CookieOf(r, Cookie)
		if key == "" {
			http.Error(w, ErrGone.Error(), http.StatusGone)
			return
		}
		switch err := h.Watch(w, r, key); {
		case errors.Is(err, ErrPrivate):
			http.Error(w, errtext.Of(err), http.StatusConflict)
		case err != nil:
			http.Error(w, ErrGone.Error(), http.StatusGone)
		}
	})
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Scheme != "" && strings.EqualFold(u.Scheme+"://"+u.Host, api.OriginOf(r))
}
