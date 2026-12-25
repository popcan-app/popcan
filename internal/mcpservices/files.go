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
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/sources"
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
	ServiceDrafts(ctx context.Context) ([]skills.ServiceDraft, error)
	Delete(ctx context.Context, slug, author string) error
}

// Schedules are the scheduled functions of a skill (sources.Service).
type Schedules interface {
	List(ctx context.Context, slug string) ([]sources.SourceStatus, error)
}

type McpServiceSchedule struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty" doc:"What the code says about it"`
	Every       string   `json:"every" doc:"Such as 30m, hourly or daily around 07:00"`
	Hosts       []string `json:"hosts" doc:"The sites it may reach"`
	Last        int64    `json:"last,omitempty" doc:"When it last ran; missing before the first time"`
	Done        int64    `json:"done,omitempty" doc:"When it last ran to its end without a failure"`
	Next        int64    `json:"next,omitempty" doc:"When it runs next; missing while it does not, as while the service is off"`
	State       string   `json:"state" enum:"waiting,fresh,stale,offline,broken,repairing" doc:"waiting: it never ran; stale: its last time failed or was missed; offline: the site does not answer and it is tried again; broken: its code needs a repair"`
	Reason      string   `json:"reason,omitempty" enum:"unreachable,owner,not-started,too-large,timeout,unexpected,code" doc:"Why the last time failed"`
	Running     bool     `json:"running"`
}

// The classes of a daily check that did not work.
const (
	CheckAnswer = "answer"
	CheckAway   = "away"
	CheckSlow   = "slow"
	CheckOwner  = "owner"
	CheckStart  = "start"
	CheckBroken = "broken"
)

type Runs interface {
	Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error)
	Wait(ctx context.Context, id string, max time.Duration) (runs.SkillRun, error)
}

type McpServiceCheck struct {
	Tool      string `json:"tool"`
	At        int64  `json:"at,omitempty" doc:"When Popcan last called it"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	Class     string `json:"class,omitempty" enum:"answer,away,slow,owner,start,broken" doc:"Why it did not work. answer: what came no longer fits what the tool promises; away: the site does not answer, it is asked again in an hour; slow: it did not end in time; owner: it waits for the owner's answer in the Inbox; start: it could not start; broken: the code failed"`
	Host      string `json:"host,omitempty" doc:"The site that did not answer"`
	Repairing bool   `json:"repairing" doc:"An agent repairs it now"`
	Run       string `json:"run,omitempty"`
	Request   string `json:"request,omitempty" doc:"The item of the Inbox it waits for, while that is open"`
	Next      int64  `json:"next" doc:"When it is called again at the earliest"`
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
	s.ended(ctx)
	return nil
}

func (s *Service) ended(ctx context.Context) {
	if s.d.Ended != nil {
		s.d.Ended(context.WithoutCancel(ctx))
	}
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

// Off are the modules of the services the owner switched off. Their schedules wait with them.
func (s *Service) Off(ctx context.Context) (map[string]bool, error) {
	rows, err := s.d.Q.ListMCPServices(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := map[string]bool{}
	for _, r := range rows {
		if r.Module != "" && r.Enabled != 1 {
			out[r.Module] = true
		}
	}
	return out, nil
}

func (s *Service) schedules(ctx context.Context, sk skills.Skill) ([]McpServiceSchedule, error) {
	out := []McpServiceSchedule{}
	if s.d.Schedules == nil {
		return out, nil
	}
	all, err := s.d.Schedules.List(ctx, sk.Slug)
	if err != nil {
		return nil, ErrStorage
	}
	for _, x := range all {
		v := McpServiceSchedule{Name: x.Source, Every: x.Every, Hosts: []string{}, Last: x.TriedAt, Done: x.UpdatedAt, Next: x.NextAt, State: x.State, Reason: x.Reason, Running: x.Running}
		if i := slices.IndexFunc(sk.Functions, func(f skills.Function) bool { return f.Name == x.Source }); i >= 0 {
			v.Description = textcap.Line(sk.Functions[i].Why, 600)
			v.Hosts = append(v.Hosts, sk.Functions[i].Source.Hosts...)
		}
		out = append(out, v)
	}
	return out, nil
}

const (
	DraftWriting  = "writing"
	DraftProposed = "proposed"
	DraftReview   = "review"
	DraftFull     = "full"
	DraftTaken    = "taken"
)

type McpServiceDraft struct {
	Name        string `json:"name" doc:"The end of the address it gets"`
	Title       string `json:"title,omitempty" doc:"Missing while its code was not read"`
	Description string `json:"description,omitempty"`
	State       string `json:"state" enum:"writing,proposed,review,full,taken" doc:"writing: an agent works on it; proposed: its first version waits to be taken (skills-apply-take with proposal); review: its functions wait for approval (skills-approve); full: there are 50 services, so it gets no address until one is removed; taken: another service has this name"`
	Proposal    string `json:"proposal,omitempty"`
	Chat        string `json:"chat,omitempty" doc:"The agent chat it is written in"`
	Updated     int64  `json:"updated"`
}

// Drafts lists the services that have no address yet, those that wait for the owner first.
func (s *Service) Drafts(ctx context.Context) ([]McpServiceDraft, error) {
	out := []McpServiceDraft{}
	if s.d.Files == nil {
		return out, nil
	}
	all, err := s.d.Files.List(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	rows, err := s.d.Q.ListMCPServices(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	for _, sk := range all {
		if sk.Meta.Service == nil || slices.ContainsFunc(rows, func(r db.McpService) bool { return r.Module == sk.Slug }) {
			continue
		}
		d := McpServiceDraft{Name: sk.Slug, Title: textcap.Line(sk.Meta.Name, maxTitle), Description: textcap.Line(sk.Meta.Description, maxText), State: DraftReview, Updated: sk.UpdatedAt}
		switch {
		case slices.ContainsFunc(rows, func(r db.McpService) bool { return r.Name == sk.Slug }):
			d.State = DraftTaken
		case len(rows) >= MaxServices:
			d.State = DraftFull
		}
		out = append(out, d)
	}
	written, err := s.d.Files.ServiceDrafts(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	for _, w := range written {
		d := McpServiceDraft{Name: w.Slug, State: DraftWriting, Proposal: w.Proposal, Updated: w.At}
		if w.Proposal != "" {
			d.State = DraftProposed
		}
		if s.d.ChatOf != nil {
			d.Chat = s.d.ChatOf(ctx, w.Actor)
		}
		out = append(out, d)
	}
	slices.SortStableFunc(out, func(a, b McpServiceDraft) int {
		if x, y := a.State == DraftWriting, b.State == DraftWriting; x != y {
			if x {
				return 1
			}
			return -1
		}
		return 0
	})
	return out, nil
}

func (s *Service) checkView(ctx context.Context, r db.McpService, sk skills.Skill) *McpServiceCheck {
	if sk.Meta.Service == nil || sk.Meta.Service.Check == nil {
		return nil
	}
	class, host, _ := strings.Cut(r.CheckClass, " ")
	request := ""
	if class == CheckOwner && s.d.RequestOf != nil {
		request = s.d.RequestOf(ctx, r.CheckRun)
	}
	return &McpServiceCheck{
		Request: request, Tool: sk.Meta.Service.Check.Tool, At: r.CheckedAt, OK: r.CheckedAt > 0 && r.CheckError == "", Error: r.CheckError, Run: r.CheckRun, Class: class, Host: host,
		Repairing: s.d.Repairing != nil && s.d.Repairing(ctx, r.Module+"#"+sk.Meta.Service.Check.Tool), Next: max(nextCheck(r, sk), r.CreatedAt),
	}
}

// nextCheck is when a service is due: at once after its code or an approval of it changed.
func nextCheck(r db.McpService, sk skills.Skill) int64 {
	changed := sk.UpdatedAt
	for _, f := range sk.Functions {
		changed = max(changed, f.ApprovedAt)
	}
	if r.CheckedAt > 0 && changed > r.CheckedAt {
		return min(changed, r.CheckNext)
	}
	return r.CheckNext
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
		return r.Module == "" || r.Enabled != 1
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
		if i < 0 || all[i].Meta.Service == nil || all[i].Meta.Service.Check == nil || nextCheck(r, all[i]) > s.d.Now().Unix() || ctx.Err() != nil {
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
	at := s.d.Now()
	run, err := s.d.Runs.Submit(context.WithoutCancel(ctx), runs.Request{
		Ref: ref, Params: c.Input, CallerLabel: "Daily check of " + r.Name, Caller: skills.Caller{Kind: skills.CallerCheck, ID: r.ID, Unattended: true},
	})
	if err == nil {
		run, err = s.d.Runs.Wait(ctx, run.ID, checkWait)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	every := CheckEvery
	class, problem := outcome(run, err)
	if kind, _, _ := strings.Cut(class, " "); kind == CheckAway || kind == CheckStart {
		every = checkAgain
	}
	if s.d.Q.PutMCPServiceCheck(ctx, db.PutMCPServiceCheckParams{CheckedAt: at.Unix(), CheckRun: run.ID, CheckError: problem, CheckClass: class, CheckNext: s.d.Now().Add(every).Unix(), ID: r.ID}) != nil {
		return ErrStorage
	}
	return nil
}

// outcome is the class of a check that did not work, with the site after a space where one did not answer, and words for it.
func outcome(run runs.SkillRun, err error) (class, problem string) {
	switch {
	case err != nil:
		return CheckStart, "the check could not start"
	case run.Status == runs.StatusDone:
		return "", ""
	case run.Status == runs.StatusTimedOut:
		return CheckStart, "the check got no place to run"
	case run.Status == runs.StatusQueued || run.Status == runs.StatusRunning:
		return CheckSlow, "the check did not end in time"
	case run.Status == runs.StatusWaiting:
		return CheckOwner, "the check waits for the owner"
	}
	problem, class = textcap.Line(failure(run.Failure, run.Error, false), maxProblem), CheckBroken
	switch f := run.Failure; {
	case f == nil:
	case f.Class == skills.ClassTransient:
		class = strings.TrimSpace(CheckAway + " " + textcap.Line(f.Host, 255))
	case f.Class == skills.ClassLocal:
		class = CheckOwner
	case f.Kind == scripthost.FailReturn:
		class = CheckAnswer
	}
	return class, problem
}

func folder(r db.McpService) string {
	if r.Module == "" {
		return ""
	}
	return workspace.Services + "/" + r.Module
}
