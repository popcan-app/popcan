package mail

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "Mail"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("check the mailbox settings")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("too many mailboxes")
	case errors.Is(err, ErrNoSMTP):
		return huma.Error409Conflict("this mailbox has no outgoing server")
	case errors.Is(err, ErrNoOriginal):
		return huma.Error404NotFound("the original message was not kept")
	case errors.Is(err, ErrUnsure):
		return huma.Error502BadGateway("the message may have been sent; look at the mailbox before sending it again")
	case errors.Is(err, ErrSend):
		return huma.Error502BadGateway("the outgoing server did not take the message")
	case errors.Is(err, ErrUnavailable):
		return huma.Error503ServiceUnavailable("the mail server could not be reached")
	case errors.Is(err, ErrForbidden):
		return huma.Error403Forbidden("the owner does not let agents do this")
	case errors.Is(err, ErrNoDomain):
		return huma.Error409Conflict("set an alias domain first")
	case errors.Is(err, ErrExists):
		return huma.Error409Conflict("already exists")
	case errors.Is(err, ErrImage):
		return huma.Error502BadGateway("the image could not be loaded")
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
	api.Register(s, op("mail-accounts-list", http.MethodGet, "/api/v1/mail/accounts", "List mailboxes with unread counts", "mail.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body MailAccountList }, error) {
			l, err := svc.AccountsFor(ctx, svc.viewFor(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailAccountList }{Body: l}, nil
		})
	api.Register(s, op("mail-accounts-create", http.MethodPost, "/api/v1/mail/accounts", "Add a mailbox", "mail.write"),
		func(ctx context.Context, in *struct{ Body MailAccountInput }) (*struct{ Body MailAccount }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			a, err := svc.Create(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailAccount }{Body: a}, nil
		})
	api.Register(s, op("mail-accounts-update", http.MethodPut, "/api/v1/mail/accounts/{id}", "Change a mailbox; empty secrets keep the stored ones", "mail.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body MailAccountInput
		},
		) (*struct{ Body MailAccount }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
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
	api.Register(s, op("mail-accounts-sync", http.MethodPost, "/api/v1/mail/accounts/{id}/sync", "Check an IMAP mailbox for new mail now", "mail.write"),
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
			Folder  string `query:"folder" enum:"inbox,archive,trash,sent,all" default:"inbox"`
			Alias   string `query:"alias" maxLength:"40"`
			Codes   bool   `query:"codes"`
			Q       string `query:"q" maxLength:"100"`
			Cursor  string `query:"cursor" maxLength:"128"`
			Limit   int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body MailMessageList }, error) {
			folder := in.Folder
			if folder == "all" {
				folder = ""
			}
			l, err := svc.Messages(ctx, MailFilter{Account: in.Account, Folder: folder, Alias: in.Alias, Codes: in.Codes, Q: in.Q, Cursor: in.Cursor, Limit: in.Limit, view: svc.viewFor(ctx)})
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
	api.Register(s, op("mail-messages-update", http.MethodPatch, "/api/v1/mail/messages/{id}", "Mark a message read or unread, or move it to a folder", "mail.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body MailMessagePatch
		},
		) (*struct{ Body MailMessage }, error) {
			m, err := svc.PatchFor(ctx, in.ID, in.Body, svc.viewFor(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailMessage }{Body: m}, nil
		})
	api.Register(s, op("mail-messages-delete", http.MethodDelete, "/api/v1/mail/messages/{id}", "Move a message to Trash, or delete it when it is already there", "mail.write"),
		func(ctx context.Context, in *idIn) (*struct {
			Body struct {
				Deleted bool `json:"deleted"`
			}
		}, error,
		) {
			gone, err := svc.RemoveFor(ctx, in.ID, svc.viewFor(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			o := &struct {
				Body struct {
					Deleted bool `json:"deleted"`
				}
			}{}
			o.Body.Deleted = gone
			return o, nil
		})
	api.Register(s, op("mail-messages-original", http.MethodGet, "/api/v1/mail/messages/{id}/original", "Download the original message", "mail.read"),
		func(ctx context.Context, in *idIn) (*huma.StreamResponse, error) {
			raw, err := svc.OriginalFor(ctx, in.ID, svc.viewFor(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				hc.SetHeader("Content-Type", "text/plain; charset=utf-8")
				hc.SetHeader("Content-Length", strconv.Itoa(len(raw)))
				hc.SetHeader("Content-Disposition", `attachment; filename="message.eml"`)
				hc.SetHeader("X-Content-Type-Options", "nosniff")
				_, _ = hc.BodyWriter().Write(raw)
			}}, nil
		})
	api.Register(s, op("mail-send", http.MethodPost, "/api/v1/mail/send", "Send a message or a reply through the mailbox's outgoing server", "mail.write"),
		func(ctx context.Context, in *struct{ Body MailSendInput }) (*struct{ Body MailMessage }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			m, err := svc.Send(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailMessage }{Body: m}, nil
		})
	registerMore(s, svc)
	s.Mux.Handle("POST "+HookPath+"{hook}", svc.HookHandler())
}
