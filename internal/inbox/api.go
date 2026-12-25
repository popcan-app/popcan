package inbox

import (
	"cmp"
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
	case errors.Is(err, ErrNoEffect):
		return api.Coded(http.StatusConflict, "no-effect", "your answer was taken but changed nothing; the request says why")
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

func answering(ctx context.Context, place string) context.Context {
	return In(ctx, cmp.Or(place, InPanel))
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
			seen := make([]InboxItem, 0, len(items))
			for _, it := range items {
				if it, ok := svc.shown(ctx, it); ok {
					seen = append(seen, it)
				}
			}
			items = seen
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
			it, ok := svc.shown(ctx, it)
			if !ok {
				return nil, apiErr(ErrNotFound)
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
	api.Register(s, op("inbox-decide", http.MethodPost, "/api/v1/inbox/{id}/decision", "Allow a risky step, or decline any request; 409 no-effect when the answer changed nothing (owner session only)", "inbox.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Decision string `json:"decision" enum:"allow-once,allow-always,deny" doc:"A question and a sign-in take only deny"`
				Nonce    string `json:"nonce" maxLength:"64"`
				Place    string `json:"place,omitempty" enum:"home,bell,inbox,chat,app,task,voice" doc:"Where the owner answers, for the other windows"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Decide(answering(ctx, in.Body.Place), in.ID, in.Body.Nonce, Decision(in.Body.Decision)))
		})
	api.Register(s, op("inbox-answer", http.MethodPost, "/api/v1/inbox/{id}/answer", "Answer an agent's question; 409 no-effect when the answer changed nothing (owner session only)", "inbox.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Answer string `json:"answer" maxLength:"16384"`
				Nonce  string `json:"nonce" maxLength:"64"`
				Place  string `json:"place,omitempty" enum:"home,bell,inbox,chat,app,task,voice" doc:"Where the owner answers, for the other windows"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Answer(answering(ctx, in.Body.Place), in.ID, in.Body.Nonce, in.Body.Answer))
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
