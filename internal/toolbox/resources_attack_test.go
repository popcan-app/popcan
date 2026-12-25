package toolbox_test

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

// TestCutsLeaveNoHalfValue moves a typed value over the place where a long text is cut.
func TestCutsLeaveNoHalfValue(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	const value = "Zq7#hunter"
	mask := signin.NewMask(time.Now)
	mask.Add(value, time.Now().Add(time.Hour))
	sk := skills.New(skills.MemoryRepo(time.Now), st.Q, runnertest.New(t), skills.Deps{}, time.Now)
	long := strings.Repeat("x", 400<<10)
	if _, err := sk.Save(t.Context(), "demo", scripthost.Files{"index.ts": "import { fn } from \"popcan\"\nexport const meta = { name: \"Demo\" }\nexport const a = fn({ why: \"A\" }, () => 1)\n", "long.ts": "// " + long + "\n"}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	c := token("skills.read", "skills.run", "skills.draft")
	for pad := 12<<10 - 120; pad < 12<<10; pad++ {
		rs := &storedRuns{list: []runs.SkillRun{{ID: runMine, Ref: "demo#a", Status: runs.StatusFailed, CallerKind: "token", CallerID: "tok_1", Error: strings.Repeat("x", pad) + value + strings.Repeat("y", 200)}}}
		box, err := toolbox.Default(toolbox.Deps{Skills: sk, Runs: rs, Mask: mask, Wait: time.Second})
		if err != nil {
			t.Fatal(err)
		}
		text, err := box.Prompt(t.Context(), c, toolbox.PromptFix, nil)
		if err != nil || len(text) > 20<<10 {
			t.Fatal(len(text), err)
		}
		if strings.Contains(text, value[:3]) {
			t.Fatalf("a piece of a typed value is told with %d characters before it", pad)
		}
		if pad == 12<<10-1 {
			text, _, err = box.ReadResource(t.Context(), c, "popcan://workspace/workflows/demo/long.ts")
			if err != nil || len(text) > 60<<10 || !strings.Contains(text, "[truncated") {
				t.Error("one huge line:", len(text), err)
			}
		}
	}
}
