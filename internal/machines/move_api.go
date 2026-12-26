package machines

import (
	"context"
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
	api.Register(s, op("phone-move-back", http.MethodPost, "/back", "Take the phone back to the machine it left (owner only, recent sign-in)"),
		func(ctx context.Context, _ *none) (*body[PhoneMove], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(m.Back(ctx))
		})
}
