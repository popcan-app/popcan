package repair

import (
	"context"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

func ofSource(r runs.SkillRun) bool { return r.CallerKind == skills.CallerSource }

func (s *Service) shown(ctx context.Context, r runs.SkillRun) bool {
	return s.d.Shown != nil && s.d.Shown(ctx, r.Skill)
}

// seen is a failure of a source that an agent already looked at or the owner left alone on this version of the code: the
// next try of its schedule would only fail the same way. A repair that was cut short does not count.
func (s *Service) seen(ctx context.Context, r runs.SkillRun) bool {
	n, err := s.d.Q.CountRepairsOfTree(ctx, db.CountRepairsOfTreeParams{Skill: r.Skill, Signature: r.Failure.Signature(), Tree: r.Failure.TreeHash})
	return err != nil || n > 0
}

// confirmed is what the skill lets a repair do after x tried the failed run of a source again: nothing unless x broke the
// same way and the owner still sees the module.
func (s *Service) confirmed(ctx context.Context, r, x runs.SkillRun, ok bool) string {
	if !ok || Classify(x) != skills.ClassBreak || x.Failure.Signature() != r.Failure.Signature() || !s.shown(ctx, r) {
		return PolicyOff
	}
	sk, err := s.d.Skills.Get(ctx, r.Skill)
	if err != nil {
		return PolicyOff
	}
	return policy(sk)
}

// Repairing tells whether an agent repairs ref now.
func (s *Service) Repairing(ctx context.Context, ref string) bool {
	n, err := s.d.Q.CountRunningRepairs(ctx, ref)
	return err == nil && n > 0
}
