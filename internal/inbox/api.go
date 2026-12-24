package inbox

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "Inbox"

type InboxListOut struct {
	Body struct {
		Items  []InboxItem `json:"items"`
		Next   string      `json:"next,omitempty"`
		Counts InboxCounts `json:"counts"`
	}
}

type idIn struct {
	ID string `path:"id" maxLength:"40"`
}

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrNotPending):
		return huma.Error409Conflict("this item is not waiting for an answer")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, ErrFull):
		return huma.Error429TooManyRequests("too many open requests")
	case errors.Is(err, ErrUnavailable):
		return huma.Error503ServiceUnavailable("the phone did not answer")
	case errors.Is(err, ErrGone):
		return huma.Error410Gone("the notification is no longer on the phone")
	case errors.Is(err, ErrNoAction):
		return huma.Error409Conflict("the notification no longer offers this action")
	case errors.Is(err, ErrOff):
		return huma.Error409Conflict("the phone is turned off")
	case errors.Is(err, ErrNoMoreTime):
		return huma.Error409Conflict("this request cannot wait any longer")
	}
	return api.Err(err)
}

func ownerOnly(ctx context.Context) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner's own session can answer")
	}
	return nil
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, op("inbox-list", http.MethodGet, "/api/v1/inbox", "List inbox items, newest first", "inbox.read"),
		func(ctx context.Context, in *struct {
			Filter string `query:"filter" enum:"all,needs,app,agent" default:"all"`
			Cursor string `query:"cursor" maxLength:"128"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*InboxListOut, error) {
			items, next, err := svc.List(ctx, Filter(in.Filter), in.Cursor, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			o := &InboxListOut{}
			o.Body.Items, o.Body.Next, o.Body.Counts = items, next, svc.Counts(ctx)
			return o, nil
		})
	api.Register(s, op("inbox-get", http.MethodGet, "/api/v1/inbox/{id}", "Get one inbox item", "inbox.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body InboxItem }, error) {
			it, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body InboxItem }{Body: it}, nil
		})
	api.Register(s, op("inbox-read", http.MethodPost, "/api/v1/inbox/{id}/read", "Mark an item as read", "inbox.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.MarkRead(ctx, in.ID))
		})
	api.Register(s, op("inbox-read-all", http.MethodPost, "/api/v1/inbox/read", "Mark everything as read", "inbox.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.MarkAllRead(ctx))
		})
	api.Register(s, op("inbox-done", http.MethodPost, "/api/v1/inbox/{id}/done", "Mark an item as done", "inbox.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.MarkDone(ctx, in.ID))
		})
	api.Register(s, op("inbox-decide", http.MethodPost, "/api/v1/inbox/{id}/decision", "Allow or deny a risky step (owner session only)", "inbox.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Decision string `json:"decision" enum:"allow-once,allow-always,deny"`
				Nonce    string `json:"nonce" maxLength:"64"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Decide(ctx, in.ID, in.Body.Nonce, Decision(in.Body.Decision)))
		})
	api.Register(s, op("inbox-answer", http.MethodPost, "/api/v1/inbox/{id}/answer", "Answer an agent's question (owner session only)", "inbox.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Answer string `json:"answer" maxLength:"16384"`
				Nonce  string `json:"nonce" maxLength:"64"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Answer(ctx, in.ID, in.Body.Nonce, in.Body.Answer))
		})
	api.Register(s, op("inbox-extend", http.MethodPost, "/api/v1/inbox/{id}/extend", "Give a pending approval or question more time (owner session only)", "inbox.write"),
		func(ctx context.Context, in *idIn) (*struct {
			Body struct {
				ExpiresAt int64 `json:"expiresAt" doc:"Unix time the request now waits until"`
			}
		}, error,
		) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			until, err := svc.Extend(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			out := &struct {
				Body struct {
					ExpiresAt int64 `json:"expiresAt" doc:"Unix time the request now waits until"`
				}
			}{}
			out.Body.ExpiresAt = until
			return out, nil
		})
	api.Register(s, op("inbox-reply", http.MethodPost, "/api/v1/inbox/{id}/reply", "Reply through the notification's reply action (owner session only)", "inbox.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Text string `json:"text" maxLength:"2000"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Reply(ctx, in.ID, in.Body.Text))
		})
	api.Register(s, op("inbox-action", http.MethodPost, "/api/v1/inbox/{id}/action", "Run one of the notification's actions (owner session only)", "inbox.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Action string `json:"action" maxLength:"60"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Act(ctx, in.ID, in.Body.Action))
		})
	api.Register(s, op("inbox-open", http.MethodPost, "/api/v1/inbox/{id}/open", "Open the notification, or its app when it is gone, on the phone (owner session only)", "inbox.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Open(ctx, in.ID))
		})
	api.Register(s, op("inbox-phone-mute-get", http.MethodGet, "/api/v1/inbox/mute", "Whether phone notifications are muted", "inbox.read"),
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Muted bool `json:"muted"`
			}
		}, error,
		) {
			o := &struct {
				Body struct {
					Muted bool `json:"muted"`
				}
			}{}
			o.Body.Muted = !svc.Forwarding(ctx)
			return o, nil
		})
	api.Register(s, op("inbox-phone-mute", http.MethodPut, "/api/v1/inbox/mute", "Mute notifications from the phone", "inbox.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.SetForwarding(ctx, false))
		})
	api.Register(s, op("inbox-phone-unmute", http.MethodDelete, "/api/v1/inbox/mute", "Unmute notifications from the phone", "inbox.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.SetForwarding(ctx, true))
		})
	api.Register(s, op("inbox-mute", http.MethodPost, "/api/v1/inbox/{id}/mute", "Mute the sender of an item", "inbox.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.Mute(ctx, in.ID))
		})
	api.Register(s, op("inbox-mutes-list", http.MethodGet, "/api/v1/inbox-mutes", "List muted senders", "inbox.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []InboxMute }, error) {
			m, err := svc.Mutes(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []InboxMute }{Body: m}, nil
		})
	api.Register(s, op("inbox-unmute", http.MethodDelete, "/api/v1/inbox-mutes/{key}", "Unmute a sender", "inbox.write"),
		func(ctx context.Context, in *struct {
			Key string `path:"key" maxLength:"200"`
		},
		) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.Unmute(ctx, in.Key))
		})
	api.Register(s, op("inbox-grants-list", http.MethodGet, "/api/v1/inbox-grants", "List standing approvals (allowed always)", "inbox.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []InboxGrant }, error) {
			g, err := svc.Grants(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []InboxGrant }{Body: g}, nil
		})
	api.Register(s, op("inbox-grant-revoke", http.MethodDelete, "/api/v1/inbox-grants/{key}", "Revoke a standing approval", "inbox.write"),
		func(ctx context.Context, in *struct {
			Key string `path:"key" maxLength:"200"`
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.RevokeGrant(ctx, in.Key))
		})
}
