package repair

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Watch is how many runs of a repaired function are followed after the fix.
const Watch = 3

type Reports interface {
	Report(ctx context.Context, r Report)
}

// Report is the Inbox card of a finished repair. Apply and Patch name the change to roll back.
type Report struct {
	Repair    RepairItem
	Skill     string
	Title     string
	Body      string
	Apply     string
	Patch     string
	Regressed bool
}

// watch follows the runs after a fix: one that fails the same way marks the repair regressed.
func (s *Service) watch(ctx context.Context, r runs.SkillRun) {
	if r.Status != runs.StatusDone && r.Status != runs.StatusFailed || r.ResumeOf != "" || !slices.Contains(callers, r.CallerKind) {
		return
	}
	if c := Classify(r); c == skills.ClassTransient || c == skills.ClassLocal {
		return
	}
	row, err := s.d.Q.WatchedRepair(ctx, r.Ref)
	if err != nil || row.Run == r.ID || !ranTheFix(r, row) {
		return
	}
	if r.Status == runs.StatusFailed && r.Failure != nil && r.Failure.Signature() == row.Signature {
		if s.d.Q.MarkRepairRegressed(ctx, db.MarkRepairRegressedParams{RegressedAt: s.d.Now().Unix(), ID: row.ID}) == nil {
			s.regressed(ctx, row, r)
		}
		return
	}
	_ = s.d.Q.TickRepairWatch(ctx, row.ID)
}

// ranTheFix is a run of the fixed code: a failure names its tree, a run that went on started after the repair ended.
func ranTheFix(r runs.SkillRun, row db.Repair) bool {
	if r.Failure != nil && r.Failure.TreeHash != "" {
		return r.Failure.TreeHash == row.FixedTree
	}
	return r.StartedAt >= row.FinishedAt
}

func (s *Service) regressed(ctx context.Context, row db.Repair, r runs.SkillRun) {
	if s.d.Reports == nil {
		return
	}
	item := itemOf(row)
	item.RegressedAt = s.d.Now().Unix()
	rep := Report{Repair: item, Skill: row.Skill, Regressed: true, Title: "The repair of " + named(r) + " broke again"}
	rep.Body = fmt.Sprintf("Run %s failed the same way as before the repair (%s). Revert takes the fix back; nothing is reverted on its own.", r.ID, failedAt(r.Failure))
	if a, diff, ok := s.d.Skills.FixApplied(ctx, row.Skill, row.FixedTree); ok {
		rep.Apply = a.ID
		var b strings.Builder
		for _, f := range diff {
			b.WriteString(f.Patch)
		}
		rep.Patch = b.String()
	}
	s.d.Reports.Report(ctx, rep)
}

// named is the function a run called, and whose daily check that was.
func named(r runs.SkillRun) string {
	if r.CallerKind != skills.CallerCheck || r.Caller == "" {
		return r.Ref
	}
	return r.Ref + " (" + strings.ToLower(r.Caller[:1]) + r.Caller[1:] + ")"
}

func failedAt(f *skills.Failure) string {
	if f == nil {
		return "no failure record"
	}
	if f.Checkpoint != "" {
		return fmt.Sprintf("%s at checkpoint %q", f.Kind, f.Checkpoint)
	}
	return f.Kind
}

// FixTitle is the commit title of a repair's fix.
func FixTitle(r runs.SkillRun) string {
	t := "fix(" + r.Skill + "): " + r.Failure.Kind
	if r.Failure.Checkpoint != "" {
		t += " at " + r.Failure.Checkpoint
	}
	return t
}

// report tells the owner how a repair ended. A repair that is still asked or was declined says nothing.
func (s *Service) report(ctx context.Context, rep Repair, r runs.SkillRun) {
	if s.d.Reports == nil || rep.Status == StatusDeclined || rep.Status == StatusAsked || rep.ID == "" {
		return
	}
	row, err := s.d.Q.GetRepair(ctx, rep.ID)
	if err != nil {
		return
	}
	item := itemOf(row)
	out := Report{Repair: item, Skill: r.Skill}
	switch rep.Status {
	case StatusFixed:
		out.Title = "Repaired " + named(r)
	case StatusFlaky:
		out.Title = named(r) + " passed when tried again"
		out.Body = "Run " + r.ID + " failed (" + failedAt(r.Failure) + "), then went on without a change of its code. No agent was asked."
	default:
		out.Title = "Not repaired: " + named(r)
	}
	if v := item.Verdict; v != nil {
		var b strings.Builder
		fmt.Fprintf(&b, "Verdict: %s. Cause: %s", v.Verdict, v.Cause)
		for _, kv := range [][2]string{{"Evidence", v.Evidence}, {"Tried", v.Tried}, {"Next", v.Next}} {
			if kv[1] != "" {
				fmt.Fprintf(&b, "\n%s: %s", kv[0], kv[1])
			}
		}
		out.Body = b.String()
	} else if out.Body == "" {
		out.Body = "Run " + r.ID + " failed (" + failedAt(r.Failure) + "). The agent gave no verdict."
	}
	if why := s.check(ctx, row); len(why) > 0 {
		out.Body = "Check this fix: " + strings.Join(why, "; ") + ". Revert is on the card of the change.\n\n" + out.Body
	}
	s.d.Reports.Report(ctx, out)
}

// Check is what the owner should look at in the fix a repair made; nothing while the repair is not fixed.
func (s *Service) Check(ctx context.Context, id string) []string {
	row, err := s.d.Q.GetRepair(ctx, id)
	if err != nil {
		return nil
	}
	return s.check(ctx, row)
}

func (s *Service) check(ctx context.Context, row db.Repair) []string {
	if row.Status != StatusFixed {
		return nil
	}
	return s.d.Skills.FixReasons(ctx, row.Skill, row.Tree, row.FixedTree)
}
