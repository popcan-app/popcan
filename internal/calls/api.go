package calls

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/audio"
)

const tag = "Calls"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrFrom):
		return huma.Error422UnprocessableEntity("a caller shows a number of 3 to 15 digits, on an extension of your own server also a shorter one or a name")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("check the fields")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("the limit is reached")
	case errors.Is(err, ErrNoVoice):
		return huma.Error409Conflict("this line has no SIP account")
	case errors.Is(err, ErrPaused):
		return huma.Error409Conflict("this line is paused")
	case errors.Is(err, ErrDial):
		return huma.Error422UnprocessableEntity("the sound could not be set up")
	case errors.Is(err, ErrBusy):
		return huma.Error409Conflict("the call is in progress")
	case errors.Is(err, ErrTaskOver):
		return huma.Error409Conflict("the task that waited is over")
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

func Register(s *api.Server, svc *Service, recent func(context.Context) error) {
	registerNotice(s, svc, recent)
	registerConversations(s, svc)
	api.Register(s, op("calls-overview", http.MethodGet, "/api/v1/calls/overview", "SIP accounts, voicemail per line, calls in progress and counts", "numbers.read"),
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
			p, err := svc.List(ctx, ListInput{Cursor: in.Cursor, Limit: in.Limit, Filter: in.Filter, Peer: in.Peer, Query: in.Q, Waited: true})
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CallPage }{Body: p}, nil
		})
	api.Register(s, op("calls-heard", http.MethodPost, "/api/v1/calls/{id}/heard", "Mark a voicemail or recording as heard, or a missed call as seen", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Heard(ctx, in.ID))
		})
	api.Register(s, op("calls-call-back", http.MethodPost, "/api/v1/calls/{id}/call-back", "What to dial to call back a caller shown by name, on the same line; good for a few minutes", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{ Body CallBack }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			b, err := svc.CallBack(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CallBack }{Body: b}, nil
		})
	api.Register(s, op("calls-number-check", http.MethodGet, "/api/v1/calls/number", "Whether a typed number can be called from a line, and whether that may cost extra", "numbers.write"),
		func(ctx context.Context, in *struct {
			Line string `query:"line" required:"true" maxLength:"64"`
			To   string `query:"to" required:"true" maxLength:"64"`
		},
		) (*struct{ Body NumberCheck }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			c, err := svc.CheckNumber(ctx, in.Line, in.To)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body NumberCheck }{Body: c}, nil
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
			t, err := svc.TranscriptFor(ctx, p.Kind == "owner", in.ID)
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
	api.Register(s, op("calls-trunks-certificate", http.MethodPost, "/api/v1/calls/trunks/{id}/certificate", "Trust the certificate a SIP server showed, and from then on no other one; needs a recent sign-in", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Fingerprint string `json:"fingerprint" pattern:"^[0-9a-f]{64}$" doc:"SHA-256 of the certificate, as the account shows it"`
			}
		},
		) (*struct{ Body SipTrunk }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			if err := recent(ctx); err != nil {
				return nil, api.Err(err)
			}
			t, err := svc.AcceptCertificate(ctx, in.ID, in.Body.Fingerprint)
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
	api.Register(s, op("calls-routes-set", http.MethodPut, "/api/v1/calls/routes/{id}", "Set whether voicemail answers calls to a line; every line has its own switch and there is no other", "numbers.write"),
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
	api.Register(s, op("calls-sound-check", http.MethodPost, "/api/v1/calls/sound-check", "Answer a browser's sound without a call, so that it sees whether sound gets through", "numbers.write"),
		func(ctx context.Context, in *struct{ Body SoundOffer }) (*struct{ Body SoundOffer }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			ans, err := svc.CheckSound(ctx, hostOf(api.RequestFrom(ctx).Host), in.Body.SDP)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body SoundOffer }{Body: SoundOffer{SDP: ans}}, nil
		})
	api.Register(s, op("calls-waits-list", http.MethodGet, "/api/v1/calls/waits", "Open waits for a call with a code and those that ran out within the last hour, with the calls that came to them", "numbers.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body CallWaitList }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.WaitList(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CallWaitList }{Body: l}, nil
		})
	api.Register(s, op("calls-waits-open", http.MethodPost, "/api/v1/calls/waits", "Wait 10 minutes for a call with a code on a line", "numbers.write"),
		func(ctx context.Context, in *struct{ Body WaitInput }) (*struct{ Body CallWait }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			open := func() (CallWait, error) { return svc.OpenWait(ctx, in.Body, ForTask{}) }
			if in.Body.Again != "" {
				open = func() (CallWait, error) { return svc.WaitAgain(ctx, in.Body.Again) }
			}
			w, err := open()
			if errors.Is(err, ErrFull) {
				return nil, huma.Error429TooManyRequests("no more waits can be open")
			}
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body CallWait }{Body: w}, nil
		})
	api.Register(s, op("calls-waits-close", http.MethodDelete, "/api/v1/calls/waits/{id}", "End a wait for a call and hang up the call it answered, or take one that ran out off the list", "numbers.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.StopWait(in.ID))
		})
	api.Register(s, op("calls-waits-code", http.MethodPost, "/api/v1/calls/waits/{id}/code", "Give the code you heard to the task that waits for it", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Code string `json:"code" minLength:"3" maxLength:"30"`
				Call string `json:"call,omitempty" maxLength:"64" doc:"The call it was heard in; without it the last one"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.GiveCode(ctx, in.ID, in.Body.Call, in.Body.Code))
		})
	s.Mux.Handle("GET /api/v1/calls/{id}/audio", s.Raw("numbers.read", svc.serveAudio))
	s.Mux.Handle("GET /api/v1/calls/device", s.Raw("numbers.write", svc.serveDevice))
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
		switch r.URL.Query().Get("side") {
		case "them":
			body, size = sound.Side(0)
		case "you":
			body, size = sound.Side(1)
		default:
			body, size = sound.Mono()
		}
	}
	soundHeaders(w)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	http.ServeContent(w, r, "", time.Time{}, io.NewSectionReader(body, 0, size))
}
