package widgets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/widgetimage"
)

const (
	keyBurst   = 30
	keyEvery   = 2 * time.Second
	maxKeyed   = 512
	pictureOff = "pictures of widgets are not available"
)

// Keys are the keys that open one widget each, for an app that can only ask for an address (auth.Service).
type Keys interface {
	OpenWidget(ctx context.Context, widget, token string) (string, error)
	WidgetKey(ctx context.Context, widget string) (auth.WidgetKey, bool, error)
	CreateWidgetKey(ctx context.Context, widget, name string) (string, auth.WidgetKey, error)
	RevokeWidgetKey(ctx context.Context, widget string) error
}

// SetPictures gives the widgets what draws them as pictures and what keeps their keys.
func (s *Service) SetPictures(r *widgetimage.Renderer, k Keys) { s.pictures, s.keys = r, k }

// pace limits how often each key asks: a burst, then one request in keyEvery.
type pace struct {
	mu   sync.Mutex
	full map[string]time.Time // when the key has its whole burst again
}

func (p *pace) wait(id string, now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.full == nil {
		p.full = map[string]time.Time{}
	}
	if len(p.full) >= maxKeyed {
		for k, at := range p.full {
			if !at.After(now) {
				delete(p.full, k)
			}
		}
	}
	at := p.full[id]
	if at.Before(now) {
		at = now
	}
	if over := at.Add(keyEvery).Sub(now) - keyBurst*keyEvery; over > 0 {
		return over
	}
	p.full[id] = at.Add(keyEvery)
	return 0
}

func retryLater(status int, detail string, after time.Duration) error {
	seconds := max(int((after+time.Second-1)/time.Second), 1)
	return huma.ErrorWithHeaders(huma.NewError(status, detail), http.Header{"Retry-After": {strconv.Itoa(seconds)}})
}

// opened lets a caller without a session or a token in with the widget's key.
func (s *Service) opened(ctx context.Context, widget, header, key string) error {
	if _, ok := api.PrincipalFrom(ctx); ok {
		return nil
	}
	if v, ok := strings.CutPrefix(header, "Bearer "); ok {
		key = strings.TrimSpace(v)
	}
	if s.keys == nil || key == "" {
		return huma.Error401Unauthorized("sign in first")
	}
	id, err := s.keys.OpenWidget(ctx, widget, key)
	if err != nil {
		return huma.Error401Unauthorized("sign in first")
	}
	if after := s.pace.wait(id, s.now()); after > 0 {
		return retryLater(http.StatusTooManyRequests, "this address is asked too often", after)
	}
	return nil
}

func tagged(header, tag string) bool {
	return slices.ContainsFunc(strings.Split(header, ","), func(v string) bool {
		v = strings.TrimSpace(v)
		return v == "*" || strings.TrimPrefix(v, "W/") == tag
	})
}

func tagOf(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return `"` + hex.EncodeToString(sum[:12]) + `"`, nil
}

// SnapshotAsk is what a phone asks a snapshot or a picture with.
type SnapshotAsk struct {
	ID            string `path:"id" maxLength:"48"`
	Platform      string `query:"platform" required:"true" enum:"android,ios"`
	Size          string `query:"size" required:"true" enum:"s,m,l"`
	Key           string `query:"key" maxLength:"128" doc:"The widget's key, for an app that sends neither a session nor a header"`
	Authorization string `header:"Authorization" hidden:"true"`
	IfNoneMatch   string `header:"If-None-Match" maxLength:"512"`
}

type snapshotAnswer struct {
	Status         int
	CacheControl   string `header:"Cache-Control"`
	ETag           string `header:"ETag"`
	ReferrerPolicy string `header:"Referrer-Policy"`
	Body           *PhoneSnapshot
}

type pictureAnswer struct {
	Status         int
	ContentType    string `header:"Content-Type"`
	CacheControl   string `header:"Cache-Control"`
	ETag           string `header:"ETag"`
	Vary           string `header:"Vary"`
	ReferrerPolicy string `header:"Referrer-Policy"`
	Sniff          string `header:"X-Content-Type-Options"`
	Policy         string `header:"Content-Security-Policy"`
	Resource       string `header:"Cross-Origin-Resource-Policy"`
	Body           []byte
}

// WidgetKeyOut is the key of a widget's picture; Key itself is there only in the answer that made it.
type WidgetKeyOut struct {
	Exists   bool   `json:"exists"`
	Key      string `json:"key,omitempty" doc:"Shown once"`
	Created  int64  `json:"created,omitempty"`
	LastUsed int64  `json:"lastUsed,omitempty"`
	Lapses   int64  `json:"lapses,omitempty" doc:"When the key ends if nobody uses it before then"`
}

type keyAnswer struct {
	CacheControl string `header:"Cache-Control"`
	Body         WidgetKeyOut
}

func keyOut(k auth.WidgetKey, key string) *keyAnswer {
	return &keyAnswer{"no-store", WidgetKeyOut{Exists: true, Key: key, Created: k.Created, LastUsed: k.LastUsed, Lapses: k.Lapses}}
}

func (s *Service) snapshot(ctx context.Context, in *SnapshotAsk) (*snapshotAnswer, error) {
	if err := s.opened(ctx, in.ID, in.Authorization, in.Key); err != nil {
		return nil, err
	}
	v, err := s.Render(ctx, in.ID, in.Platform, in.Size)
	if err != nil {
		return nil, apiErr(err)
	}
	tag, err := tagOf(v)
	if err != nil {
		return nil, api.Err(err)
	}
	out := &snapshotAnswer{Status: http.StatusOK, CacheControl: "private, no-store", ETag: tag, ReferrerPolicy: "no-referrer", Body: &v}
	if tagged(in.IfNoneMatch, tag) {
		out.Status, out.Body = http.StatusNotModified, nil
	}
	return out, nil
}

func (s *Service) picture(ctx context.Context, masked func(context.Context, []byte) []byte, in *SnapshotAsk, scale int, theme string) (*pictureAnswer, error) {
	if err := s.opened(ctx, in.ID, in.Authorization, in.Key); err != nil {
		return nil, err
	}
	if s.pictures == nil {
		return nil, huma.Error503ServiceUnavailable(pictureOff)
	}
	v, err := s.Render(ctx, in.ID, in.Platform, in.Size)
	if err != nil {
		return nil, apiErr(err)
	}
	tree, err := json.Marshal(v.Tree)
	if err != nil {
		return nil, api.Err(err)
	}
	req := widgetimage.Request{Widget: masked(ctx, tree), Platform: v.Platform, Size: v.Size, Theme: theme, Scale: scale, Now: s.now()}
	out := &pictureAnswer{
		Status: http.StatusOK, ContentType: "image/png", CacheControl: "private, no-cache", ETag: `"` + req.Tag() + `"`,
		Vary: "Authorization, Cookie", ReferrerPolicy: "no-referrer", Sniff: "nosniff", Policy: "default-src 'none'; sandbox", Resource: "same-origin",
	}
	if tagged(in.IfNoneMatch, out.ETag) {
		out.Status = http.StatusNotModified
		return out, nil
	}
	out.Body, err = s.pictures.PNG(ctx, req)
	switch {
	case errors.Is(err, widgetimage.ErrInvalid):
		return nil, huma.Error422UnprocessableEntity("the widget cannot be drawn")
	case errors.Is(err, widgetimage.ErrBusy), errors.Is(err, context.DeadlineExceeded):
		return nil, retryLater(http.StatusServiceUnavailable, "too many pictures are being drawn", 5*time.Second)
	case err != nil:
		return nil, api.Err(err)
	}
	return out, nil
}

func ownerOnly(ctx context.Context) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("owner only")
	}
	return nil
}

func registerPictures(s *api.Server, svc *Service) {
	tags := []string{"Widgets"}
	api.Register(s, api.Keyed(api.Scoped(huma.Operation{OperationID: "widgets-render", Method: http.MethodGet, Path: "/api/v1/widgets/{id}/render", Summary: "A widget drawn for a phone's home screen in one size, with the links its presses open", Tags: tags}, "widgets.read")),
		func(ctx context.Context, in *SnapshotAsk) (*snapshotAnswer, error) { return svc.snapshot(ctx, in) })
	api.Register(s, api.Keyed(api.Scoped(huma.Operation{OperationID: "widgets-picture", Method: http.MethodGet, Path: "/api/v1/widgets/{id}/render.png", Summary: "A widget as a PNG for home-screen apps that show an address", Tags: tags}, "widgets.read")),
		func(ctx context.Context, in *struct {
			SnapshotAsk
			Scale int    `query:"scale" minimum:"1" maximum:"4" default:"2" doc:"Pixels for each dp"`
			Theme string `query:"theme" enum:"light,dark" default:"light"`
		},
		) (*pictureAnswer, error) {
			return svc.picture(ctx, s.Masked, &in.SnapshotAsk, in.Scale, in.Theme)
		})
	api.Register(s, huma.Operation{OperationID: "widgets-key", Method: http.MethodGet, Path: "/api/v1/widgets/{id}/key", Summary: "Whether the widget's picture has an address of its own (owner session only)", Tags: tags},
		func(ctx context.Context, in *widgetID) (*keyAnswer, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			if _, err := svc.get(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			k, ok, err := svc.keys.WidgetKey(ctx, in.ID)
			if err != nil {
				return nil, api.Err(err)
			}
			if !ok {
				return &keyAnswer{CacheControl: "no-store"}, nil
			}
			return keyOut(k, ""), nil
		})
	api.Register(s, huma.Operation{OperationID: "widgets-key-create", Method: http.MethodPost, Path: "/api/v1/widgets/{id}/key", Summary: "Make the key of a widget's picture and show it once; the key before it stops working (owner session only)", Tags: tags},
		func(ctx context.Context, in *widgetID) (*keyAnswer, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			w, err := svc.get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			if w.Hidden {
				return nil, apiErr(ErrNotFound)
			}
			key, k, err := svc.keys.CreateWidgetKey(ctx, w.ID, w.Title)
			if err != nil {
				return nil, api.Err(err)
			}
			return keyOut(k, key), nil
		})
	api.Register(s, huma.Operation{OperationID: "widgets-key-revoke", Method: http.MethodDelete, Path: "/api/v1/widgets/{id}/key", Summary: "Stop the address of a widget's picture (owner session only)", Tags: tags},
		func(ctx context.Context, in *widgetID) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, api.Err(svc.keys.RevokeWidgetKey(ctx, in.ID))
		})
}
