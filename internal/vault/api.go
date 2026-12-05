package vault

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "Stash"

type SignIns interface {
	SignedInAt(ctx context.Context, token string) (time.Time, error)
}

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid entry")
	case errors.Is(err, ErrSlugTaken):
		return huma.Error409Conflict("this slug is taken")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("too many entries")
	case errors.Is(err, ErrUnresolved):
		return huma.Error422UnprocessableEntity("the reference cannot be resolved")
	case errors.Is(err, ErrKey):
		return huma.Error500InternalServerError("the stash key is unavailable")
	}
	return api.Err(err)
}

func actorOf(ctx context.Context) StashActor {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind == "owner" {
		return StashActor{Kind: "you"}
	}
	return StashActor{Kind: "mcp", Name: p.TokenID}
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

type idIn struct {
	ID string `path:"id" maxLength:"40"`
}

func Register(s *api.Server, svc *Service, signIns SignIns, window func(context.Context) time.Duration, now func() time.Time) {
	recent := func(ctx context.Context) error {
		p, _ := api.PrincipalFrom(ctx)
		if p.Kind != "owner" {
			return huma.Error403Forbidden("only the owner's own session can reveal values")
		}
		at, err := signIns.SignedInAt(ctx, api.RequestFrom(ctx).Session)
		if err != nil || now().Sub(at) > window(ctx) {
			return huma.NewError(http.StatusPreconditionRequired, "sign in again to reveal values")
		}
		return nil
	}
	api.Register(s, op("stash-list", http.MethodGet, "/api/v1/stash", "List Stash entries (never values)", "stash.read"),
		func(ctx context.Context, in *struct {
			Kind   string `query:"kind" enum:"password,otp,passkey,key,variable,persona,card,"`
			Q      string `query:"q" maxLength:"100"`
			Cursor string `query:"cursor" maxLength:"512"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body StashListResult }, error) {
			r, err := svc.List(ctx, in.Kind, in.Q, in.Cursor, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashListResult }{Body: r}, nil
		})
	api.Register(s, op("stash-get", http.MethodGet, "/api/v1/stash/{id}", "Get an entry without its value", "stash.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body StashEntry }, error) {
			e, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashEntry }{Body: e}, nil
		})
	api.Register(s, op("stash-create", http.MethodPost, "/api/v1/stash", "Create an entry", "stash.write"),
		func(ctx context.Context, in *struct{ Body StashInput }) (*struct{ Body StashEntry }, error) {
			e, err := svc.Create(ctx, in.Body, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashEntry }{Body: e}, nil
		})
	api.Register(s, op("stash-update", http.MethodPut, "/api/v1/stash/{id}", "Change an entry; the value changes only when sent", "stash.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body StashInput
		},
		) (*struct{ Body StashEntry }, error) {
			e, err := svc.Update(ctx, in.ID, in.Body, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashEntry }{Body: e}, nil
		})
	api.Register(s, op("stash-delete", http.MethodDelete, "/api/v1/stash/{id}", "Delete an entry", "stash.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID))
		})
	api.Register(s, op("stash-reveal", http.MethodPost, "/api/v1/stash/{id}/reveal", "Reveal a value (owner session signed in recently)", "stash.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body StashSecret }, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			v, err := svc.Reveal(ctx, in.ID, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashSecret }{Body: v}, nil
		})
	api.Register(s, op("stash-otp", http.MethodPost, "/api/v1/stash/{id}/otp", "The current one-time code (owner session signed in recently)", "stash.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body StashOTP }, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			v, err := svc.OTP(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashOTP }{Body: v}, nil
		})
	importOp := op("stash-import", http.MethodPost, "/api/v1/stash/import", "Import logins from a CSV export (owner session only)", "stash.write")
	importOp.MaxBodyBytes = 3 << 20
	api.Register(s, importOp,
		func(ctx context.Context, in *struct {
			Body struct {
				CSV string `json:"csv" maxLength:"1048576"`
			}
		},
		) (*struct{ Body StashImportResult }, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			r, err := svc.Import(ctx, []byte(in.Body.CSV), actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body StashImportResult }{Body: r}, nil
		})
}
