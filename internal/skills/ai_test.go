package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

const aiSkill = `import { fn, ai, s } from "popcan"
export const meta = { name: "Parcels", needs: ["ai"] }
const Parcel = s.object({ shop: s.string(), total: s.number() })
export const read = fn({ why: "Read a letter", needs: ["ai"], params: s.object({ letter: s.string() }) }, (p) => ai.extract({ input: p.letter, schema: Parcel }))
`

const aiSkillTest = `import { test, expect } from "popcan/test"
import { read } from "./index"
test("a parcel", () => expect(read({ letter: "Your Greenleaf parcel, 2.50" }).total).toBe(2.5))
`

// liveAI fails a test that reaches it.
type liveAI struct {
	ai.Service
	t       *testing.T
	allowed bool
	calls   int
}

func (l *liveAI) Extract(_ context.Context, c ai.Caller, _ ai.ExtractCall) (json.RawMessage, int64, error) {
	l.calls++
	if !l.allowed {
		l.t.Error("a test of a skill reached the models")
	}
	return json.RawMessage(`{"shop":"` + c.Skill + `","total":4}`), 10, nil
}

func newAIEnv(t *testing.T) (*skills.Service, *liveAI) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	live := &liveAI{t: t}
	return skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{AI: live}, clock), live
}

func TestSkillTestsAnswerFromFixtures(t *testing.T) {
	t.Parallel()
	svc, _ := newAIEnv(t)
	files := scripthost.Files{"index.ts": aiSkill, "read.test.ts": aiSkillTest}
	cases := []struct{ name, fixture, fails string }{
		{"recorded", `{ "extract": [{ "when": "Other", "answer": {} }, { "when": "Greenleaf", "answer": { "shop": "Greenleaf", "total": 2.5 } }] }`, ""},
		{"no file", "", "Record one: run the function with skills_dryrun"},
		{"no match", `{ "extract": [{ "when": "Other", "answer": {} }] }`, `no answer for ai.extract with "Your Greenleaf parcel, 2.50"`},
		{"broken", `{ "extract": `, "cannot be read; it looks like"},
		{"wrong shape", `{ "extract": [{ "answer": { "total": "2,50" } }] }`, "does not fit the schema"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			delete(files, "fixtures/ai.json")
			if c.fixture != "" {
				files["fixtures/ai.json"] = c.fixture
			}
			res := svc.TestFiles(t.Context(), "parcels", files)
			if res.Error != "" || len(res.Results) != 1 {
				t.Fatalf("%+v", res)
			}
			got := res.Results[0]
			if got.OK != (c.fails == "") {
				t.Fatalf("%+v", got)
			}
			if !strings.Contains(got.Error, c.fails) {
				t.Fatalf("%s does not say %s", got.Error, c.fails)
			}
		})
	}
}

func TestASkillCallsTheModel(t *testing.T) {
	t.Parallel()
	svc, live := newAIEnv(t)
	live.allowed = true
	ctx := t.Context()
	if _, err := svc.Save(ctx, "parcels", scripthost.Files{"index.ts": aiSkill}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	without := skills.Caller{Kind: "agent", ID: "builtin", Allow: func(need string) bool { return need != "ai" }}
	params := json.RawMessage(`{"letter":"x"}`)
	approveAll(t, svc, "parcels")
	if _, err := svc.Call(ctx, without, "parcels#read", params, skills.Hooks{}); !errors.Is(err, skills.ErrDenied) || live.calls != 0 {
		t.Fatal("ran for a caller without models.use", err)
	}
	if out, err := svc.Call(ctx, agent, "parcels#read", params, skills.Hooks{}); err != nil || string(out) != `{"shop":"parcels","total":4}` || live.calls != 1 {
		t.Fatal(string(out), live.calls, err)
	}
	if skills.NeedScope("ai") != "models.use" {
		t.Fatal(skills.NeedScope("ai"))
	}
}
