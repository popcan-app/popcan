package speech

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/speech/hear"
)

const (
	scope      = "voice.use"
	writeWait  = 5 * time.Second
	speakWait  = 2 * time.Minute
	defaultEnd = 700
)

var audioTypes = map[string]string{"wav": "audio/wav", "mp3": "audio/mpeg", "ogg": "audio/ogg", "flac": "audio/flac", "webm": "audio/webm", "m4a": "audio/mp4"}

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
	case errors.Is(err, ErrUnset), errors.Is(err, ErrCloud):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrEmpty), errors.Is(err, ErrRefused):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrBusy):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrNoHost):
		return huma.Error501NotImplemented(err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return huma.Error504GatewayTimeout("the speech model did not answer in time")
	case errors.Is(err, ErrFailed):
		return huma.Error502BadGateway(err.Error())
	}
	return api.Fail(err, "voice failed")
}

func Register(s *api.Server, v *Service) {
	s.PrefixSchemas(reflect.TypeFor[Status]().PkgPath(), "Voice")
	tags := []string{"Voice"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "voice-status", Method: http.MethodGet, Path: "/api/v1/voice", Summary: "Whether voice can listen and speak, where the sound goes, and the local voice (owner only)", Tags: tags}, scope),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Status }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			st, err := v.Status(ctx)
			if err != nil {
				return nil, api.Fail(err, "storage failure")
			}
			return &struct{ Body Status }{Body: st}, nil
		})
	speak := api.Scoped(huma.Operation{OperationID: "voice-speak", Method: http.MethodPost, Path: "/api/v1/voice/speak", Summary: "Read a text aloud through the role tts (owner only)", Tags: tags}, scope)
	speak.Responses = map[string]*huma.Response{"200": {Description: "The sound", Content: map[string]*huma.MediaType{"audio/wav": {}, "audio/mpeg": {}, "audio/ogg": {}}}}
	api.Register(s, speak, func(ctx context.Context, in *struct {
		Body struct {
			Text string `json:"text" minLength:"1" maxLength:"4000"`
		}
	},
	) (*struct {
		ContentType  string `header:"Content-Type"`
		CacheControl string `header:"Cache-Control"`
		Body         []byte
	}, error,
	) {
		if err := owner(ctx); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, speakWait)
		defer cancel()
		a, err := v.Speak(ctx, in.Body.Text)
		if err != nil {
			return nil, httpErr(err)
		}
		ct, ok := audioTypes[a.Format]
		if !ok {
			return nil, huma.Error502BadGateway("the speech model sent sound the panel cannot play")
		}
		return &struct {
			ContentType  string `header:"Content-Type"`
			CacheControl string `header:"Cache-Control"`
			Body         []byte
		}{ContentType: ct, CacheControl: "no-store", Body: a.Data}, nil
	})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "voice-install", Method: http.MethodPost, Path: "/api/v1/voice/local", Summary: "Install local voice: a speech server next to Popcan with the roles stt and tts (owner only)", Description: "Runs in the background; voice-status follows it. Downloads the server's image and its models the first time.", Tags: tags}, "settings.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Install }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			if v.install == nil {
				return nil, httpErr(ErrNoHost)
			}
			if err := v.install.Start(ctx); err != nil {
				return nil, httpErr(err)
			}
			return &struct{ Body Install }{Body: v.install.State(ctx)}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "voice-remove", Method: http.MethodDelete, Path: "/api/v1/voice/local", Summary: "Remove the local voice, its connection and the roles it had (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			Models bool `query:"models" doc:"Also delete the downloaded models"`
		},
		) (*struct{ Body Install }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			if v.install == nil {
				return nil, httpErr(ErrNoHost)
			}
			if err := v.install.Remove(ctx, in.Models); err != nil {
				return nil, httpErr(err)
			}
			return &struct{ Body Install }{Body: v.install.State(ctx)}, nil
		})
	s.Mux.Handle("GET /api/v1/voice/listen", s.Raw(scope, func(w http.ResponseWriter, r *http.Request) { listen(w, r, v) }))
}

func listen(w http.ResponseWriter, r *http.Request, v *Service) {
	if p, ok := api.PrincipalFrom(r.Context()); !ok || p.Kind != "owner" {
		http.Error(w, "voice is for the owner's panel session", http.StatusForbidden)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(hear.MaxMessage + 1)
	ctx := r.Context()
	end := defaultEnd
	if n, err := strconv.Atoi(v.d.Settings.Get(ctx, "voice.endOfSpeechMs")); err == nil && n > 0 {
		end = n
	}
	send := func(o hear.Out) {
		b, err := json.Marshal(o)
		if err != nil {
			return
		}
		wctx, cancel := context.WithTimeout(ctx, writeWait)
		defer cancel()
		_ = ws.Write(wctx, websocket.MessageText, b)
	}
	s := hear.NewSession(ctx, v, end, send)
	defer s.Close()
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageBinary {
			s.Audio(b)
		} else {
			s.Control(b)
		}
	}
}
