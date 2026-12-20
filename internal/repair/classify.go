package repair

import (
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
)

// Classify is the class of a failed run, from the server's own errors only: transient, local or break. A failure
// recorded before classes existed is a break, as it always was.
func Classify(r runs.SkillRun) string {
	if r.Status != runs.StatusFailed || r.Failure == nil {
		return ""
	}
	if r.Failure.Kind == skills.FailedHandoff {
		return skills.ClassBreak
	}
	switch r.Failure.Class {
	case skills.ClassTransient, skills.ClassLocal:
		return r.Failure.Class
	}
	return skills.ClassBreak
}
