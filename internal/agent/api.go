package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type AgentStatus struct {
	Enabled         bool     `json:"enabled"`
	Consent         bool     `json:"consent"`
	Connection      string   `json:"connection,omitempty"`
	ConnectionName  string   `json:"connectionName,omitempty"`
	Provider        string   `json:"provider"`
	Model           string   `json:"model"`
	Connections     int      `json:"connections"`
	Ready           bool     `json:"ready"`
	Problem         string   `json:"problem,omitempty"`
	DailyBudget     int64    `json:"dailyBudget"`
	TokensToday     int64    `json:"tokensToday"`
	Running         int      `json:"running"`
	Scopes          []string `json:"scopes"`
	Tools           []string `json:"tools"`
	PopcanRules     string   `json:"popcanRules"`
	ApprovalMinutes int      `json:"approvalMinutes"`
}

func (s *Service) Status(ctx context.Context) AgentStatus {
	st := s.d.Settings(ctx)
	out := AgentStatus{Enabled: st.Enabled, Consent: st.Consent, DailyBudget: st.DailyBudget, Scopes: append([]string{}, st.Scopes...), Tools: []string{}, PopcanRules: PopcanRules, ApprovalMinutes: int(ApprovalTTL / time.Minute)}
	if conns, err := s.Connections(ctx); err == nil {
		out.Connections = len(conns)
		for _, c := range conns {
			if c.Default {
				out.Connection, out.ConnectionName, out.Provider, out.Model = c.ID, c.Name, c.Provider, c.Model
			}
		}
	}
	if s.d.Usage != nil {
		out.TokensToday, _ = s.d.Usage.TokensToday(ctx)
	}
	if err := s.Check(ctx, ""); err != nil {
		out.Problem = errtext.Of(err)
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
	case errors.Is(err, ErrConnNotFound):
		return huma.Error404NotFound("connection not found")
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrFileEmpty), errors.Is(err, ErrConnInvalid), errors.Is(err, host.ErrCode):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrOwnerOnly), errors.Is(err, ErrClientChat), errors.Is(err, ErrAppChat), errors.Is(err, ErrRename):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, host.ErrUnavailable):
		return huma.Error503ServiceUnavailable(err.Error())
	case errors.Is(err, ErrConnLimit), errors.Is(err, ErrConnExists), errors.Is(err, host.ErrNotReady), errors.Is(err, host.ErrSignedOut), errors.Is(err, host.ErrFailed), errors.Is(err, host.ErrNoSignIn):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrNoKey):
		return huma.Error503ServiceUnavailable(err.Error())
	case errors.Is(err, ErrFileSize):
		return huma.Error413RequestEntityTooLarge(err.Error())
	case errors.Is(err, ErrFilesSpace):
		return huma.NewError(http.StatusInsufficientStorage, err.Error())
	case errors.Is(err, ErrFileGone), errors.Is(err, ErrFilesFull):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrBusy), errors.Is(err, ErrBudget):
		return huma.Error429TooManyRequests(err.Error())
	case errors.Is(err, ErrDisabled), errors.Is(err, ErrNoConsent), errors.Is(err, ErrNoProvider), errors.Is(err, ErrRunning), errors.Is(err, ErrChatFull), errors.Is(err, ErrClientGone), errors.Is(err, ErrNoNext), errors.Is(err, ErrNextFull):
		return huma.Error409Conflict(err.Error())
	}
	return api.Fail(err, "the agent failed")
}

func connectHTTP(err error) error {
	code, status := connectCode(err)
	if code == "" {
		return errHTTP(err)
	}
	return api.Coded(status, code, err.Error())
}

// ConnectCodes are the codes a connection is refused with.
var ConnectCodes = []string{"key-refused", "provider-busy", "model-needed", "provider-failed"}

func connectCode(err error) (string, int) {
	switch {
	case errors.Is(err, ErrAuth):
		return "key-refused", http.StatusUnprocessableEntity
	case errors.Is(err, ErrRateLimited):
		return "provider-busy", http.StatusTooManyRequests
	case errors.Is(err, ErrPickModel):
		return "model-needed", http.StatusUnprocessableEntity
	case errors.Is(err, ErrProvider), errors.Is(err, ErrRequest), errors.Is(err, ErrResponse):
		return "provider-failed", http.StatusBadGateway
	}
	return "", 0
}

// caller marks requests of the owner's own session, the only ones an external agent takes.
func caller(ctx context.Context) context.Context {
	if p, ok := api.PrincipalFrom(ctx); ok && p.Kind == "owner" {
		return OwnerWrote(ctx)
	}
	return ctx
}

type chatOut struct{ Body Chat }

type viewOut struct{ Body ChatView }

// CardResult is the answer of a tool a card called.
type CardResult struct {
	Text   string            `json:"text"`
	Card   *ChatCard         `json:"card,omitempty"`
	Images map[string]string `json:"images,omitempty" doc:"Pictures the card shows, as data URLs"`
}

type cardOut struct{ Body CardResult }

func cardResult(ctx context.Context, res toolbox.Result) CardResult {
	out := CardResult{Text: res.Text, Card: cardOf(res)}
	if res.Card != nil && res.Card.Private != nil && !res.Card.Confirms {
		// Only pictures: whatever else a card gets in private is for clients of MCP.
		out.Images, _ = res.Card.Private(ctx)[toolbox.CardImages].(map[string]string)
	}
	return out
}

func cardHTTP(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("no such card in this chat")
	case errors.Is(err, ErrStorage):
		return api.Fail(err, "the agent failed")
	case errors.Is(err, ErrCardTool):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, toolbox.ErrDenied):
		return huma.Error403Forbidden(toolbox.Message(err))
	}
	return huma.Error422UnprocessableEntity(toolbox.Message(err))
}

type sendBody struct {
	Text  string   `json:"text" minLength:"1" maxLength:"16000"`
	Files []string `json:"files,omitempty" maxItems:"10" doc:"Ids from agent-file-upload"`
	Queue bool     `json:"queue,omitempty" doc:"While the agent works the message waits and goes out after its next step or when it is done; one at a time, a second answers 409. Without it a working chat answers 409"`
}

func Register(s *api.Server, svc *Service) {
	RegisterStream(s, svc)
	registerFiles(s, svc)
	s.Mux.Handle("GET /api/v1/agent/chats/{id}/items/{item}/images/{n}", s.Raw("agent.read", svc.image))
	tags := []string{"Agent"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-status", Method: http.MethodGet, Path: "/api/v1/agent/status", Summary: "Whether the built-in agent can run, its model, budget and tools", Tags: tags}, "agent.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body AgentStatus }, error) {
			return &struct{ Body AgentStatus }{Body: svc.Status(caller(ctx))}, nil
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
			ID   string `path:"id" maxLength:"40"`
			From int64  `query:"from" minimum:"0" doc:"next of the answer the caller has; only what may have changed since comes back"`
		},
		) (*viewOut, error) {
			v, err := svc.ViewFrom(ctx, in.ID, in.From)
			if err != nil {
				return nil, errHTTP(err)
			}
			if p, ok := api.PrincipalFrom(ctx); ok {
				if !p.Can("inbox.read") {
					v.Pending = v.Pending[:0]
				}
				if len(v.Pending) > 0 {
					v.Pending = svc.d.Inbox.Shown(ctx, v.Pending)
				}
				if !p.Can("devices.read") {
					v.Screen = nil
				}
				svc.HideOutputs(&v, p.Can)
			}
			return &viewOut{Body: v}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-create", Method: http.MethodPost, Path: "/api/v1/agent/chats", Summary: "Start a chat, optionally with a first message", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			Body struct {
				Title      string   `json:"title,omitempty" maxLength:"120"`
				Text       string   `json:"text,omitempty" maxLength:"16000"`
				Files      []string `json:"files,omitempty" maxItems:"10" doc:"Ids from agent-file-upload, for the first message"`
				Connection string   `json:"connection,omitempty" maxLength:"40"`
				Assist     bool     `json:"assist,omitempty" doc:"A goal the owner said aloud: the agent reports each step in a sentence, and every risky step waits for the owner in the Inbox, whatever is automatic elsewhere (owner only)"`
			}
		},
		) (*chatOut, error) {
			ctx = caller(ctx)
			if in.Body.Connection != "" {
				if err := svc.mayPick(ctx, in.Body.Connection); err != nil {
					return nil, errHTTP(err)
				}
			}
			if in.Body.Text != "" {
				if err := svc.Check(ctx, in.Body.Connection); err != nil {
					return nil, errHTTP(err)
				}
			}
			att := attached(ctx, in.Body.Files)
			if in.Body.Text == "" && len(att.IDs) > 0 {
				return nil, errHTTP(ErrInvalid)
			}
			if _, err := svc.checkFiles(ctx, "", att); err != nil {
				return nil, errHTTP(err)
			}
			source := SourceChat
			if in.Body.Assist {
				if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
					return nil, huma.Error403Forbidden("assist is for the owner's panel session")
				}
				source = SourceAssist
			}
			c, err := svc.Create(ctx, in.Body.Title, source, "")
			if err != nil {
				return nil, errHTTP(err)
			}
			if in.Body.Connection != "" {
				if c, err = svc.Pick(ctx, c.ID, in.Body.Connection, ""); err != nil {
					return nil, errHTTP(err)
				}
			}
			if in.Body.Text != "" {
				if c, err = svc.SendFiles(ctx, c.ID, in.Body.Text, att); err != nil {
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
			send := svc.SendFiles
			if in.Body.Queue {
				send = svc.SendOrQueue
			}
			c, err := send(caller(ctx), in.ID, in.Body.Text, attached(ctx, in.Body.Files))
			if err != nil {
				return nil, errHTTP(err)
			}
			return &chatOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-card", Method: http.MethodPost, Path: "/api/v1/agent/chats/{id}/items/{item}/card", Summary: "Call a tool a card in the chat may call, with the agent's rights", Description: "Takes only the tools the card names, with the scopes that both the agent and the caller hold.", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Item string `path:"item" maxLength:"40"`
			Body struct {
				Tool      string         `json:"tool" minLength:"1" maxLength:"64"`
				Arguments map[string]any `json:"arguments"`
			}
		},
		) (*cardOut, error) {
			p, ok := api.PrincipalFrom(ctx)
			if !ok {
				return nil, huma.Error403Forbidden("sign in first")
			}
			args, err := json.Marshal(in.Body.Arguments)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("invalid arguments")
			}
			res, err := svc.CardCall(ctx, p.Can, in.ID, in.Item, in.Body.Tool, args)
			if err != nil {
				return nil, cardHTTP(err)
			}
			return &cardOut{Body: cardResult(ctx, res)}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-card-read", Method: http.MethodGet, Path: "/api/v1/agent/chats/{id}/items/{item}/card", Summary: "Call a tool a card in the chat may call and that changes nothing, with the agent's rights", Description: "For cards that show something that goes on. Takes only the tools the card names.", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID        string `path:"id" maxLength:"40"`
			Item      string `path:"item" maxLength:"40"`
			Tool      string `query:"tool" required:"true" maxLength:"64"`
			Arguments string `query:"arguments" maxLength:"2000" doc:"A JSON object"`
		},
		) (*cardOut, error) {
			p, ok := api.PrincipalFrom(ctx)
			if !ok {
				return nil, huma.Error403Forbidden("sign in first")
			}
			if !svc.reads(in.Tool) {
				return nil, cardHTTP(ErrCardTool)
			}
			res, err := svc.CardCall(ctx, p.Can, in.ID, in.Item, in.Tool, json.RawMessage(in.Arguments))
			if err != nil {
				return nil, cardHTTP(err)
			}
			return &cardOut{Body: cardResult(ctx, res)}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-cancel", Method: http.MethodPost, Path: "/api/v1/agent/chats/{id}/cancel", Summary: "Stop a chat that runs or waits for the owner", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*chatOut, error) {
			svc.Stop(ctx, in.ID)
			c, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &chatOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-screen", Method: http.MethodPost, Path: "/api/v1/agent/chats/{id}/screen", Summary: "Let a chat that waits have the main screen the owner uses (owner only)", Description: "Also ends that the owner took the phone over. The next touch of the owner counts again. 409 when the chat does not wait for the owner.", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{}, error) {
			if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
				return nil, huma.Error403Forbidden("only the owner can hand the phone over")
			}
			if svc.d.GiveScreen == nil || svc.d.GiveScreen(in.ID) != nil {
				return nil, huma.Error409Conflict("this chat does not wait for the phone")
			}
			svc.Ring(in.ID)
			return &struct{}{}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-delete", Method: http.MethodDelete, Path: "/api/v1/agent/chats/{id}", Summary: "Delete a chat", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{}, error) {
			return &struct{}{}, errHTTP(svc.Delete(ctx, in.ID))
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-update", Method: http.MethodPatch, Path: "/api/v1/agent/chats/{id}", Summary: "Rename a chat, or pick the model connection and the report level of an idle one", Description: "What is left out stays. The title may change while the agent works, the rest answers 409 then. Only the owner renames a chat.", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Title      *string `json:"title,omitempty" minLength:"1" maxLength:"120"`
				Connection *string `json:"connection,omitempty" maxLength:"40" doc:"Empty for the default connection"`
				Observe    string  `json:"observe,omitempty" enum:"brief,full,none" doc:"Report after each device action"`
			}
		},
		) (*chatOut, error) {
			c, err := svc.Update(caller(ctx), in.ID, ChatChange{Title: in.Body.Title, Connection: in.Body.Connection, Observe: in.Body.Observe})
			if err != nil {
				return nil, errHTTP(err)
			}
			return &chatOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-next-take", Method: http.MethodDelete, Path: "/api/v1/agent/chats/{id}/next", Summary: "Take back the message that waits until the agent is done", Description: "409 when none waits, for example because it was sent meanwhile.", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{ Body TakenMessage }, error) {
			m, err := svc.TakeNext(caller(ctx), in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body TakenMessage }{Body: m}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-chat-next-send", Method: http.MethodPost, Path: "/api/v1/agent/chats/{id}/next", Summary: "Stop what the agent does and send the message that waits", Description: "409 when none waits, for example because it was sent meanwhile.", Tags: tags}, "agent.chat"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*chatOut, error) {
			c, err := svc.SendNext(caller(ctx), in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &chatOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-connections", Method: http.MethodGet, Path: "/api/v1/agent/connections", Summary: "Model connections of the built-in agent, oldest first; API keys are never returned", Tags: tags}, "agent.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []ModelConnection }, error) {
			l, err := svc.Connections(ctx)
			return &struct{ Body []ModelConnection }{Body: l}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-connection-create", Method: http.MethodPost, Path: "/api/v1/agent/connections", Summary: "Connect a model; the API key goes to Stash (owner only)", Description: "Without a model the provider is asked what the key opens, a model is chosen from its list and tried once: testOk and testError of the answer say how that went. Nothing is stored when the provider refuses the key (422 key-refused), does not answer (502 provider-failed), is busy (429 provider-busy) or lists no model to start with (422 model-needed).", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name     string `json:"name" minLength:"1" maxLength:"60"`
				Provider string `json:"provider" enum:"anthropic,openai,compatible,gemini"`
				Model    string `json:"model,omitempty" maxLength:"128" doc:"Without one Popcan chooses from what the provider lists and tries it"`
				BaseURL  string `json:"baseUrl,omitempty" maxLength:"512" doc:"Needed for compatible; the only way to reach an address on the home network"`
				APIKey   string `json:"apiKey,omitempty" maxLength:"4096" doc:"Only compatible may go without one"`
			}
		},
		) (*connOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			c, err := svc.Connect(ctx, NewConnection{Name: in.Body.Name, Provider: in.Body.Provider, Model: in.Body.Model, BaseURL: in.Body.BaseURL, APIKey: in.Body.APIKey})
			if err != nil {
				if code, _ := connectCode(err); code != "" && svc.d.Refused != nil {
					svc.d.Refused(code)
				}
				return nil, connectHTTP(err)
			}
			return &connOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-connection-delete", Method: http.MethodDelete, Path: "/api/v1/agent/connections/{id}", Summary: "Disconnect a model and delete its key from Stash, or remove an external agent (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID         string `path:"id" maxLength:"40"`
			DropSignIn bool   `query:"dropSignIn" doc:"Also delete the external agent's volume with its sign-in"`
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, errHTTP(svc.Disconnect(ctx, in.ID, in.DropSignIn))
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-connection-update", Method: http.MethodPatch, Path: "/api/v1/agent/connections/{id}", Summary: "Change a connection's model (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Model string `json:"model" maxLength:"128" doc:"Empty lets an external agent pick"`
			}
		},
		) (*connOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			c, err := svc.SetModel(ctx, in.ID, in.Body.Model)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &connOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-externals", Method: http.MethodGet, Path: "/api/v1/agent/externals", Summary: "Agent CLIs this server can install, with their own loop and sign-in (experimental)", Tags: tags}, "agent.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []ExternalAgent }, error) {
			l, err := svc.ExternalAgents(ctx)
			return &struct{ Body []ExternalAgent }{Body: l}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-external-add", Method: http.MethodPost, Path: "/api/v1/agent/externals/{id}", Summary: "Install an external agent in its own container and connect it (owner only, experimental)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Model string `json:"model,omitempty" maxLength:"128"`
			}
		},
		) (*connOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			c, err := svc.ConnectExternal(ctx, in.ID, in.Body.Model)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &connOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-connection-reinstall", Method: http.MethodPost, Path: "/api/v1/agent/connections/{id}/reinstall", Summary: "Install an external agent again after an error; its sign-in stays (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *connIn) (*connOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			c, err := svc.Reinstall(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &connOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-sign-in", Method: http.MethodPost, Path: "/api/v1/agent/connections/{id}/sign-in", Summary: "Start an external agent's own sign-in and return its vendor's page (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *connIn) (*struct{ Body SignIn }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			p, err := svc.StartSignIn(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body SignIn }{Body: p}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-sign-in-finish", Method: http.MethodPost, Path: "/api/v1/agent/connections/{id}/sign-in/code", Summary: "Pass the one-time code of the vendor's page to the external agent that waits for it; it is not kept (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Code string `json:"code" minLength:"1" maxLength:"4096"`
			}
		},
		) (*connOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			c, err := svc.FinishSignIn(ctx, in.ID, in.Body.Code)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &connOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-sign-in-cancel", Method: http.MethodDelete, Path: "/api/v1/agent/connections/{id}/sign-in", Summary: "Stop an external agent's sign-in that was started (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *connIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, errHTTP(svc.CancelSignIn(ctx, in.ID))
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-connection-default", Method: http.MethodPost, Path: "/api/v1/agent/connections/{id}/default", Summary: "Make a connection the default for chats and AI tasks (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *connIn) (*connOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			c, err := svc.MakeDefault(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &connOut{Body: c}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agent-connection-test", Method: http.MethodPost, Path: "/api/v1/agent/connections/{id}/test", Summary: "Send a fixed one-line prompt through a connection and record the result (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *connIn) (*connOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			c, err := svc.Test(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &connOut{Body: c}, nil
		})
}

type connIn struct {
	ID string `path:"id" maxLength:"40"`
}

type connOut struct{ Body ModelConnection }

func ownerOnly(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner can change model connections")
	}
	return nil
}
