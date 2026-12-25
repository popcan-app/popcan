package tasks

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/skills"
)

func (s *Service) Contribute(ctx context.Context, st *shell.Status) {
	if !shell.Sees(ctx, "tasks.read") {
		return
	}
	for _, t := range s.Upcoming(ctx, MaxScheduled) {
		label := t.Ref
		if t.Kind == KindAgent {
			label = t.Name
		}
		st.Activity.Scheduled = append(st.Activity.Scheduled, shell.Run{
			ID: t.ID, Skill: label, Agent: t.Name, Display: t.Display, Profile: t.Profile,
			Steps: []shell.Step{}, Status: "waiting", Time: time.Unix(t.NextAt, 0).In(s.location()).Format("Mon 15:04"),
		})
	}
}

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("task not found")
	case errors.Is(err, hooks.ErrFilter):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrHookNeed):
		return huma.Error422UnprocessableEntity("the function does not ask for the right to read what starts it")
	case errors.Is(err, ErrOwned):
		return huma.Error409Conflict("a skill declares this task; change it in the skill, or turn it off")
	case errors.Is(err, ErrByEvent):
		return huma.Error409Conflict("a hook of a skill runs only when its event comes")
	case errors.Is(err, ErrFile):
		return huma.Error409Conflict("the file of this task changed; open the task again")
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrCron):
		return huma.Error422UnprocessableEntity("the task is not valid")
	case errors.Is(err, ErrAgentDenied):
		return huma.Error403Forbidden("the agent that made this task is off or lacks a scope it needs; save the task to make it yours")
	case errors.Is(err, ErrPromptTooOften):
		return huma.Error422UnprocessableEntity("a prompt task may not repeat more often than every 15 minutes")
	case errors.Is(err, ErrTooOften):
		return huma.Error422UnprocessableEntity("an agent's schedule may not run more often than every 15 minutes")
	case errors.Is(err, ErrDenied):
		return huma.Error403Forbidden("token lacks a scope this task needs")
	case errors.Is(err, ErrNoToken):
		return huma.Error409Conflict("the token that made this task is gone; save the task to make it yours")
	case errors.Is(err, ErrLimits):
		return huma.Error403Forbidden("only the owner's own session sets the sending limits of a task")
	case errors.Is(err, ErrRecent):
		return huma.NewError(http.StatusPreconditionRequired, "sign in again to continue")
	case errors.Is(err, ErrTooMany):
		return huma.Error409Conflict("too many tasks")
	case errors.Is(err, ErrUnavailable):
		return huma.Error409Conflict("the built-in agent is not configured")
	case errors.Is(err, ErrBusy):
		return huma.Error409Conflict("every place for an agent chat is taken; try again shortly")
	case errors.Is(err, ErrStorage):
		return api.Fail(err, "storage failure")
	}
	return skills.ErrToHTTP(err)
}

type taskOut struct{ Body Task }

type Zone struct {
	Name          string `json:"name"`
	OffsetMinutes int    `json:"offsetMinutes"`
}

func (s *Service) Zone() Zone {
	loc := s.location()
	_, off := s.now().In(loc).Zone()
	return Zone{Name: loc.String(), OffsetMinutes: off / 60}
}

type Preview struct {
	Cron string  `json:"cron"`
	Next []int64 `json:"next"`
}

// Register takes recent, which answers an error unless the owner signed in recently.
func Register(s *api.Server, svc *Service, recent func(ctx context.Context) error) {
	marked := func(ctx context.Context) context.Context {
		if recent != nil && recent(ctx) == nil {
			return WithRecent(ctx)
		}
		return ctx
	}
	tags := []string{"Tasks"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-list", Method: http.MethodGet, Path: "/api/v1/tasks", Summary: "Scheduled and triggered tasks", Tags: tags}, "tasks.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Task }, error) {
			l, err := svc.List(ctx)
			return &struct{ Body []Task }{Body: l}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-get", Method: http.MethodGet, Path: "/api/v1/tasks/{id}", Summary: "One task", Tags: tags}, "tasks.read"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*taskOut, error) {
			t, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &taskOut{Body: t}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-cron", Method: http.MethodGet, Path: "/api/v1/tasks-cron", Summary: "Check a cron expression and list its next times", Tags: tags}, "tasks.read"),
		func(_ context.Context, in *struct {
			Expr string `query:"expr" maxLength:"120"`
		},
		) (*struct{ Body Preview }, error) {
			c, err := ParseCron(in.Expr)
			if err != nil {
				return nil, errHTTP(err)
			}
			out := Preview{Cron: c.String(), Next: []int64{}}
			for _, t := range c.NextN(svc.now().In(svc.location()), 5) {
				out.Next = append(out.Next, t.Unix())
			}
			return &struct{ Body Preview }{Body: out}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-zone", Method: http.MethodGet, Path: "/api/v1/tasks-zone", Summary: "The time zone schedules run in and its current offset", Tags: tags}, "tasks.read"),
		func(_ context.Context, _ *struct{}) (*struct{ Body Zone }, error) {
			return &struct{ Body Zone }{Body: svc.Zone()}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-create", Method: http.MethodPost, Path: "/api/v1/tasks", Summary: "Create a task", Tags: tags}, "tasks.write"),
		func(ctx context.Context, in *struct{ Body Input }) (*taskOut, error) {
			p, _ := api.PrincipalFrom(ctx)
			t, err := svc.Create(marked(ctx), p, in.Body)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &taskOut{Body: t}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-update", Method: http.MethodPut, Path: "/api/v1/tasks/{id}", Summary: "Replace a task", Tags: tags}, "tasks.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body Input
		},
		) (*taskOut, error) {
			p, _ := api.PrincipalFrom(ctx)
			t, err := svc.Update(marked(ctx), p, in.ID, in.Body)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &taskOut{Body: t}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-enable", Method: http.MethodPost, Path: "/api/v1/tasks/{id}/enabled", Summary: "Turn a task on or off", Tags: tags}, "tasks.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Enabled bool `json:"enabled"`
			}
		},
		) (*taskOut, error) {
			p, _ := api.PrincipalFrom(ctx)
			t, err := svc.SetEnabled(ctx, p, in.ID, in.Body.Enabled)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &taskOut{Body: t}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-delete", Method: http.MethodDelete, Path: "/api/v1/tasks/{id}", Summary: "Delete a task", Tags: tags}, "tasks.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{}, error) {
			return &struct{}{}, errHTTP(svc.Delete(ctx, in.ID))
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-run", Method: http.MethodPost, Path: "/api/v1/tasks/{id}/run", Summary: "Run a task now", Tags: tags}, "tasks.run"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*taskOut, error) {
			p, _ := api.PrincipalFrom(ctx)
			t, err := svc.RunNow(ctx, p, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &taskOut{Body: t}, nil
		})
}
