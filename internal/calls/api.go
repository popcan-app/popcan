package calls

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/audio"
)

const tag = "Calls"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("check the fields")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("the limit is reached")
	case errors.Is(err, ErrBusy):
		return huma.Error409Conflict("the call is in progress")
	case errors.Is(err, ErrOff):
		return huma.Error409Conflict("turn on turning calls into text first")
	case errors.Is(err, ErrDenied):
		return huma.Error403Forbidden("the owner does not allow this for agents")
	}
	return api.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

func ownerOnly(ctx context.Context) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner's own session can do this")
	}
	return nil
}

type idIn struct {
	ID string `path:"id" maxLength:"64"`
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, op("calls-overview", http.MethodGet, "/api/v1/calls/overview", "SIP accounts, SIP phones, routing per line, calls in progress and counts", "numbers.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body CallsOverview }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			o, err := svc.CallsOverview(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CallsOverview }{Body: o}, nil
		})
	api.Register(s, op("calls-list", http.MethodGet, "/api/v1/calls", "Call history, newest first", "numbers.read"),
		func(ctx context.Context, in *struct {
			Cursor string `query:"cursor" maxLength:"100"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
			Filter string `query:"filter" enum:"all,missed,blocked,agent,voicemail" required:"false"`
			Peer   string `query:"peer" maxLength:"64"`
			Q      string `query:"q" maxLength:"100" doc:"Text in numbers, contact names and transcripts"`
		},
		) (*struct{ Body CallPage }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			p, err := svc.List(ctx, ListInput{Cursor: in.Cursor, Limit: in.Limit, Filter: in.Filter, Peer: in.Peer, Query: in.Q})
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CallPage }{Body: p}, nil
		})
	api.Register(s, op("calls-heard", http.MethodPost, "/api/v1/calls/{id}/heard", "Mark a voicemail or recording as heard", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Heard(ctx, in.ID))
		})
	api.Register(s, op("calls-delete", http.MethodDelete, "/api/v1/calls/{id}", "Delete a call and its audio", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID))
		})
	api.Register(s, op("calls-transcript", http.MethodGet, "/api/v1/calls/{id}/transcript", "What was said in a recorded call; for tokens only when the owner lets agents read everything on their lines", "numbers.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body CallTranscript }, error) {
			p, _ := api.PrincipalFrom(ctx)
			if err := svc.MayRead(ctx, p.Kind == "owner"); err != nil {
				return nil, apiErr(err)
			}
			t, err := svc.Transcript(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CallTranscript }{Body: t}, nil
		})
	api.Register(s, op("calls-transcribe", http.MethodPost, "/api/v1/calls/{id}/transcript", "Turn a recording into text, or do it again", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Ask(ctx, in.ID))
		})
	api.Register(s, op("calls-trunks-create", http.MethodPost, "/api/v1/calls/trunks", "Add a SIP account, as a new line or as the voice of an existing line", "numbers.write"),
		func(ctx context.Context, in *struct{ Body SipTrunkInput }) (*struct{ Body SipTrunk }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			t, err := svc.CreateTrunk(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SipTrunk }{Body: t}, nil
		})
	api.Register(s, op("calls-trunks-update", http.MethodPut, "/api/v1/calls/trunks/{id}", "Change a SIP account; an empty password keeps the stored one", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body SipTrunkInput
		},
		) (*struct{ Body SipTrunk }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			t, err := svc.UpdateTrunk(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SipTrunk }{Body: t}, nil
		})
	api.Register(s, op("calls-trunks-delete", http.MethodDelete, "/api/v1/calls/trunks/{id}", "Remove a SIP account and the line it created", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.DeleteTrunk(ctx, in.ID))
		})
	api.Register(s, op("calls-users-create", http.MethodPost, "/api/v1/calls/users", "Add a SIP phone login to the built-in endpoint; the password is shown once", "numbers.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name string `json:"name" maxLength:"32"`
			}
		},
		) (*struct{ Body NewSipUser }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			u, err := svc.CreateUser(ctx, in.Body.Name)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body NewSipUser }{Body: u}, nil
		})
	api.Register(s, op("calls-users-delete", http.MethodDelete, "/api/v1/calls/users/{id}", "Remove a SIP phone login", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.DeleteUser(ctx, in.ID))
		})
	api.Register(s, op("calls-routes-set", http.MethodPut, "/api/v1/calls/routes/{id}", "Set where calls to a line ring and whether voicemail answers", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body CallRouteInput
		},
		) (*struct{ Body CallRoute }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			r, err := svc.SetRoute(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CallRoute }{Body: r}, nil
		})
	s.Mux.Handle("GET /api/v1/calls/{id}/audio", s.Raw("numbers.read", svc.serveAudio))
	s.Mux.Handle("GET /api/v1/calls/live", s.Raw("numbers.write", svc.serveLive))
}

func ownerRequest(r *http.Request) bool {
	p, _ := api.PrincipalFrom(r.Context())
	return p.Kind == "owner"
}

func (s *Service) serveAudio(w http.ResponseWriter, r *http.Request) {
	if !ownerRequest(r) {
		http.Error(w, "only the owner's own session can do this", http.StatusForbidden)
		return
	}
	f, size, err := s.Audio(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	body := io.ReaderAt(f)
	if sound, err := audio.Open(f, size); err == nil && sound.Channels == 2 {
		body, size = sound.Mono()
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	http.ServeContent(w, r, "", time.Time{}, io.NewSectionReader(body, 0, size))
}

func (s *Service) serveLive(w http.ResponseWriter, r *http.Request) {
	if !ownerRequest(r) {
		http.Error(w, "only the owner's own session can do this", http.StatusForbidden)
		return
	}
	p, err := s.Attach()
	if err != nil {
		http.Error(w, "too many panels", http.StatusServiceUnavailable)
		return
	}
	defer s.Detach(p)
	p.host = strings.Trim(r.Host, "[]")
	if host, _, err := net.SplitHostPort(r.Host); err == nil {
		p.host = host
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(MaxPanelMessage)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-p.Out():
				wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
				err := ws.Write(wctx, websocket.MessageText, b)
				wcancel()
				if err != nil {
					return
				}
			}
		}
	}()
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		s.Handle(ctx, p, b)
	}
}
