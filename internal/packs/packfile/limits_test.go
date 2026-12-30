package packfile_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestTheLimitsAreThoseOfASkill(t *testing.T) {
	t.Parallel()
	if packfile.MaxModuleFiles != skills.MaxSkillFiles || packfile.MaxModuleBytes != skills.MaxSkillBytes || packfile.MaxFile != scripthost.DefaultLimits().MaxSourceBytes {
		t.Error("a pack may bring a skill that Popcan does not take, or not one it takes")
	}
}
