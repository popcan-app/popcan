package mail

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
)

func registerMore(s *api.Server, svc *Service) {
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
