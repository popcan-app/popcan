package mail

import (
	"context"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
)

func callerCtx(ctx context.Context) context.Context {
	if _, ok := api.PrincipalFrom(ctx); ok {
		return ctx
	}
	return api.WithPrincipal(ctx, auth.Principal{Kind: "agent"})
}

func (s *Service) AccountsAs(ctx context.Context) (MailAccountList, error) {
	ctx = callerCtx(ctx)
	return s.AccountsFor(ctx, s.viewFor(ctx))
}

func (s *Service) SendersAs(ctx context.Context) ([]MailAccount, error) {
	ctx = callerCtx(ctx)
	v := s.viewFor(ctx)
	if v.agent && s.agentSend(ctx) == SendNever {
		return nil, ErrForbidden
	}
	rows, err := s.st.Q.MailAccountList(ctx)
	if err != nil {
		return nil, err
	}
	out := []MailAccount{}
	for _, r := range rows {
		a := s.toAccount(r, nil)
		if !a.Enabled || !a.CanSend || !v.sees(a.ID) {
			continue
		}
		if v.agent {
			a.Hook = nil
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Service) MessagesAs(ctx context.Context, f MailFilter) (MailMessageList, error) {
	ctx = callerCtx(ctx)
	f.view = s.viewFor(ctx)
	return s.Messages(ctx, f)
}

func (s *Service) MessageAs(ctx context.Context, id string) (MailMessage, error) {
	ctx = callerCtx(ctx)
	return s.MessageFor(ctx, id, s.viewFor(ctx))
}
