package webhooks

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type WebhookInput struct {
	Name    string   `json:"name" minLength:"1" maxLength:"60"`
	URL     string   `json:"url,omitempty" maxLength:"2048" doc:"http or https address; empty on an update keeps the current one"`
	Events  []string `json:"events" minItems:"1" maxItems:"4" enum:"task.failed,backup.finished,backup.failed,call.transcribed"`
	Enabled bool     `json:"enabled"`
}

type CreatedWebhook struct {
	Webhook Webhook `json:"webhook"`
	Key     string  `json:"key" doc:"Signing key, returned once"`
}

type WebhookTest struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("webhook not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid webhook")
	case errors.Is(err, ErrLimit):
		return huma.Error409Conflict("too many webhooks")
	case errors.Is(err, ErrSecret):
		return huma.Error503ServiceUnavailable("the Stash is unavailable")
	}
	return api.Err(err)
}

func owner(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner can use webhooks")
	}
	return nil
}

func Register(s *api.Server, svc *Service) {
	op := func(id, method, path, summary, scope string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Webhooks"}}, scope)
	}
	type idIn struct {
		ID string `path:"id" maxLength:"40"`
	}
	api.Register(s, op("webhooks-list", http.MethodGet, "/api/v1/webhooks", "Outgoing webhooks without their addresses (owner only)", "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Webhook }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			l, err := svc.List(ctx)
			return &struct{ Body []Webhook }{Body: l}, errHTTP(err)
		})
	api.Register(s, op("webhooks-create", http.MethodPost, "/api/v1/webhooks", "Add a webhook; the signing key is returned once (owner only)", "settings.write"),
		func(ctx context.Context, in *struct{ Body WebhookInput }) (*struct{ Body CreatedWebhook }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			w, key, err := svc.Create(ctx, Input(in.Body))
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body CreatedWebhook }{Body: CreatedWebhook{Webhook: w, Key: key}}, nil
		})
	api.Register(s, op("webhooks-update", http.MethodPut, "/api/v1/webhooks/{id}", "Change a webhook (owner only)", "settings.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body WebhookInput
		},
		) (*struct{ Body Webhook }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			w, err := svc.Update(ctx, in.ID, Input(in.Body))
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body Webhook }{Body: w}, nil
		})
	api.Register(s, op("webhooks-delete", http.MethodDelete, "/api/v1/webhooks/{id}", "Delete a webhook and what it still had to send (owner only)", "settings.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, errHTTP(svc.Delete(ctx, in.ID))
		})
	api.Register(s, op("webhooks-test", http.MethodPost, "/api/v1/webhooks/{id}/test", "Send a test event now (owner only)", "settings.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body WebhookTest }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			err := svc.Test(ctx, in.ID)
			if errors.Is(err, ErrNotFound) || errors.Is(err, ErrSecret) || errors.Is(err, ErrStorage) {
				return nil, errHTTP(err)
			}
			out := WebhookTest{OK: err == nil}
			if err != nil {
				out.Error = public(err).Error()
			}
			return &struct{ Body WebhookTest }{Body: out}, nil
		})
}
