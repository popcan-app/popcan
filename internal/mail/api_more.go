package mail

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
)

type aliasBody struct{ Body MailAlias }

func registerMore(s *api.Server, svc *Service) {
	api.Register(s, op("mail-aliases-list", http.MethodGet, "/api/v1/mail/aliases", "List aliases with counts and the alias settings", "mail.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body MailAliasList }, error) {
			if v := svc.viewFor(ctx); v.agent && v.read == ReadNothing {
				return nil, apiErr(ErrForbidden)
			}
			l, err := svc.Aliases(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailAliasList }{Body: l}, nil
		})
	api.Register(s, op("mail-aliases-create", http.MethodPost, "/api/v1/mail/aliases", "Make a new alias named by the owner's naming setting; agents may call this for sign-ups", "mail.write"),
		func(ctx context.Context, in *struct{ Body MailAliasInput }) (*aliasBody, error) {
			a, err := svc.CreateAlias(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &aliasBody{Body: a}, nil
		})
	api.Register(s, op("mail-aliases-update", http.MethodPatch, "/api/v1/mail/aliases/{id}", "Turn an alias on or off or change its note", "mail.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body MailAliasPatch
		},
		) (*aliasBody, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			a, err := svc.PatchAlias(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &aliasBody{Body: a}, nil
		})
	api.Register(s, op("mail-aliases-delete", http.MethodDelete, "/api/v1/mail/aliases/{id}", "Remove an alias; mail to it is no longer tagged", "mail.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.DeleteAlias(ctx, in.ID))
		})
	api.Register(s, op("mail-aliases-senders", http.MethodGet, "/api/v1/mail/aliases/{id}/senders", "The senders whose mail reached an alias, most first", "mail.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body []MailSender }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.AliasSenders(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []MailSender }{Body: l}, nil
		})
	api.Register(s, op("mail-blocked-list", http.MethodGet, "/api/v1/mail/blocked", "List blocked senders", "mail.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []MailBlocked }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.Blocked(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []MailBlocked }{Body: l}, nil
		})
	api.Register(s, op("mail-blocked-create", http.MethodPost, "/api/v1/mail/blocked", "Block a sender address or a whole domain (@example.com); later mail goes to Trash", "mail.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Sender string `json:"sender" maxLength:"320"`
			}
		},
		) (*struct{ Body MailBlocked }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			b, err := svc.Block(ctx, in.Body.Sender)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailBlocked }{Body: b}, nil
		})
	api.Register(s, op("mail-blocked-delete", http.MethodDelete, "/api/v1/mail/blocked/{sender}", "Unblock a sender", "mail.write"),
		func(ctx context.Context, in *struct {
			Sender string `path:"sender" maxLength:"320"`
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Unblock(ctx, in.Sender))
		})
	api.Register(s, op("mail-agent-send", http.MethodPost, "/api/v1/mail/agent-send", "Send a message within the owner's limits; above them, or when the owner wants to be asked, it waits in their Inbox (status pending, note says which limit). Do not send it again or split it up", "mail.write"),
		func(ctx context.Context, in *struct{ Body MailSendInput }) (*struct{ Body MailAgentSend }, error) {
			r, err := svc.RequestSend(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailAgentSend }{Body: r}, nil
		})
	api.Register(s, op("mail-agent-send-get", http.MethodGet, "/api/v1/mail/agent-send/{id}", "The state of a send request", "mail.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body MailAgentSend }, error) {
			r, err := svc.AgentSend(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body MailAgentSend }{Body: r}, nil
		})
}
