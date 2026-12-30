package local

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const EventsPath = "/api/v1/speech/events"

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotBuilt):
		return api.Coded(http.StatusNotImplemented, CodeNotBuilt, "this version of Popcan cannot do this yet")
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("this cannot be chosen")
	case errors.Is(err, ErrTerms):
		return api.Coded(http.StatusConflict, CodeTerms, "the owner has to accept the terms of use of a voice first")
	case errors.Is(err, ErrSpace):
		return api.Coded(http.StatusConflict, CodeSpace, "there is not enough room on the disk")
	case errors.Is(err, ErrMissing):
		return api.Coded(http.StatusConflict, CodeMissing, "this has to be downloaded first")
	case errors.Is(err, ErrUsed):
		return api.Coded(http.StatusConflict, CodeUsed, "this voice is in use; choose another one first")
	case errors.Is(err, ErrBusy):
		return api.Coded(http.StatusConflict, CodeBusy, "this is not possible while a job runs")
	case errors.Is(err, ErrNewest):
		return api.Coded(http.StatusConflict, CodeNewest, "there is no newer version")
	case errors.Is(err, ErrSource):
		return api.Coded(http.StatusBadGateway, CodeSource, "the address of the file did not answer")
	case errors.Is(err, ErrUnavailable):
		return api.Coded(http.StatusServiceUnavailable, CodeUnavailable, "the container engine does not answer")
	}
	return api.Err(err)
}

type body[T any] struct{ Body T }

func answer[T any](v T, err error) (*body[T], error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &body[T]{v}, nil
}

type none struct{}

type LanguagePath struct {
	Code string `path:"code" maxLength:"16"`
}

type voiceIn struct {
	Voice string `path:"voice" maxLength:"80"`
}

type jobIn struct {
	ID string `path:"id" maxLength:"40"`
}

type sampleOut struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	NoSniff      string `header:"X-Content-Type-Options"`
	Body         []byte
}

// Register adds the operations. All of them are for the owner's session alone.
func Register(s *api.Server, svc Service) {
	s.PrefixSchemas(reflect.TypeFor[Language]().PkgPath(), "Speech")
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/speech" + path, Summary: summary + " (owner only)", Tags: []string{"Speech"}}
	}
	api.Register(s, op("speech-languages", http.MethodGet, "/languages", "Every language Popcan can understand or speak, and which ones the owner has"),
		func(ctx context.Context, _ *none) (*body[Languages], error) { return answer(svc.Languages(ctx)) })
	api.Register(s, op("speech-language", http.MethodGet, "/languages/{code}", "One language with its voices"),
		func(ctx context.Context, in *LanguagePath) (*body[LanguageDetail], error) {
			return answer(svc.Language(ctx, in.Code))
		})
	api.Register(s, op("speech-plan", http.MethodPost, "/plan", "What languages would cost to add, or a proposal from those of the browser; nothing changes"),
		func(ctx context.Context, in *struct{ Body Wish }) (*body[Plan], error) {
			return answer(svc.Plan(ctx, in.Body))
		})
	api.Register(s, op("speech-add", http.MethodPost, "/languages", "Add languages or voices: a job downloads what is missing and then uses it. 409 with the code terms when terms of use are not accepted"),
		func(ctx context.Context, in *struct{ Body Add }) (*body[Job], error) {
			return answer(svc.Add(ctx, in.Body))
		})
	api.Register(s, op("speech-change", http.MethodPatch, "/languages/{code}", "Use another voice that is here, or stop understanding a language. 409 with the code missing for what is not downloaded"),
		func(ctx context.Context, in *struct {
			LanguagePath
			Body Change
		},
		) (*body[LanguageDetail], error) {
			return answer(svc.Change(ctx, in.Code, in.Body))
		})
	api.Register(s, op("speech-language-remove", http.MethodDelete, "/languages/{code}", "Remove a language with its voices; what other languages need stays"),
		func(ctx context.Context, in *LanguagePath) (*struct{}, error) {
			return nil, errHTTP(svc.RemoveLanguage(ctx, in.Code))
		})
	api.Register(s, op("speech-voice-remove", http.MethodDelete, "/voices/{voice}", "Remove a voice that is not in use"),
		func(ctx context.Context, in *voiceIn) (*struct{}, error) {
			return nil, errHTTP(svc.RemoveVoice(ctx, in.Voice))
		})
	sample := op("speech-sample", http.MethodGet, "/voices/{voice}/sample", "How a voice sounds, also before it is downloaded")
	sample.Responses = map[string]*huma.Response{"200": {Description: "The sound", Content: map[string]*huma.MediaType{"audio/ogg": {}}}}
	api.Register(s, sample, func(ctx context.Context, in *voiceIn) (*sampleOut, error) {
		v, err := svc.Sample(ctx, in.Voice)
		if err != nil {
			return nil, errHTTP(err)
		}
		return &sampleOut{ContentType: v.Type, CacheControl: "private, max-age=86400", NoSniff: "nosniff", Body: v.Data}, nil
	})
	api.Register(s, op("speech-terms", http.MethodGet, "/terms/{id}", "The terms of use of a voice, to read before they are accepted"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"80"`
		},
		) (*body[TermsText], error) {
			return answer(svc.Terms(ctx, in.ID))
		})

	api.Register(s, op("speech-components", http.MethodGet, "/components", "The program that understands and speaks: version, sizes and its update"),
		func(ctx context.Context, _ *none) (*body[Components], error) { return answer(svc.Components(ctx)) })
	api.Register(s, op("speech-components-look", http.MethodPost, "/components/look", "Look for a newer version now"),
		func(ctx context.Context, _ *none) (*body[Components], error) { return answer(svc.Look(ctx)) })
	api.Register(s, op("speech-components-update", http.MethodPost, "/components/update", "Update to the newest version: a job tries it on a test recording and goes back when it fails"),
		func(ctx context.Context, _ *none) (*body[Job], error) { return answer(svc.Update(ctx)) })
	api.Register(s, op("speech-components-remove", http.MethodDelete, "/components", "Remove the program with all languages and voices"),
		func(ctx context.Context, _ *none) (*struct{}, error) { return nil, errHTTP(svc.Remove(ctx)) })

	api.Register(s, op("speech-job", http.MethodGet, "/jobs/{id}", "How far a job is"),
		func(ctx context.Context, in *jobIn) (*body[Job], error) { return answer(svc.Job(ctx, in.ID)) })
	api.Register(s, op("speech-job-stop", http.MethodPost, "/jobs/{id}/stop", "Cancel a job; what only it downloaded goes"),
		func(ctx context.Context, in *jobIn) (*body[Job], error) { return answer(svc.StopJob(ctx, in.ID)) })
	s.Mux.Handle("GET "+EventsPath, s.Raw("", svc.Events))
}
