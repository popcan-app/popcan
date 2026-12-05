package agent

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type AgentStatus struct {
	Enabled     bool     `json:"enabled"`
	Consent     bool     `json:"consent"`
	Provider    string   `json:"provider"`
	Model       string   `json:"model"`
	KeySet      bool     `json:"keySet"`
	Ready       bool     `json:"ready"`
	Problem     string   `json:"problem,omitempty"`
	DailyBudget int64    `json:"dailyBudget"`
	TokensToday int64    `json:"tokensToday"`
	Running     int      `json:"running"`
	Scopes      []string `json:"scopes"`
	Tools       []string `json:"tools"`
}

func (s *Service) Status(ctx context.Context) AgentStatus {
	st := s.d.Settings(ctx)
	out := AgentStatus{Enabled: st.Enabled, Consent: st.Consent, Provider: st.Provider, Model: st.Model, KeySet: st.APIKey != "", DailyBudget: st.DailyBudget, Scopes: append([]string{}, st.Scopes...), Tools: []string{}}
	if s.d.Usage != nil {
		out.TokensToday, _ = s.d.Usage.TokensToday(ctx)
	}
	if _, _, err := s.Ready(ctx); err != nil {
		out.Problem = err.Error()
	} else {
		out.Ready = true
	}
	out.Running = len(s.Live())
	for _, t := range s.d.Box.List(s.Caller(st)) {
		out.Tools = append(out.Tools, t.Name)
	}
	return out
}

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("chat not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrBusy), errors.Is(err, ErrBudget):
		return huma.Error429TooManyRequests(err.Error())
	case errors.Is(err, ErrDisabled), errors.Is(err, ErrNoConsent), errors.Is(err, ErrNoProvider), errors.Is(err, ErrRunning), errors.Is(err, ErrChatFull):
		return huma.Error409Conflict(err.Error())
	}
	return huma.Error500InternalServerError("the agent failed")
}

type chatOut struct{ Body Chat }

type viewOut struct{ Body ChatView }

type sendBody struct {
	Text string `json:"text" minLength:"1" maxLength:"16000"`
}

func Register(s *api.Server, svc *Service) {
	tags := []string{"Agent"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-status", Method: http.MethodGet, Path: "/api/v1/agent/status", Summary: "Whether the built-in agent can run, its model, budget and tools", Tags: tags}, "agent.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body AgentStatus }, error) {
			return &struct{ Body AgentStatus }{Body: svc.Status(ctx)}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chats", Method: http.MethodGet, Path: "/api/v1/agent/chats", Summary: "Chats with the built-in agent, newest first", Tags: tags}, "agent.read"),
		func(ctx context.Context, in *struct {
			Limit int `query:"limit" minimum:"0" maximum:"500"`
		},
		) (*struct{ Body []Chat }, error) {
			l, err := svc.List(ctx, in.Limit)
			return &struct{ Body []Chat }{Body: l}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-get", Method: http.MethodGet, Path: "/api/v1/agent/chats/{id}", Summary: "One chat with its messages and tool calls", Tags: tags}, "agent.read"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*viewOut, error) {
			v, err := svc.View(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &viewOut{Body: v}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-create", Method: http.MethodPost, Path: "/api/v1/agent/chats", Summary: "Start a chat, optionally with a first message", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			Body struct {
				Title  string `json:"title,omitempty" maxLength:"120"`
				Text   string `json:"text,omitempty" maxLength:"16000"`
				Device string `json:"device,omitempty" maxLength:"64"`
			}
		},
		) (*chatOut, error) {
			if in.Body.Text != "" {
				if _, _, err := svc.Ready(ctx); err != nil {
					return nil, errHTTP(err)
				}
			}
			title := in.Body.Title
			if title == "" {
				title = in.Body.Text
			}
			c, err := svc.Create(ctx, title, SourceChat, "", in.Body.Device)
			if err != nil {
				return nil, errHTTP(err)
			}
			if in.Body.Text != "" {
				if c, err = svc.Send(ctx, c.ID, in.Body.Text); err != nil {
					return nil, errHTTP(err)
				}
			}
			return &chatOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-send", Method: http.MethodPost, Path: "/api/v1/agent/chats/{id}/messages", Summary: "Send a message; the agent answers in the background", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body sendBody
		},
		) (*chatOut, error) {
			c, err := svc.Send(ctx, in.ID, in.Body.Text)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &chatOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-cancel", Method: http.MethodPost, Path: "/api/v1/agent/chats/{id}/cancel", Summary: "Stop a running chat", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*chatOut, error) {
			svc.Cancel(in.ID)
			c, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &chatOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-delete", Method: http.MethodDelete, Path: "/api/v1/agent/chats/{id}", Summary: "Delete a chat", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{}, error) {
			return &struct{}{}, errHTTP(svc.Delete(ctx, in.ID))
		})
}
