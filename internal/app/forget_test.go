package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/skills"
)

func TestForgetAgentsDeletesSkillArtifacts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := buildWithSkills(t)
	arts := skills.SQLArtifacts(a.Store.Q)
	for _, slug := range []string{"com-greenleaf-example", "weather"} {
		if _, err := arts.Put(ctx, slug, skills.SkillArtifact{ID: "state", Kind: skills.ArtifactText}, []byte("private")); err != nil {
			t.Fatal(err)
		}
	}
	f, err := a.forgetAgents(ctx)
	if err != nil || f.Artifacts != 2 {
		t.Errorf("%+v %v", f, err)
	}
	for _, slug := range []string{"com-greenleaf-example", "weather"} {
		if l, err := a.Agents.Skills.ListArtifacts(ctx, slug); err != nil || len(l) != 0 {
			t.Errorf("%s kept %d artifacts: %v", slug, len(l), err)
		}
	}
}
