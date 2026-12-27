package machines

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

// RegisterMain adds the operations whether the part is on or not. While m or t is nil its half is off.
func RegisterMain(s *api.Server, m MainMover, t MainTaker, on func(context.Context) bool, recent func(context.Context) error) {
	s.PrefixSchemas("github.com/popcan-app/popcan/internal/serverapps/spec", "ServerApp")
	op := func(there bool, id, method, at, summary string) huma.Operation {
		return api.Switched(huma.Operation{OperationID: id, Method: method, Path: "/api/v1/main-server" + at, Summary: summary, Tags: []string{"Servers"}},
			func(ctx context.Context) bool { return there && on(ctx) })
	}
	moves := func(id, method, at, summary string) huma.Operation { return op(m != nil, id, method, at, summary) }
	takes := func(id, method, at, summary string) huma.Operation { return op(t != nil, id, method, at, summary) }

	api.Register(s, moves("main-move", http.MethodGet, "/move", "Where Popcan itself can move, how far that is, and the server it was on before (owner only)"),
		func(ctx context.Context, _ *none) (*body[MainMoveState], error) { return answer(m.State(ctx)) })
	api.Register(s, moves("main-move-start", http.MethodPost, "/move", "Make another server the main one, with the panel and all data. Popcan stands still while the last part goes over (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Machine string `json:"machine" minLength:"1" maxLength:"40"`
				Keep    bool   `json:"keep" doc:"Leave the old data on this server for a way back"`
			}
		},
		) (*body[MainMove], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(m.Move(ctx, in.Body.Machine, in.Body.Keep))
		})
	api.Register(s, moves("main-move-stop", http.MethodPost, "/move/stop", "Ask the move of Popcan to undo what it began; 409 with the code way once the other server has the role (owner only)"),
		func(ctx context.Context, _ *none) (*body[MainMove], error) { return answer(m.Stop(ctx)) })
	api.Register(s, moves("main-move-back", http.MethodPost, "/move/back", "Move Popcan back to the server it was on, with everything written since (owner only, recent sign-in)"),
		func(ctx context.Context, _ *none) (*body[MainMove], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(m.Back(ctx))
		})
	api.Register(s, moves("main-move-clear", http.MethodPost, "/move/clear", "Delete what the server before still keeps of its time as the main one. There is no way back then (owner only, recent sign-in)"),
		func(ctx context.Context, _ *none) (*none, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			if err := m.Clear(ctx); err != nil {
				return nil, errHTTP(err)
			}
			return nil, nil //nolint:nilnil // huma answers 204
		})
	aside := moves("main-aside", http.MethodGet, "", "Whether this server is the main one, for a page that waits for the end of a move")
	aside.Path = AsidePath
	api.Register(s, api.Public(aside), func(context.Context, *none) (*body[MainAside], error) {
		out := MainAside{State: "main"}
		if x, ok := t.(interface{ Asking() bool }); ok && x.Asking() {
			out.Code = AsideRestored
		}
		return &body[MainAside]{out}, nil
	})

	api.Register(s, takes("main-taking", http.MethodGet, "/taking", "What this server, made from a backup, found on the servers of the lost one (owner only)"),
		func(ctx context.Context, _ *none) (*body[MainTaking], error) { return answer(t.Taking(ctx)) })
	api.Register(s, takes("main-taking-start", http.MethodPost, "/taking", "Take over the servers of the lost one. If that still runs, two servers give orders until it hears of this; 422 with the code word without off (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Off   bool `json:"off" doc:"The owner says that the lost server is off and stays off"`
				Again bool `json:"again,omitempty" doc:"The owner says the same of the later Popcan that these servers obey; without it that is 409 with the code later"`
			}
		},
		) (*body[MainTaking], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(t.TakeOver(ctx, in.Body.Off, in.Body.Again))
		})
	api.Register(s, takes("main-taking-leave", http.MethodPost, "/taking/leave", "Go on without the servers of the lost one (owner only, recent sign-in)"),
		func(ctx context.Context, _ *none) (*body[MainTaking], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(t.GoWithout(ctx))
		})
	api.Register(s, takes("main-taking-bring", http.MethodPost, "/taking/apps", "Bring every missing app of the lost server back here from its newest copy, one after another, and turn server apps on (owner only, recent sign-in)"),
		func(ctx context.Context, _ *none) (*body[MainTaking], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(t.BringApps(ctx))
		})
	api.Register(s, takes("main-taking-app", http.MethodGet, "/taking/apps/{machine}/{app}", "What an app that was found may do, before it is taken (owner only)"),
		func(ctx context.Context, in *struct {
			Machine string `path:"machine" maxLength:"40"`
			App     string `path:"app" maxLength:"64"`
		},
		) (*body[MainFoundApp], error) {
			return answer(t.FoundApp(ctx, in.Machine, in.App))
		})
	api.Register(s, takes("main-taking-answer", http.MethodPost, "/taking/things", "Take a phone or an app that was found as it is there, or leave it switched off (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Machine string `json:"machine" minLength:"1" maxLength:"40"`
				Kind    string `json:"kind" enum:"phone,app"`
				ID      string `json:"id" minLength:"1" maxLength:"64"`
				Take    bool   `json:"take"`
			}
		},
		) (*body[MainTaking], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(t.AnswerFinding(ctx, in.Body.Machine, in.Body.Kind, in.Body.ID, in.Body.Take))
		})
}
