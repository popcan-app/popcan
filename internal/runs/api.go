package runs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/skills"
)

func ShellRun(r SkillRun, position int) shell.Run {
	steps := make([]shell.Step, 0, len(r.Steps))
	for i, st := range r.Steps {
		steps = append(steps, shell.Step{ID: strconv.Itoa(i), Label: st.Label})
	}
	status := "running"
	if r.Status == StatusQueued {
		status = "waiting"
	}
	out := shell.Run{ID: r.ID, Skill: r.Ref, Agent: r.Caller, Display: r.Display, Profile: r.Profile, Steps: steps, Status: status}
	if position > 0 {
		out.Position = "#" + strconv.Itoa(position)
	}
	return out
}

func (s *Service) Contribute(ctx context.Context, st *shell.Status) {
	p, _ := api.PrincipalFrom(ctx)
	running, queued := s.Active()
	for _, r := range running {
		if !r.visibleTo(p) || !p.Can("skills.read") {
			continue
		}
		st.Activity.Live = append(st.Activity.Live, ShellRun(r, 0))
	}
	for i, r := range queued {
		if !r.visibleTo(p) || !p.Can("skills.read") {
			continue
		}
		st.Activity.Queued = append(st.Activity.Queued, ShellRun(r, i+1))
	}
	if len(running) > 0 {
		st.Running = true
	}
}

func errHTTP(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("run not found")
	case errors.Is(err, ErrQueueFull):
		return huma.Error429TooManyRequests("the run queue is full")
	}
	return skills.ErrToHTTP(err)
}

const sourceWidget = skills.CallerWidget

type StartBody struct {
	Params  json.RawMessage `json:"params,omitempty"`
	Profile int             `json:"profile,omitempty" minimum:"0" maximum:"999"`
	Display int             `json:"display,omitempty" minimum:"0" maximum:"64"`
	WaitMs  int             `json:"waitMs,omitempty" minimum:"0" maximum:"60000" doc:"Wait up to this long for the run to finish"`
	Source  string          `json:"source,omitempty" enum:"widget" doc:"Set when a widget named the function: the run then has the rights of an agent, not of the owner"`
}

func Register(s *api.Server, svc *Service, sk *skills.Service) {
	tags := []string{"Runs"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "runs-list", Method: http.MethodGet, Path: "/api/v1/runs", Summary: "Recent runs of skill functions, newest first; a token sees only runs it started", Tags: tags}, "skills.read"),
		func(ctx context.Context, in *struct {
			Skill string `query:"skill" maxLength:"64"`
			Task  string `query:"task" maxLength:"40"`
			Limit int    `query:"limit" minimum:"0" maximum:"500"`
		},
		) (*struct{ Body []SkillRun }, error) {
			p, _ := api.PrincipalFrom(ctx)
			l, err := svc.ListAs(ctx, p, in.Skill, in.Task, in.Limit)
			return &struct{ Body []SkillRun }{Body: l}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "runs-get", Method: http.MethodGet, Path: "/api/v1/runs/{id}", Summary: "One run with its steps and log", Tags: tags}, "skills.read"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{ Body SkillRun }, error) {
			p, _ := api.PrincipalFrom(ctx)
			r, err := svc.GetAs(ctx, p, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body SkillRun }{Body: r}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "runs-cancel", Method: http.MethodPost, Path: "/api/v1/runs/{id}/cancel", Summary: "Cancel a queued or running run", Tags: tags}, "skills.run"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{ Body SkillRun }, error) {
			p, _ := api.PrincipalFrom(ctx)
			r, err := svc.CancelAs(ctx, p, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body SkillRun }{Body: r}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "runs-start", Method: http.MethodPost, Path: "/api/v1/skills/{slug}/functions/{fn}/run", Summary: "SkillRun a skill function", Tags: tags}, "skills.run"),
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" maxLength:"64"`
			Fn   string `path:"fn" maxLength:"64"`
			Body StartBody
		},
		) (*struct{ Body SkillRun }, error) {
			p, _ := api.PrincipalFrom(ctx)
			caller, label := skills.CallerFor(p), "You"
			switch {
			case p.Kind != "owner":
				label = "API token " + p.TokenID
			case in.Body.Source == sourceWidget:
				caller, label = skills.Caller{Kind: sourceWidget, ID: sourceWidget}, "Widget"
			}
			ref := in.Slug + "#" + in.Fn
			g, err := sk.Authorize(ctx, caller, in.Slug, in.Fn)
			if err != nil {
				return nil, errHTTP(err)
			}
			if caller.Kind == skills.CallerWidget && skills.Pays(g.Function) {
				return nil, errHTTP(skills.ErrUnconfirmed)
			}
			r, err := svc.Submit(ctx, Request{Ref: ref, Params: in.Body.Params, Caller: caller, CallerLabel: label, Profile: in.Body.Profile, Display: in.Body.Display})
			if err != nil {
				return nil, errHTTP(err)
			}
			if in.Body.WaitMs > 0 {
				r, err = svc.Wait(ctx, r.ID, time.Duration(in.Body.WaitMs)*time.Millisecond)
				if err != nil {
					return nil, errHTTP(err)
				}
			}
			return &struct{ Body SkillRun }{Body: r}, nil
		})
}
