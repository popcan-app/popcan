package sources

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrNotFound = errors.New("sources: not found")
	ErrRunning  = errors.New("sources: it is running already")
	ErrNotReady = errors.New("sources: the module cannot run now")
)

// The states of a source.
const (
	StateWaiting   = "waiting"
	StateFresh     = "fresh"
	StateStale     = "stale"
	StateOffline   = "offline"
	StateBroken    = "broken"
	StateRepairing = "repairing"
)

// The reasons a source failed for, in the server's words only: what its code said stays in its run.
const (
	ReasonUnreachable = "unreachable"
	ReasonOwner       = "owner"
	ReasonNotStarted  = "not-started"
	ReasonTooLarge    = "too-large"
	ReasonTimeout     = "timeout"
	ReasonUnexpected  = "unexpected"
	ReasonCode        = "code"
)

func reasonOf(err error, class string) string {
	switch class {
	case skills.ClassTransient:
		return ReasonUnreachable
	case skills.ClassLocal:
		return ReasonOwner
	}
	if _, ok := errors.AsType[*scripthost.CheckpointError](err); ok {
		return ReasonUnexpected
	}
	switch {
	case errors.Is(err, scripthost.ErrTooLarge):
		return ReasonTooLarge
	case errors.Is(err, scripthost.ErrTimeout):
		return ReasonTimeout
	}
	return ReasonCode
}

// SourceStatus is the state of one source, for the panel.
type SourceStatus struct {
	Source    string `json:"source"`
	Every     string `json:"every" doc:"Its schedule, such as 30m, daily around 07:00 or daily window service"`
	State     string `json:"state" enum:"waiting,fresh,stale,offline,broken,repairing" doc:"waiting: never answered nor failed; offline: what it asks does not answer and it is tried again; broken: its code needs a repair"`
	Reason    string `json:"reason,omitempty" enum:"unreachable,owner,not-started,too-large,timeout,unexpected,code" doc:"Why the last try failed"`
	UpdatedAt int64  `json:"updatedAt,omitempty" doc:"When it last answered"`
	TriedAt   int64  `json:"triedAt,omitempty" doc:"When it last started"`
	NextAt    int64  `json:"nextAt,omitempty" doc:"When it runs next; missing while the module does not run it"`
	Attempts  int64  `json:"attempts" doc:"Failed tries in a row"`
	Running   bool   `json:"running" doc:"A run of it waits or runs now"`
	CanRun    bool   `json:"canRun" doc:"The module is active, the source approved and nobody edits it"`
	Paused    bool   `json:"paused" doc:"It waits until the server is online again"`
	Off       bool   `json:"off,omitempty" doc:"The service it belongs to is switched off, so it does not run"`
}

func ready(sk skills.Skill, f skills.Function) bool {
	return sk.State == skills.StateActive && f.Status == skills.StatusApproved && sk.Editing == nil
}

func (s *Service) busy(ref string) bool {
	running, queued := s.d.Runs.Active()
	return slices.ContainsFunc(slices.Concat(running, queued), func(r runs.SkillRun) bool { return r.Ref == ref })
}

// List is the state of every source of a module, by name.
func (s *Service) List(ctx context.Context, slug string) ([]SourceStatus, error) {
	sk, err := s.d.Skills.Get(ctx, slug)
	if errors.Is(err, skills.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.d.Q.ListModuleSources(ctx, slug)
	if err != nil {
		return nil, err
	}
	switched, err := s.d.Off(ctx)
	if err != nil {
		return nil, err
	}
	off := switched[slug]
	out := []SourceStatus{}
	for _, f := range sk.Functions {
		if f.Source == nil {
			continue
		}
		r := db.ModuleSource{}
		if i := slices.IndexFunc(rows, func(r db.ModuleSource) bool { return r.Source == f.Name }); i >= 0 {
			r = rows[i]
		}
		ref := Ref(slug, f.Name)
		st := SourceStatus{
			Source: f.Name, Every: skills.EverySpec(*f.Source), UpdatedAt: r.UpdatedAt, TriedAt: r.TriedAt, Attempts: r.Attempts, Off: off,
			Running: s.busy(ref), CanRun: ready(sk, f) && !off, Paused: needsNet(f) && s.d.Offline(),
		}
		if r.Error != "" {
			st.Reason = cmp.Or(r.Reason, reasonOf(nil, r.Class))
		}
		if st.CanRun {
			st.NextAt = cmp.Or(r.NextAt, s.d.Now().Unix())
		}
		st.State = s.stateOf(ctx, ref, sk.TreeHash, r, *f.Source, st.Paused)
		out = append(out, st)
	}
	slices.SortFunc(out, func(a, b SourceStatus) int { return cmp.Compare(a.Source, b.Source) })
	return out, nil
}

func (s *Service) stateOf(ctx context.Context, ref, tree string, r db.ModuleSource, spec scripthost.SourceSpec, paused bool) string {
	old := r.UpdatedAt > 0 && (staleAt(r, spec) <= s.d.Now().Unix() || r.Tree != tree)
	switch {
	case s.d.Repairing(ctx, ref):
		return StateRepairing
	case r.Error != "" && r.Class == skills.ClassBreak:
		return StateBroken
	case r.Error != "" && r.Class == skills.ClassTransient, old && paused:
		return StateOffline
	case r.Error != "", old:
		return StateStale
	case r.UpdatedAt == 0:
		return StateWaiting
	}
	return StateFresh
}

// Run starts a source now, whatever its schedule says and also while the server is offline; it answers the run.
func (s *Service) Run(ctx context.Context, slug, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, err := s.d.Skills.Get(ctx, slug)
	if errors.Is(err, skills.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(sk.Functions, func(f skills.Function) bool { return f.Name == name && f.Source != nil })
	if i < 0 {
		return "", ErrNotFound
	}
	f := sk.Functions[i]
	off, err := s.d.Off(ctx)
	if err != nil {
		return "", err
	}
	switch {
	case !ready(sk, f) || off[slug]:
		return "", ErrNotReady
	case s.busy(Ref(slug, name)):
		return "", ErrRunning
	}
	old, oldErr := s.d.Q.GetModuleSource(ctx, db.GetModuleSourceParams{Skill: slug, Source: name})
	r, err := s.start(ctx, due{slug: slug, name: name, spec: *f.Source, ranWith: s.ranWith(ctx, sk)}, s.d.Now())
	if err != nil && oldErr == nil {
		_ = s.d.Q.PlanModuleSource(context.WithoutCancel(ctx), db.PlanModuleSourceParams{Skill: slug, Source: name, TriedAt: old.TriedAt, NextAt: old.NextAt, RanWith: old.RanWith})
	}
	return r.ID, err
}

func (s *Service) ranWith(ctx context.Context, sk skills.Skill) string {
	return sk.TreeHash + "/" + s.d.Skills.SourceConfig(ctx, sk)
}
