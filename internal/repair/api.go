package repair

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

func Register(s *api.Server, svc *Service) {
	api.Register(s, api.Scoped(huma.Operation{
		OperationID: "repairs-list", Method: http.MethodGet, Path: "/api/v1/repairs", Tags: []string{"Runs"},
		Summary: "A skill's repairs of the last 30 days, newest first",
	}, "skills.read"),
		func(ctx context.Context, in *struct {
			Skill string `query:"skill" required:"true" minLength:"1" maxLength:"64"`
		},
		) (*struct{ Body []RepairItem }, error) {
			if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
				return nil, huma.Error403Forbidden("only the owner reads repairs")
			}
			l, err := svc.List(ctx, in.Skill)
			if err != nil {
				return nil, api.Fail(err, "repairs are not available")
			}
			return &struct{ Body []RepairItem }{Body: l}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{
		OperationID: "repairs-report", Method: http.MethodGet, Path: "/api/v1/repairs/report", Tags: []string{"Runs"},
		Summary: "Runs, breaks and repairs by week and skill, newest week first, of what is still kept",
	}, "skills.read"),
		func(ctx context.Context, in *struct {
			Weeks int `query:"weeks" minimum:"0" maximum:"5"`
		},
		) (*struct{ Body []SkillWeek }, error) {
			if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
				return nil, huma.Error403Forbidden("only the owner reads repairs")
			}
			l, err := svc.Tally(ctx, in.Weeks)
			if err != nil {
				return nil, api.Fail(err, "the report is not available")
			}
			return &struct{ Body []SkillWeek }{Body: l}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{
		OperationID: "runs-repair", Method: http.MethodPost, Path: "/api/v1/runs/{id}/repair", Tags: []string{"Runs"},
		Summary: "Ask the built-in agent to repair a run that failed at a checkpoint or check",
	}, "skills.run"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{ Body Repair }, error) {
			if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
				return nil, huma.Error403Forbidden("only the owner can start a repair")
			}
			r, err := svc.Repair(ctx, in.ID)
			switch {
			case errors.Is(err, runs.ErrNotFound):
				return nil, huma.Error404NotFound("run not found")
			case errors.Is(err, ErrNotFailed):
				return nil, huma.Error409Conflict(err.Error())
			case errors.Is(err, ErrLimit):
				return nil, huma.Error429TooManyRequests(err.Error())
			case errors.Is(err, ErrOff):
				return nil, huma.Error503ServiceUnavailable(err.Error())
			case errors.Is(err, workspace.ErrEditing):
				return nil, skills.ErrToHTTP(err)
			case err != nil:
				return nil, api.Fail(err, "the repair did not start")
			}
			return &struct{ Body Repair }{Body: r}, nil
		})
}
