package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

func TestForgetAgentsDeletesSkillArtifacts(t *testing.T) {
	ctx := t.Context()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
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
