package numbers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/telephony"
)

const (
	tag         = "Numbers"
	maxHookBody = 256 << 10
)

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("check the fields")
	case errors.Is(err, ErrLong):
		return api.Coded(http.StatusUnprocessableEntity, "too-long", "the text is too long for this line; it takes 264 characters as four SMS")
	case errors.Is(err, ErrEmergency):
		return api.Coded(http.StatusUnprocessableEntity, "emergency", "this is an emergency number; Popcan sends no SMS to it, use a phone with a SIM card")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("too many services")
	case errors.Is(err, ErrNoSMS):
		return huma.Error409Conflict("this line cannot send SMS")
	case errors.Is(err, ErrProvider):
		return huma.Error422UnprocessableEntity("the provider refused these credentials")
	case errors.Is(err, ErrUnsure):
		return huma.Error502BadGateway("the message may have been sent; check with the provider before sending it again")
	case errors.Is(err, ErrResending):
		return huma.Error409Conflict("the message is being sent again")
	case errors.Is(err, ErrSend):
		return huma.Error502BadGateway("the provider did not take the message")
	case errors.Is(err, ErrForbidden):
		return huma.Error403Forbidden("the owner does not allow this for agents")
	case errors.Is(err, ErrPaused):
		return huma.Error409Conflict("the monthly spending limit is reached; sending is paused")
	case errors.Is(err, ErrRelease):
		return huma.Error502BadGateway("the provider did not release the number")
	case errors.Is(err, ErrConfirm):
		return huma.Error422UnprocessableEntity("type the number to confirm")
	case errors.Is(err, ErrNoAgent):
		return huma.Error409Conflict("turn on the built-in agent and allow an external model first")
	case errors.Is(err, ErrDraft):
		return huma.Error502BadGateway("the agent wrote no draft")
	case errors.Is(err, ErrPriceUnknown):
		return huma.Error409Conflict("the price of an SMS on this service is not known yet, so the money limit cannot be enforced; remove the money limit and use the message limit")
	case errors.Is(err, ErrPartial):
		return huma.Error502BadGateway("the provider sent only part of the message")
	case errors.Is(err, ErrTooMany):
		return huma.Error429TooManyRequests("too many messages already wait for the owner's approval")
	}
	return api.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

func ownerOnly(ctx context.Context) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner's own session can do this")
	}
	return nil
}

func viewer(ctx context.Context) Viewer {
	p, _ := api.PrincipalFrom(ctx)
	return Viewer{Owner: p.Kind == "owner", TokenID: p.TokenID}
}

// NumbersDisconnected is what a removed service leaves behind.
type NumbersDisconnected struct {
	PhonesLeft int `json:"phonesLeft" doc:"How many telephones of Popcan stay on a box in the home network because it did not let Popcan remove them"`
}

type idIn struct {
	ID string `path:"id" maxLength:"40"`
}

type Origin func(ctx context.Context) string

func Register(s *api.Server, svc *Service, origin Origin) {
	api.Register(s, op("numbers-overview", http.MethodGet, "/api/v1/numbers", "Services, lines, unread count and blocked numbers", "numbers.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body NumbersOverview }, error) {
			o, err := svc.Overview(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			if svc.readPolicy(ctx, viewer(ctx)) != ReadEverything {
				o.Blocked = []string{}
			}
			if origin != nil {
				o.HookOrigin = strings.TrimRight(origin(ctx), "/")
			}
			return &struct{ Body NumbersOverview }{Body: o}, nil
		})
	api.Register(s, op("numbers-accounts-create", http.MethodPost, "/api/v1/numbers/accounts", "Connect a provider account and import its numbers", "numbers.write"),
		func(ctx context.Context, in *struct{ Body NumbersAccountInput }) (*struct{ Body NumbersAccount }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			a, err := svc.Connect(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body NumbersAccount }{Body: a}, nil
		})
	api.Register(s, op("numbers-accounts-update", http.MethodPut, "/api/v1/numbers/accounts/{id}", "Change a provider account; an empty secret keeps the stored one", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body NumbersAccountInput
		},
		) (*struct{ Body NumbersAccount }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			a, err := svc.UpdateAccount(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body NumbersAccount }{Body: a}, nil
		})
	api.Register(s, op("numbers-accounts-refresh", http.MethodPost, "/api/v1/numbers/accounts/{id}/refresh", "Check the credentials and import new numbers", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body NumbersAccount }, error) {
			a, err := svc.Refresh(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body NumbersAccount }{Body: a}, nil
		})
	api.Register(s, op("numbers-accounts-delete", http.MethodDelete, "/api/v1/numbers/accounts/{id}", "Disconnect a provider: its lines, messages, calls and Stash entry go, and with sip the SIP accounts of its lines too", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID  string `path:"id" maxLength:"40"`
			SIP bool   `query:"sip" doc:"Remove the SIP accounts that carry the calls of its lines too; without it they stay and have no line"`
		},
		) (*struct{ Body NumbersDisconnected }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			left, err := svc.Disconnect(ctx, in.ID, in.SIP)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body NumbersDisconnected }{NumbersDisconnected{PhonesLeft: left}}, nil
		})
	api.Register(s, op("numbers-lines-update", http.MethodPut, "/api/v1/numbers/lines/{id}", "Rename a line, change its colour, turn it on or off", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body NumbersLineInput
		},
		) (*struct{ Body NumbersLine }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.UpdateLine(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body NumbersLine }{Body: l}, nil
		})
	api.Register(s, op("numbers-threads-list", http.MethodGet, "/api/v1/numbers/threads", "Conversations, newest first", "numbers.read"),
		func(ctx context.Context, in *struct {
			Line   string `query:"line" maxLength:"40"`
			Cursor string `query:"cursor" maxLength:"128"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body SmsThreadList }, error) {
			l, err := svc.Threads(ctx, viewer(ctx), in.Line, in.Cursor, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SmsThreadList }{Body: l}, nil
		})
	api.Register(s, op("numbers-threads-get", http.MethodGet, "/api/v1/numbers/threads/{id}", "A conversation with its latest 200 messages", "numbers.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body SmsThreadDetail }, error) {
			t, err := svc.Thread(ctx, viewer(ctx), in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SmsThreadDetail }{Body: t}, nil
		})
	api.Register(s, op("numbers-threads-update", http.MethodPatch, "/api/v1/numbers/threads/{id}", "Mark a conversation read or unread", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Unread bool `json:"unread"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.MarkThread(ctx, in.ID, in.Body.Unread))
		})
	api.Register(s, op("numbers-threads-delete", http.MethodDelete, "/api/v1/numbers/threads/{id}", "Delete a conversation from this server", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.DeleteThread(ctx, in.ID))
		})
	api.Register(s, op("numbers-block", http.MethodPost, "/api/v1/numbers/blocked", "Block or unblock a number; SMS from it are put aside, unread and in no notice, and its calls refused", "numbers.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Number  string `json:"number" maxLength:"64"`
				Blocked bool   `json:"blocked"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Block(ctx, in.Body.Number, in.Body.Blocked))
		})
	api.Register(s, op("numbers-send", http.MethodPost, "/api/v1/numbers/send", "Send an SMS from a line; an agent's send follows the owner's policy and limits, and above a limit it waits in their Inbox (status pending, note says which limit). Do not send it again or split it up", "numbers.write"),
		func(ctx context.Context, in *struct{ Body SmsSendInput }) (*struct{ Body SmsSendResult }, error) {
			v := viewer(ctx)
			if v.Owner {
				ctx = telephony.WithPerson(ctx)
			}
			r, err := svc.Send(ctx, v, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SmsSendResult }{Body: r}, nil
		})
	api.Register(s, op("numbers-draft", http.MethodPost, "/api/v1/numbers/threads/{id}/draft", "Draft a reply with the built-in agent", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct {
			Body struct {
				Text string `json:"text"`
			}
		}, error,
		) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			text, err := svc.Draft(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			o := &struct {
				Body struct {
					Text string `json:"text"`
				}
			}{}
			o.Body.Text = text
			return o, nil
		})
	api.Register(s, op("numbers-lines-release", http.MethodPost, "/api/v1/numbers/lines/{id}/release", "Release a number at the provider, or unlink it when the provider cannot", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Confirm string `json:"confirm" maxLength:"64"`
			}
		},
		) (*struct{ Body NumbersRelease }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			r, err := svc.Release(ctx, in.ID, in.Body.Confirm)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body NumbersRelease }{Body: r}, nil
		})
	api.Register(s, op("numbers-usage", http.MethodGet, "/api/v1/numbers/usage", "This month's recorded spend, provider balances and the spending limit", "numbers.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body NumbersUsage }, error) {
			u, err := svc.Usage(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body NumbersUsage }{Body: u}, nil
		})
	api.Register(s, op("numbers-calls", http.MethodGet, "/api/v1/numbers/calls", "Recent calls, newest first", "numbers.read"),
		func(ctx context.Context, in *struct {
			Limit int `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct {
			Body struct {
				Items []NumbersCall `json:"items"`
			}
		}, error,
		) {
			c, err := svc.Calls(ctx, viewer(ctx), in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			o := &struct {
				Body struct {
					Items []NumbersCall `json:"items"`
				}
			}{}
			o.Body.Items = c
			return o, nil
		})
	h := svc.HookHandler(origin)
	s.Mux.Handle("POST "+HookPath+"{hook}", h)
	s.Mux.Handle("GET "+HookPath+"{hook}", h)
}

func PublicURL(r *http.Request, origin string) string {
	base := strings.TrimRight(origin, "/")
	if base == "" {
		base = api.OriginOf(r)
	}
	return base + r.URL.RequestURI()
}

func (s *Service) HookHandler(origin Origin) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxHookBody+1))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if len(body) > maxHookBody {
			http.Error(w, "too large", http.StatusRequestEntityTooLarge)
			return
		}
		o := ""
		if origin != nil {
			o = origin(r.Context())
		}
		reply, err := s.Hook(r.Context(), r.PathValue("hook"), telephony.Request{Method: r.Method, URL: PublicURL(r, o), Header: r.Header.Clone(), Body: body})
		switch {
		case err == nil:
			if reply.ContentType != "" {
				w.Header().Set("Content-Type", reply.ContentType)
			}
			w.Header().Set("X-Content-Type-Options", "nosniff")
			status := reply.Status
			if status == 0 {
				status = http.StatusOK
			}
			w.WriteHeader(status)
			_, _ = w.Write(reply.Body)
		case errors.Is(err, ErrHookUnknown):
			http.Error(w, "not found", http.StatusNotFound)
		case errors.Is(err, ErrHookAuth):
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		case errors.Is(err, ErrHookBad):
			http.Error(w, "bad request", http.StatusBadRequest)
		default:
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		}
	})
}
