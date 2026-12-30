package speech

import (
	"context"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"

	wire "github.com/popcan-app/contracts/speech"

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

func Register(s *api.Server, v *Service) {
	s.PrefixSchemas(reflect.TypeFor[Status]().PkgPath(), "Voice")
	tags := []string{"Voice"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "voice-status", Method: http.MethodGet, Path: "/api/v1/voice", Summary: "Whether voice can listen and speak, and where the sound goes (owner only)", Tags: tags}, scope),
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
	s.Mux.Handle("GET /api/v1/voice/speak", s.Raw(scope, func(w http.ResponseWriter, r *http.Request) { readAloud(w, r, v) }))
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
	send := func(m wire.Message) {
		b, err := wire.Encode(m)
		if err != nil {
			return
		}
		wctx, cancel := context.WithTimeout(ctx, writeWait)
		defer cancel()
		_ = ws.Write(wctx, websocket.MessageText, b)
	}
	session := api.RequestFrom(ctx).Session
	if session == "" {
		session = strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}
	host := r.Host
	s := hear.NewSession(ctx, end, func(u wire.Use) (hear.Transcriber, error) { return v.ears(ctx, u, session, host) }, send)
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
