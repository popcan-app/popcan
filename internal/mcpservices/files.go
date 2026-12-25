package mcpservices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

// ErrFile refuses a change of what a service's file says.
var ErrFile = errors.New("mcpservices: this service is made from its file in services/")

const (
	// CheckEvery is how often Popcan calls the check a service names.
	CheckEvery = 24 * time.Hour
	checkAgain = time.Hour
	checkWait  = 2 * time.Minute
	maxProblem = 300
)

// Files are the skills on main; those with a service in their meta are services.
type Files interface {
	List(ctx context.Context) ([]skills.Skill, error)
}

type Runs interface {
	Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error)
	Wait(ctx context.Context, id string, max time.Duration) (runs.SkillRun, error)
}

type McpServiceCheck struct {
	Tool  string `json:"tool"`
	At    int64  `json:"at,omitempty" doc:"When Popcan last called it"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Run   string `json:"run,omitempty"`
	Next  int64  `json:"next" doc:"When it is called again at the earliest"`
}

func waits(sk skills.Skill) bool {
	return slices.ContainsFunc(sk.Functions, func(f skills.Function) bool { return f.Status != skills.StatusApproved })
}

// Sync brings the services made from services/<name>/ up to what the owner approved. A tool whose new version waits
// for the owner stays as it was approved, and so does one that a version not approved yet leaves out. A service whose code
// cannot be read keeps its address and keys.
func (s *Service) Sync(ctx context.Context) error {
	if s.d.Files == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.d.Files.List(ctx)
	if err != nil {
		return ErrStorage
	}
	rows, err := s.d.Q.ListMCPServices(ctx)
	if err != nil {
		return ErrStorage
	}
	var failed []error
	for _, r := range rows {
		if r.Module == "" {
			continue
		}
		i := slices.IndexFunc(all, func(sk skills.Skill) bool { return sk.Slug == r.Module })
		if i >= 0 && (all[i].Meta.Service != nil || len(all[i].Functions) == 0 || waits(all[i])) {
			continue
		}
		failed = append(failed, s.drop(ctx, r))
	}
	for _, sk := range all {
		if sk.Meta.Service == nil {
			continue
		}
		if i := slices.IndexFunc(rows, func(r db.McpService) bool { return r.Name == sk.Slug }); i >= 0 {
			failed = append(failed, s.renew(ctx, rows[i], sk))
		} else {
			failed = append(failed, s.add(ctx, sk))
		}
	}
	return errors.Join(failed...)
}

func (s *Service) drop(ctx context.Context, r db.McpService) error {
	if s.d.Q.DeleteMCPService(ctx, r.ID) != nil || s.d.Limits.TaskGone(ctx, r.ID) != nil {
		return ErrStorage
	}
	return nil
}

func (s *Service) add(ctx context.Context, sk skills.Skill) error {
	tools := s.approved(ctx, sk, nil)
	if len(tools) == 0 {
		return nil
	}
	n, err := s.d.Q.CountMCPServices(ctx)
	if err != nil {
		return ErrStorage
	}
	if n >= MaxServices {
		return fmt.Errorf("%w: %s has no address", ErrTooMany, sk.Slug)
	}
	now := s.d.Now().Unix()
	r := db.McpService{ID: ids.New("svc_"), Name: sk.Slug, Module: sk.Slug, Enabled: 1, PerMinute: DefaultPerMinute, PerDay: DefaultPerDay, SendsPerDay: DefaultSends, CreatedAt: now, UpdatedAt: now}
	if err := fill(&r, sk, tools, true); err != nil {
		return err
	}
	if err := s.limit(ctx, r); err != nil {
		return err
	}
	if s.d.Q.InsertMCPService(ctx, db.InsertMCPServiceParams(r)) != nil {
		return ErrStorage
	}
	return nil
}

func (s *Service) renew(ctx context.Context, r db.McpService, sk skills.Skill) error {
	if r.Module == "" {
		return fmt.Errorf("%w: services/%s has no address until the other service is removed", ErrTaken, sk.Slug)
	}
	was := r
	if err := fill(&r, sk, s.approved(ctx, sk, toolsOf(r)), !waits(sk)); err != nil {
		return err
	}
	if r == was {
		return nil
	}
	r.UpdatedAt = s.d.Now().Unix()
	return s.save(ctx, r)
}

func fill(r *db.McpService, sk skills.Skill, tools []closedlist.Tool, words bool) error {
	b, err := json.Marshal(tools)
	if err != nil {
		return ErrInvalid
	}
	r.Tools = string(b)
	if words {
		r.Title, r.Description = textcap.Line(sk.Meta.Name, maxTitle), textcap.Line(sk.Meta.Description, maxText)
	}
	return nil
}

// approved are the tools of the service as the owner approved them last.
func (s *Service) approved(ctx context.Context, sk skills.Skill, old []closedlist.Tool) []closedlist.Tool {
	out := []closedlist.Tool{}
	for _, f := range sk.Functions {
		if !f.Tool {
			continue
		}
		ref := sk.Slug + "#" + f.Name
		g, err := s.d.Functions.Offer(ctx, ref)
		if err != nil {
			if i := slices.IndexFunc(old, func(t closedlist.Tool) bool { return t.Function == ref }); i >= 0 {
				out = append(out, old[i])
			}
			continue
		}
		t := closedlist.Tool{Name: f.Name, Description: textcap.Line(g.Function.Why, 600), Function: ref, Rights: g.Rights()}
		t.Input, t.Wrapped = toolbox.FunctionInput(g.Function.Params)
		t.Mutates = t.Rights.Mutates || len(t.Rights.Risk) > 0
		out = append(out, t)
	}
	if waits(sk) {
		for _, t := range old {
			if !slices.ContainsFunc(out, func(o closedlist.Tool) bool { return o.Function == t.Function }) {
				out = append(out, t)
			}
		}
	}
	slices.SortFunc(out, func(a, b closedlist.Tool) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func (s *Service) checkView(r db.McpService, sk skills.Skill) *McpServiceCheck {
	if sk.Meta.Service == nil || sk.Meta.Service.Check == nil {
		return nil
	}
	return &McpServiceCheck{
		Tool: sk.Meta.Service.Check.Tool, At: r.CheckedAt, OK: r.CheckedAt > 0 && r.CheckError == "", Error: r.CheckError, Run: r.CheckRun,
		Next: max(r.CheckNext, r.CreatedAt),
	}
}

// CheckDue makes the daily call of every service that is due. The run is Popcan's own, so one that breaks is repaired
// like any other; a site that is only away for the moment is asked again in an hour.
func (s *Service) CheckDue(ctx context.Context) error {
	if s.d.Files == nil || s.d.Runs == nil {
		return nil
	}
	rows, err := s.d.Q.ListMCPServices(ctx)
	if err != nil {
		return ErrStorage
	}
	rows = slices.DeleteFunc(rows, func(r db.McpService) bool {
		return r.Module == "" || r.Enabled != 1 || r.CheckNext > s.d.Now().Unix()
	})
	if len(rows) == 0 {
		return nil
	}
	all, err := s.d.Files.List(ctx)
	if err != nil {
		return ErrStorage
	}
	var failed []error
	for _, r := range rows {
		i := slices.IndexFunc(all, func(sk skills.Skill) bool { return sk.Slug == r.Module })
		if i < 0 || all[i].Meta.Service == nil || all[i].Meta.Service.Check == nil || ctx.Err() != nil {
			continue
		}
		failed = append(failed, s.check(ctx, r, *all[i].Meta.Service.Check))
	}
	return errors.Join(failed...)
}

func (s *Service) offered(ctx context.Context, ref string) bool {
	_, err := s.d.Functions.Offer(ctx, ref)
	return err == nil
}

func (s *Service) check(ctx context.Context, r db.McpService, c skills.ServiceCheck) error {
	ref := r.Module + "#" + c.Tool
	if !s.offered(ctx, ref) {
		return nil
	}
	run, err := s.d.Runs.Submit(context.WithoutCancel(ctx), runs.Request{
		Ref: ref, Params: c.Input, CallerLabel: "Daily check of " + r.Name, Caller: skills.Caller{Kind: skills.CallerCheck, ID: r.ID, Unattended: true},
	})
	if err == nil {
		run, err = s.d.Runs.Wait(ctx, run.ID, checkWait)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	at, every, problem := s.d.Now(), CheckEvery, ""
	switch {
	case err != nil:
		every, problem = checkAgain, "the check could not start"
	case run.Status == runs.StatusDone:
	case run.Status == runs.StatusQueued || run.Status == runs.StatusRunning:
		problem = "the check did not end in time"
	case run.Status == runs.StatusWaiting:
		problem = "the check waits for the owner"
	default:
		problem = textcap.Line(failure(run.Failure, run.Error, false), maxProblem)
		if run.Failure != nil && run.Failure.Class == skills.ClassTransient {
			every = checkAgain
		}
	}
	if s.d.Q.PutMCPServiceCheck(ctx, db.PutMCPServiceCheckParams{CheckedAt: at.Unix(), CheckRun: run.ID, CheckError: problem, CheckNext: at.Add(every).Unix(), ID: r.ID}) != nil {
		return ErrStorage
	}
	return nil
}

func folder(r db.McpService) string {
	if r.Module == "" {
		return ""
	}
	return workspace.Services + "/" + r.Module
}
