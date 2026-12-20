package repair

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/schedule"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// EscalateAfter and EscalateAttempts: a transient failure is a break only after both, and never while the server is offline.
	EscalateAfter    = 6 * time.Hour
	EscalateAttempts = 4
	// EscalateOffline: a server offline for this long since the first failure escalates anyway, as hosts that never answer may look like its own outage.
	EscalateOffline = 24 * time.Hour
	keepRetries     = 7 * 24 * time.Hour
)

// Delays are the waits before the next try of a task that failed for a passing reason; the last one repeats.
var Delays = []time.Duration{2 * time.Minute, 10 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

type Retrier interface {
	RetryAt(ctx context.Context, taskID string, at time.Time) bool
	Seed() string
}

// RetryDelay is the wait before try attempt+1, within 20% either way of its step, the same for a task and attempt on every restart.
func RetryDelay(seed, key string, attempt int) time.Duration {
	base := Delays[min(max(attempt, 1), len(Delays))-1]
	width := base * 2 / 5
	return base - base/5 + time.Duration(schedule.Hash(seed, key+"#"+strconv.Itoa(attempt))%uint64(width+1))
}

func escalates(attempts int64, first, now time.Time) bool {
	return attempts >= EscalateAttempts && now.Sub(first) >= EscalateAfter
}

// transient tries a task again later instead of repairing it; true means it failed long enough to be a break.
func (s *Service) transient(ctx context.Context, r runs.SkillRun) bool {
	if s.d.Retry == nil || r.TaskID == "" {
		return false
	}
	now := s.d.Now()
	attempts, first := int64(1), now.Unix()
	if row, err := s.d.Q.GetRepairRetry(ctx, r.TaskID); err == nil && row.Ref == r.Ref {
		attempts, first = row.Attempts+1, row.FirstAt
	}
	if s.changedSomething(ctx, r) {
		_ = s.d.Q.DeleteRepairRetry(ctx, r.TaskID)
		return false
	}
	if escalates(attempts, time.Unix(first, 0), now) && (!s.offline.Offline() || now.Sub(time.Unix(first, 0)) >= EscalateOffline) {
		_ = s.d.Q.DeleteRepairRetry(ctx, r.TaskID)
		return true
	}
	at := now.Add(RetryDelay(s.d.Retry.Seed(), r.TaskID, int(attempts)))
	if !s.d.Retry.RetryAt(ctx, r.TaskID, at) {
		_ = s.d.Q.DeleteRepairRetry(ctx, r.TaskID)
		return false
	}
	host := ""
	if r.Failure != nil {
		host = r.Failure.Host
	}
	_ = s.d.Q.PutRepairRetry(ctx, db.PutRepairRetryParams{TaskID: r.TaskID, Skill: r.Skill, Ref: r.Ref, Run: r.ID, Host: host, Attempts: attempts, FirstAt: first, NextAt: at.Unix()})
	return false
}

// changedSomething is a run that paid, sent or deleted before it failed, or whose steps are unknown: running it again early could repeat that.
func (s *Service) changedSomething(ctx context.Context, r runs.SkillRun) bool {
	steps, outside, err := s.d.Skills.RunSteps(ctx, r.Work, r.ID)
	return err != nil || outside || slices.ContainsFunc(steps, func(x skills.RecordedStep) bool { return x.Effect })
}

// Retrying is true when r's failure booked a try of its task: the owner hears of it only if it escalates.
func (s *Service) Retrying(ctx context.Context, r runs.SkillRun) bool {
	if r.TaskID == "" {
		return false
	}
	row, err := s.d.Q.GetRepairRetry(ctx, r.TaskID)
	return err == nil && row.Run == r.ID
}

func (s *Service) recovered(ctx context.Context, taskID string) {
	_ = s.d.Q.DeleteRepairRetry(ctx, taskID)
}

// catchUp tries every waiting task once now: the server is back online.
func (s *Service) catchUp(ctx context.Context) {
	if s.d.Retry == nil {
		return
	}
	rows, err := s.d.Q.ListRepairRetries(ctx)
	if err != nil {
		return
	}
	now := s.d.Now()
	for _, row := range rows {
		if !s.d.Retry.RetryAt(ctx, row.TaskID, now) {
			_ = s.d.Q.DeleteRepairRetry(ctx, row.TaskID)
			continue
		}
		row.NextAt = now.Unix()
		_ = s.d.Q.PutRepairRetry(ctx, db.PutRepairRetryParams(row))
	}
}

// Retries are the tasks waiting to try again after a passing failure, soonest first.
type Retry struct {
	TaskID   string `json:"taskId"`
	Skill    string `json:"skill"`
	Ref      string `json:"ref"`
	Run      string `json:"run"`
	Host     string `json:"host,omitempty"`
	Attempts int64  `json:"attempts"`
	FirstAt  int64  `json:"firstAt"`
	NextAt   int64  `json:"nextAt"`
}

func (s *Service) Retries(ctx context.Context) ([]Retry, error) {
	rows, err := s.d.Q.ListRepairRetries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Retry, 0, len(rows))
	for _, r := range rows {
		out = append(out, Retry(r))
	}
	return out, nil
}

// Restore brings the retries back into the schedule after a restart or a change of time zone, which recompute it.
func (s *Service) Restore(ctx context.Context) {
	if s.d.Retry == nil {
		return
	}
	now := s.d.Now()
	_ = s.d.Q.PruneRepairRetries(ctx, now.Add(-keepRetries).Unix())
	rows, err := s.d.Q.ListRepairRetries(ctx)
	if err != nil {
		return
	}
	for _, row := range rows {
		if !s.d.Retry.RetryAt(ctx, row.TaskID, time.Unix(max(row.NextAt, now.Unix()), 0)) {
			_ = s.d.Q.DeleteRepairRetry(ctx, row.TaskID)
		}
	}
}
