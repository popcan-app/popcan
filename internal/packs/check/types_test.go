package check

import (
	"testing"

	"github.com/popcan-app/popcan/internal/skills"
)

func TestTheServiceOfSkillsIsEnoughForACheck(t *testing.T) {
	t.Parallel()
	var s Skills = (*skills.Service)(nil)
	if _, ok := s.(*skills.Service); !ok {
		t.Fatal("another service")
	}
}
