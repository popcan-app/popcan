package mail

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/linkopen"
)

const tag = "Mail"

func apiErr(err error) error {
	var check *CheckError
	switch {
	case errors.As(err, &check):
		return api.Coded(http.StatusUnprocessableEntity, check.Class, "the mailbox did not open: "+check.Class)
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("check the mailbox settings")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("too many mailboxes")
	case errors.Is(err, ErrNoSMTP), errors.Is(err, ErrNoSender):
		return huma.Error409Conflict("this mailbox has no outgoing server")
	case errors.Is(err, ErrUnsure):
		return huma.Error502BadGateway("the message may have been sent; look at the mailbox before sending it again")
	case errors.Is(err, ErrSend):
		return huma.Error502BadGateway("the outgoing server did not take the message")
	case errors.Is(err, ErrUnavailable):
		return huma.Error503ServiceUnavailable("the mail server could not be reached")
	case errors.Is(err, linkopen.ErrRefused):
		return api.Coded(http.StatusConflict, "link-refused", "this link is not https or leads to a private address, so it was not opened")
	case errors.Is(err, ErrNoPhone):
		return api.Coded(http.StatusServiceUnavailable, "phone", "the phone did not open the link")
	case errors.Is(err, ErrForbidden):
		return huma.Error403Forbidden("the owner does not let agents do this")
	case errors.Is(err, ErrExists):
		return huma.Error409Conflict("already exists")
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

type idIn struct {
	ID string `path:"id" maxLength:"40"`
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, op("mail-accounts-list", http.MethodGet, "/api/v1/mail/accounts", "List mailboxes", "mail.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body MailAccountList }, error) {
			l, err := svc.AccountsFor(ctx, svc.viewFor(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailAccountList }{Body: l}, nil
		})
	api.Register(s, op("mail-accounts-create", http.MethodPost, "/api/v1/mail/accounts", "Add a mailbox once its incoming server took the password (422 with auth, connect, server, secret or invalid when not)", "mail.write"),
		func(ctx context.Context, in *struct{ Body MailAccountInput }) (*struct{ Body MailAccount }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			if err := svc.Check(ctx, "", in.Body); err != nil {
				return nil, apiErr(err)
			}
			a, err := svc.Create(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailAccount }{Body: a}, nil
		})
	api.Register(s, op("mail-accounts-update", http.MethodPut, "/api/v1/mail/accounts/{id}", "Change a mailbox; empty secrets keep the stored ones, and another connection is tried first as for a new one", "mail.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body MailAccountInput
		},
		) (*struct{ Body MailAccount }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			if err := svc.Check(ctx, in.ID, in.Body); err != nil {
				return nil, apiErr(err)
			}
			a, err := svc.Update(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailAccount }{Body: a}, nil
		})
	api.Register(s, op("mail-accounts-delete", http.MethodDelete, "/api/v1/mail/accounts/{id}", "Remove a mailbox, its stored mail and its Stash entries", "mail.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID))
		})
	api.Register(s, op("mail-accounts-agents", http.MethodPut, "/api/v1/mail/agent-mailboxes", "Choose which of the present mailboxes agents may see (owner session only)", "mail.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				See       string   `json:"see" enum:"every,none,some" doc:"every: all there are now; a mailbox added later stays hidden until it is answered for"`
				Mailboxes []string `json:"mailboxes,omitempty" maxItems:"20" doc:"The ids to show, with some"`
			}
		},
		) (*struct{ Body MailAccountList }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.ShowAgents(ctx, in.Body.See, in.Body.Mailboxes)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailAccountList }{Body: l}, nil
		})
	api.Register(s, op("mail-accounts-sync", http.MethodPost, "/api/v1/mail/accounts/{id}/sync", "Check a mailbox for new mail now", "mail.write"),
		func(ctx context.Context, in *idIn) (*struct {
			Body struct {
				Added   int         `json:"added"`
				Account MailAccount `json:"account"`
			}
		}, error,
		) {
			if !svc.viewFor(ctx).sees(in.ID) {
				return nil, apiErr(ErrNotFound)
			}
			n, err := svc.SyncNow(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			a, err := svc.Account(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			o := &struct {
				Body struct {
					Added   int         `json:"added"`
					Account MailAccount `json:"account"`
				}
			}{}
			o.Body.Added, o.Body.Account = n, a
			return o, nil
		})
	api.Register(s, op("mail-messages-list", http.MethodGet, "/api/v1/mail/messages", "List stored mail, newest first", "mail.read"),
		func(ctx context.Context, in *struct {
			Account string `query:"account" maxLength:"40"`
			Codes   bool   `query:"codes"`
			Q       string `query:"q" maxLength:"100"`
			Cursor  string `query:"cursor" maxLength:"128"`
			Limit   int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body MailMessageList }, error) {
			l, err := svc.Messages(ctx, MailFilter{Account: in.Account, Codes: in.Codes, Q: in.Q, Cursor: in.Cursor, Limit: in.Limit, view: svc.viewFor(ctx)})
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailMessageList }{Body: l}, nil
		})
	api.Register(s, op("mail-messages-get", http.MethodGet, "/api/v1/mail/messages/{id}", "Get one message as plain text", "mail.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body MailMessage }, error) {
			m, err := svc.MessageFor(ctx, in.ID, svc.viewFor(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailMessage }{Body: m}, nil
		})
	registerMore(s, svc)
	api.Register(s, op("mail-messages-open-link", http.MethodPost, "/api/v1/mail/messages/{id}/open-link", "Open the sign-in or confirm link of a message on the phone (owner session only)", "mail.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			if err := svc.OpenLink(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			return nil, nil
		})
}
