package tickets

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func apiErr(err error) error {
	var refused *RefusedError
	var status huma.StatusError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &status):
		return err
	case errors.As(err, &refused):
		return api.Coded(http.StatusConflict, refused.Why, "nothing can be written now")
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("no such talk")
	case errors.Is(err, ErrEmpty):
		return api.Coded(http.StatusUnprocessableEntity, "empty", "there is nothing to send")
	case errors.Is(err, ErrTooLong):
		return api.Coded(http.StatusUnprocessableEntity, "too-long", "the text is too long")
	case errors.Is(err, ErrInput):
		return huma.Error422UnprocessableEntity("invalid input")
	}
	return api.Err(err)
}

// op has no scope on purpose: no token, agent, skill or MCP client can be given these.
func op(id, method, path, summary string) huma.Operation {
	return huma.Operation{
		OperationID: id, Method: method, Path: "/api/v1/tickets" + path, Summary: summary + " (owner's own session only)", Tags: []string{"Help"},
		Security: []map[string][]string{{"session": {}}},
	}
}

func route[I, O any](s *api.Server, o huma.Operation, f func(context.Context, *I) (*O, error)) {
	api.Register(s, o, func(ctx context.Context, in *I) (*O, error) {
		if err := api.OwnerOnly(ctx); err != nil {
			return nil, err
		}
		out, err := f(ctx, in)
		if err != nil {
			return nil, apiErr(err)
		}
		return out, nil
	})
}

type none struct{}

type ticketIn struct {
	Ticket string `path:"ticket" minLength:"26" maxLength:"26" pattern:"^[a-z2-7]{26}$"`
}

type helpOut struct {
	CacheControl string `header:"Cache-Control"`
	Body         TicketHelp
}

type talkOut struct {
	CacheControl string `header:"Cache-Control"`
	Body         TicketConversation
}

type findingsOut struct {
	CacheControl string `header:"Cache-Control"`
	Body         TicketFindings
}

type TicketText struct {
	Text  string       `json:"text" minLength:"1" maxLength:"32000" doc:"Plain text; limits.text says how much may be in it"`
	Once  string       `json:"once,omitempty" minLength:"16" maxLength:"64" doc:"A random word for this letter: asked again with it, nothing is written twice"`
	About *TicketAbout `json:"about,omitempty" doc:"What the owner saw and agreed to send along"`
}

type TicketNew struct {
	Topic string `json:"topic" enum:"phone,sign-in,address,agents,calls,apps,payment,security,other"`
	TicketText
}

type TicketFinding struct {
	ID     string `json:"id" doc:"Goes into about.checks with the result, if the owner leaves it in the letter"`
	Result string `json:"result" enum:"ok,warn,fail"`
	Detail string `json:"detail" doc:"For the owner alone, it is not sent"`
}

type TicketFindings struct {
	Checks []TicketFinding `json:"checks"`
}

func Register(s *api.Server, svc *Service) {
	talk := func(ctx context.Context, ticket string) (*talkOut, error) {
		c, err := svc.Talk(ctx, ticket)
		return &talkOut{CacheControl: "no-store", Body: c}, err
	}
	route(s, op("tickets-help", http.MethodGet, "", "The page Help: articles, who may write, talks with support and the draft"),
		func(ctx context.Context, in *struct {
			Locale string `query:"locale" maxLength:"35"`
		},
		) (*helpOut, error) {
			h, err := svc.Overview(ctx, in.Locale)
			return &helpOut{CacheControl: "no-store", Body: h}, err
		})
	route(s, op("tickets-get", http.MethodGet, "/{ticket}", "One talk with support; its messages count as seen"),
		func(ctx context.Context, in *ticketIn) (*talkOut, error) { return talk(ctx, in.Ticket) })
	route(s, op("tickets-checks", http.MethodGet, "/checks", "What Popcan's own checks found for a topic, the worst first; nothing of it is sent by itself"),
		func(ctx context.Context, in *struct {
			Topic string `query:"topic" required:"true" enum:"phone,sign-in,address,agents,calls,apps,payment,security,other"`
		},
		) (*findingsOut, error) {
			out := &findingsOut{CacheControl: "no-store", Body: TicketFindings{Checks: []TicketFinding{}}}
			if svc.o.Checks != nil {
				out.Body.Checks = append(out.Body.Checks, svc.o.Checks(ctx, in.Topic)...)
			}
			return out, nil
		})
	route(s, op("tickets-draft", http.MethodPut, "/draft", "Keep what is typed; an empty body forgets it"),
		func(ctx context.Context, in *struct{ Body TicketDraft }) (*none, error) {
			return nil, svc.SaveDraft(ctx, Draft{Topic: in.Body.Topic, Text: in.Body.Text, About: in.Body.About.wire(), Opened: in.Body.Opened})
		})
	route(s, op("tickets-open", http.MethodPost, "", "Open a ticket with a text and forget the draft; 409 with the reason as code when nobody may write now"),
		func(ctx context.Context, in *struct{ Body TicketNew }) (*talkOut, error) {
			ticket, err := svc.Open(ctx, in.Body.Once, in.Body.Topic, in.Body.Text, in.Body.About.wire())
			if err != nil {
				return nil, err
			}
			return talk(ctx, ticket)
		})
	route(s, op("tickets-write", http.MethodPost, "/{ticket}/messages", "Add a text to a talk; 409 with the reason as code when nobody may write now"),
		func(ctx context.Context, in *struct {
			Ticket string `path:"ticket" minLength:"26" maxLength:"26" pattern:"^[a-z2-7]{26}$"`
			Body   TicketText
		},
		) (*talkOut, error) {
			if err := svc.Write(ctx, in.Body.Once, in.Ticket, in.Body.Text, in.Body.About.wire()); err != nil {
				return nil, err
			}
			return talk(ctx, in.Ticket)
		})
	route(s, op("tickets-close", http.MethodPost, "/{ticket}/close", "Close a talk; it shows as closing until popcan.app has it"),
		func(ctx context.Context, in *ticketIn) (*talkOut, error) {
			if err := svc.CloseTalk(ctx, in.Ticket); err != nil {
				return nil, err
			}
			return talk(ctx, in.Ticket)
		})
	route(s, op("tickets-delete", http.MethodDelete, "/{ticket}", "Erase a talk here at once and ask popcan.app to erase it"),
		func(ctx context.Context, in *ticketIn) (*none, error) { return nil, svc.DeleteTalk(ctx, in.Ticket) })
}
