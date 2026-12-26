package machines

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

// RegisterMoves adds the operations whether the part is on or not. While m is nil it is off.
func RegisterMoves(s *api.Server, m PhoneMover, on func(context.Context) bool, recent func(context.Context) error) {
	works := func(ctx context.Context) bool { return m != nil && on(ctx) }
	op := func(id, method, at, summary string) huma.Operation {
		return api.Switched(huma.Operation{OperationID: id, Method: method, Path: "/api/v1/device/move" + at, Summary: summary, Tags: []string{"Servers"}}, works)
	}
	api.Register(s, op("phone-move", http.MethodGet, "", "Where the phone can move, how far a move is, and the way back that is open (owner only)"),
		func(ctx context.Context, _ *none) (*body[PhoneMoveState], error) { return answer(m.State(ctx)) })
	api.Register(s, op("phone-move-start", http.MethodPost, "", "Move the phone with its data to another machine. It is on until the last part goes over (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Machine string `json:"machine" minLength:"1" maxLength:"40"`
			}
		},
		) (*body[PhoneMove], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(m.Move(ctx, in.Body.Machine))
		})
	api.Register(s, op("phone-move-stop", http.MethodPost, "/stop", "Ask the move of the phone to undo what it began (owner only)"),
		func(ctx context.Context, _ *none) (*body[PhoneMove], error) { return answer(m.Stop(ctx)) })
	api.Register(s, op("phone-move-back", http.MethodPost, "/back", "Take the phone back to the machine it left. When the machine it is on was removed as lost, this is also the word that it is off (owner only, recent sign-in)"),
		func(ctx context.Context, _ *none) (*body[PhoneMove], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(m.Back(ctx))
		})
	api.Register(s, op("phone-move-off", http.MethodPost, "/off", "Say that the machine the move waits for is turned off and stays off. If it is not, two phones run with one identity (owner only, recent sign-in)"),
		func(ctx context.Context, _ *none) (*body[PhoneMove], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(m.Off(ctx))
		})
	api.Register(s, op("phone-move-take", http.MethodPost, "/{machine}/take", "Use the state this phone left on a machine it ran on. The one in use stays off as the way back (owner only, recent sign-in)"),
		func(ctx context.Context, in *Path) (*body[PhoneMove], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(m.Take(ctx, in.Machine))
		})
	api.Register(s, op("phone-move-apps", http.MethodGet, "/{machine}/apps", "What a move to this machine does to each app; empty when nothing changes (owner only)"),
		func(ctx context.Context, in *Path) (*body[[]PhoneApp], error) { return answer(m.Apps(ctx, in.Machine)) })
	api.Register(s, op("phone-move-discard", http.MethodDelete, "/{machine}/phone", "Delete the phone with its data that lies on a machine where the one in use is not (owner only, recent sign-in)"),
		func(ctx context.Context, in *Path) (*none, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := m.Discard(ctx, in.Machine); err != nil {
				return nil, errHTTP(err)
			}
			return nil, nil
		})
	s.Mux.Handle("PUT /api/v1/device/move/{machine}/apps/{package}", s.RawObserved("", "phone-move-file", func(w http.ResponseWriter, r *http.Request) {
		if !works(r.Context()) {
			refuse(w, api.ErrOff())
			return
		}
		if err := m.File(r.Context(), r.PathValue("machine"), r.PathValue("package"), r.ContentLength, http.MaxBytesReader(w, r.Body, max(r.ContentLength, 0))); err != nil {
			refuse(w, errHTTP(err))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

func refuse(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	se, ok := errors.AsType[huma.StatusError](err)
	if ok {
		status = se.GetStatus()
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	if ok {
		_ = json.NewEncoder(w).Encode(se)
	}
}
