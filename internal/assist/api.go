package assist

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const scope = "voice.use"

func owner(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("voice is for the owner's panel session")
	}
	return nil
}

func httpErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrUnset), errors.Is(err, ErrCloud), errors.Is(err, ErrFull):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrMissing):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, ErrFailed):
		return huma.Error502BadGateway(err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return huma.Error504GatewayTimeout("the model did not answer in time")
	}
	return api.Fail(err, "storage failure")
}

type phrasesOut struct {
	Body struct {
		Phrases []Phrase `json:"phrases"`
	}
}

func Register(s *api.Server, a *Service) {
	s.PrefixSchemas(reflect.TypeFor[Intent]().PkgPath(), "Voice")
	tags := []string{"Voice"}
	op := func(id, method, path, summary string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tags}, scope)
	}
	api.Register(s, op("voice-intent", http.MethodPost, "/api/v1/voice/intent", "What a spoken request the commands do not cover asks for, read by the model of the role fast (owner only)"),
		func(ctx context.Context, in *struct{ Body Request }) (*struct{ Body Intent }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			out, err := a.Resolve(ctx, in.Body)
			if err != nil {
				return nil, httpErr(err)
			}
			return &struct{ Body Intent }{Body: out}, nil
		})
	api.Register(s, op("voice-phrases", http.MethodGet, "/api/v1/voice/phrases", "The owner's own ways of saying commands (owner only)"),
		func(ctx context.Context, _ *struct{}) (*phrasesOut, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			ps, err := a.Phrases(ctx)
			if err != nil {
				return nil, httpErr(err)
			}
			out := &phrasesOut{}
			out.Body.Phrases = ps
			return out, nil
		})
	api.Register(s, op("voice-phrase-add", http.MethodPost, "/api/v1/voice/phrases", "Keep one way the owner says a command: a synonym or what speech made of a recording (owner only)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Said  string `json:"said" minLength:"1" maxLength:"200" doc:"What speech writes down when the owner says it"`
				Means string `json:"means" minLength:"1" maxLength:"200" doc:"The command it stands for, as the panel's grammar reads it"`
			}
		},
		) (*struct{ Body Phrase }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			p, err := a.AddPhrase(ctx, in.Body.Said, in.Body.Means)
			if err != nil {
				return nil, httpErr(err)
			}
			return &struct{ Body Phrase }{Body: p}, nil
		})
	api.Register(s, op("voice-phrase-delete", http.MethodDelete, "/api/v1/voice/phrases/{id}", "Forget one phrase (owner only)"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return nil, httpErr(a.DeletePhrase(ctx, in.ID))
		})
	api.Register(s, op("voice-phrases-forget", http.MethodDelete, "/api/v1/voice/phrases", "Forget every phrase and recording the owner kept (owner only)"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return nil, httpErr(a.ForgetPhrases(ctx))
		})
}
