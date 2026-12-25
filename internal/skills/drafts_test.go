package skills_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

const shopIndex = `import { fn, s } from "popcan"
export const meta = { name: "Shop", hosts: ["api.example.com"], needs: ["net", "devices"] }
export const promos = fn({ why: "Promos", needs: ["net"], returns: s.number() }, () => {
  checkpoint("promos", { ui: { text: "Promos" }, flow: { path: "/v2/promos", status: 200 }, timeoutMs: 8000 })
  assert("some", 1 > 0)
  return COUNT
})
export const COUNT = 1
`

const shopTest = `import { expect, test } from "popcan/test"
import { COUNT } from "./index"
test("count", () => { expect(COUNT).toBe(1) })
`

type notices struct{ self, proposed []skills.SkillApply }

func (n *notices) SelfApplied(_ context.Context, a skills.SkillApply, _ []skills.FileDiff) {
	n.self = append(n.self, a)
}

func (n *notices) Refused(context.Context, skills.SkillApply) {}

func (n *notices) Settled(context.Context, string, string) {}

func (n *notices) RevertAsks(context.Context, skills.SkillApply, []skills.FileDiff) error { return nil }

func (n *notices) Proposed(_ context.Context, a skills.SkillApply, _ []skills.FileDiff) {
	n.proposed = append(n.proposed, a)
}

func shop(t *testing.T) (env, *notices) {
	t.Helper()
	e := newEnv(t)
	n := &notices{}
	e.svc.SetNotices(n)
	if _, err := e.svc.Save(t.Context(), "shop", scripthost.Files{"index.ts": shopIndex, "index.test.ts": shopTest}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "shop")
	return e, n
}

func edit(t *testing.T, e env, c skills.Caller, from, to string) skills.DraftRef {
	t.Helper()
	files, _, _, err := e.svc.Working(c, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files["index.ts"], from) {
		t.Fatalf("index.ts has no %q", from)
	}
	d, _, err := e.svc.SaveDraft(t.Context(), c, "Agent", "shop", []skills.FileChange{{Path: "index.ts", Content: new(strings.Replace(files["index.ts"], from, to, 1))}}, false, "Edit")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDraftsLeaveMainAlone(t *testing.T) {
	t.Parallel()
	e, _ := shop(t)
	ctx := t.Context()
	before, _ := e.svc.Get(ctx, "shop")
	d := edit(t, e, agent, "return COUNT", "return COUNT + 0")
	after, _ := e.svc.Get(ctx, "shop")
	if after.TreeHash != before.TreeHash || after.Functions[0].Status != skills.StatusApproved {
		t.Fatalf("a draft changed main: %+v", after)
	}
	if d.Base != before.TreeHash || d.Tree == before.TreeHash {
		t.Fatalf("draft %+v", d)
	}
	if h, _ := e.svc.Repo().History("shop", 10); len(h) != 1 {
		t.Fatalf("main history %v", h)
	}
	other := skills.Caller{Kind: "token", ID: "tok_2"}
	if _, _, err := e.svc.Draft(other, "shop"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal("drafts are per actor", err)
	}
	if l, _ := e.svc.Drafts(other, "shop"); len(l) != 0 {
		t.Fatal("a token lists another actor's draft", l)
	}
	if l, _ := e.svc.Drafts(owner, "shop"); len(l) != 1 || l[0].Actor != skills.ActorOf(agent) {
		t.Fatal("the owner lists every draft", l)
	}
	d2 := edit(t, e, agent, "COUNT + 0", "COUNT + 0 + 0")
	if d2.Base != d.Base {
		t.Fatal("a second save keeps the base")
	}
	diff, err := e.svc.DraftDiff(d2)
	if err != nil || len(diff) != 1 || diff[0].Path != "index.ts" || !strings.Contains(diff[0].Patch, "+  return COUNT + 0 + 0") {
		t.Fatalf("diff %+v %v", diff, err)
	}
	if _, _, err := e.svc.SaveDraft(ctx, agent, "Agent", "shop", []skills.FileChange{{Path: "index.ts", Content: new("x\u202ey")}}, false, "Hidden"); err == nil {
		t.Fatal("hidden characters are refused in drafts too")
	}
	if _, problems, err := e.svc.SaveDraft(ctx, agent, "Agent", "shop", []skills.FileChange{{Path: "index.ts", Content: new("export const = ")}}, false, "Broken"); err != nil || len(problems) == 0 {
		t.Fatal("a draft that does not compile is saved with its problems", problems, err)
	}
	if err := e.svc.DiscardDraft(agent, "shop"); err != nil {
		t.Fatal(err)
	}
	if l, _ := e.svc.Drafts(owner, ""); len(l) != 0 {
		t.Fatal(l)
	}
}

func TestApplyDraft(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, from, to string
		applied        bool
		review         bool
		reason         string
	}{
		{name: "same rights", from: "return COUNT", to: "return COUNT * 1", applied: true},
		{name: "selector changes", from: `ui: { text: "Promos" }`, to: `ui: { text: "Offers" }`, applied: true},
		{name: "shorter wait", from: "timeoutMs: 8000", to: "timeoutMs: 5000", applied: true},
		{name: "new check", from: "return COUNT", to: `assert("more", COUNT < 9); return COUNT`, applied: true},
		{name: "new need", from: `needs: ["net"], returns`, to: `needs: ["net", "devices"], returns`, review: true, reason: "promos needs devices"},
		{name: "new host", from: `hosts: ["api.example.com"]`, to: `hosts: ["api.example.com", "evil.example.com"]`, review: true, reason: "new hosts evil.example.com"},
		{name: "new risk", from: `why: "Promos",`, to: `why: "Promos", risk: ["pays"], mutates: true,`, review: true, reason: "promos gains the risk pays"},
		{name: "new function", from: "export const COUNT", to: "export const more = fn({ why: \"More\" }, () => 2)\nexport const COUNT", review: true, reason: "new function more"},
		{name: "returns change", from: "returns: s.number()", to: "returns: s.any()", review: true, reason: "promos changes what it returns"},
		{name: "checkpoint removed", from: `checkpoint("promos", { ui: { text: "Promos" }, flow: { path: "/v2/promos", status: 200 }, timeoutMs: 8000 })`, to: "", review: true, reason: `checkpoint "promos" is removed or weaker`},
		{name: "checkpoint soft", from: `checkpoint("promos"`, to: `checkpoint.soft("promos"`, review: true, reason: `checkpoint "promos" is removed or weaker`},
		{name: "longer wait", from: "timeoutMs: 8000", to: "timeoutMs: 9000", review: true, reason: `checkpoint "promos" is removed or weaker`},
		{name: "condition dropped", from: `flow: { path: "/v2/promos", status: 200 }, `, to: "", review: true, reason: `checkpoint "promos" is removed or weaker`},
		{name: "status loosened", from: "status: 200", to: "status: [200, 500]", review: true, reason: `checkpoint "promos" is removed or weaker`},
		{name: "assert changed", from: "1 > 0", to: "true", review: true, reason: `assert "some" is removed or weaker`},
		{name: "assert renamed", from: `assert("some"`, to: `assert("other"`, review: true, reason: `assert "some" is removed or weaker`},
		{name: "check fails", from: "return COUNT", to: "return COUNT +", reason: "the check found errors"},
		{name: "tests fail", from: "export const COUNT = 1", to: "export const COUNT = 2", reason: "tests failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, n := shop(t)
			ctx := t.Context()
			before, _ := e.svc.Get(ctx, "shop")
			d := edit(t, e, agent, tc.from, tc.to)
			res, err := e.svc.ApplyDraft(ctx, agent, "MCP client", "shop", "fix")
			if err != nil {
				t.Fatal(err)
			}
			if res.Applied != tc.applied || res.Review != tc.review || tc.reason != "" && !slices.Contains(res.Reasons, tc.reason) {
				t.Fatalf("got %+v", res)
			}
			after, _ := e.svc.Get(ctx, "shop")
			if !tc.applied {
				if after.TreeHash != before.TreeHash {
					t.Fatal("main changed without a self-apply")
				}
				if _, _, err := e.svc.Draft(agent, "shop"); err != nil {
					t.Fatal("the draft stays", err)
				}
				if tc.review != (len(n.proposed) == 1) || len(n.self) != 0 {
					t.Fatalf("notices %+v", n)
				}
				return
			}
			if after.TreeHash != d.Tree || len(n.self) != 1 || n.self[0].FromTree != before.TreeHash || n.self[0].ToTree != d.Tree {
				t.Fatalf("after %s, notices %+v", after.TreeHash, n)
			}
			for _, f := range after.Functions {
				if f.Status != skills.StatusApproved {
					t.Fatalf("self-applied %s is %s", f.Name, f.Status)
				}
			}
			if _, _, err := e.svc.Draft(agent, "shop"); !errors.Is(err, skills.ErrNotFound) {
				t.Fatal("the applied draft is gone", err)
			}
			if _, err := e.svc.Authorize(ctx, agent, "shop", "promos"); err != nil {
				t.Fatal("an agent may call the self-applied version", err)
			}
			reverted, err := e.svc.Revert(ctx, res.Apply)
			if err != nil {
				t.Fatal(err)
			}
			if reverted.TreeHash != before.TreeHash || reverted.Functions[0].Status != skills.StatusApproved {
				t.Fatalf("revert %+v", reverted)
			}
			if _, err := e.svc.Revert(ctx, res.Apply); !errors.Is(err, skills.ErrChanged) {
				t.Fatal("a revert happens once", err)
			}
		})
	}
}

func TestApplyNeedsTheOwner(t *testing.T) {
	t.Parallel()
	e, n := shop(t)
	ctx := t.Context()
	files := scripthost.Files{"index.ts": "import { fn } from \"popcan\"\nexport const meta = { name: \"New\" }\nexport const go = fn({ why: \"Go\" }, () => 1)\n"}
	if _, _, err := e.svc.SaveDraft(ctx, agent, "Agent", "fresh", []skills.FileChange{{Path: "index.ts", Content: new(files["index.ts"])}}, false, "New"); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.ApplyDraft(ctx, agent, "MCP client", "fresh", "")
	if err != nil || !res.Review || res.Reasons[0] != "a new skill needs the owner's first approval" {
		t.Fatal(res, err)
	}
	again, _ := e.svc.ApplyDraft(ctx, agent, "MCP client", "fresh", "")
	if again.Apply != res.Apply || len(n.proposed) != 1 {
		t.Fatal("the same draft is proposed once", again, n.proposed)
	}
	if _, err := e.svc.Get(ctx, "fresh"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal("a proposal is not on main")
	}
	sk, err := e.svc.TakeDraft(ctx, res.Apply)
	if err != nil || sk.Functions[0].Status != skills.StatusPending {
		t.Fatal("taking a draft puts it on main for review", sk, err)
	}
	if h, _ := e.svc.Repo().History("fresh", 1); len(h) != 1 || skills.AuthorKind(h[0].Author) != "agent" {
		t.Fatal("the commit is the agent's", h)
	}
	if _, err := e.svc.TakeDraft(ctx, res.Apply); !errors.Is(err, skills.ErrChanged) {
		t.Fatal(err)
	}

	edit(t, e, agent, "return COUNT", "return COUNT * 1")
	if _, err := e.svc.Revoke(ctx, "shop", "promos"); err != nil {
		t.Fatal(err)
	}
	res, _ = e.svc.ApplyDraft(ctx, agent, "MCP client", "shop", "")
	if !res.Review || res.Reasons[0] != "function promos waits for the owner" {
		t.Fatal("a skill with pending functions goes to the owner", res)
	}
	if err := e.svc.DiscardProposal(ctx, res.Apply); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Draft(agent, "shop"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal("a discarded proposal drops the draft")
	}
}

func TestApplyStaleDraft(t *testing.T) {
	t.Parallel()
	e, n := shop(t)
	ctx := t.Context()
	edit(t, e, agent, "return COUNT", "return COUNT * 1")
	other := skills.Caller{Kind: "token", ID: "tok_2"}
	_, _, err := e.svc.SaveDraft(ctx, other, "Other", "shop", []skills.FileChange{{Path: "notes.md", Content: new("y")}}, false, "Notes")
	if busy, ok := errors.AsType[*workspace.EditingError](err); !ok || busy.Actor != skills.ActorOf(agent) {
		t.Fatal("a second editor is told who holds the skill", err)
	}
	e.svc.Release(agent, "shop")
	edit(t, e, other, "return COUNT", "return COUNT * 2")
	if res, err := e.svc.ApplyDraft(ctx, other, "Other", "shop", ""); err != nil || !res.Applied {
		t.Fatal(res, err)
	}
	_, err = e.svc.ApplyDraft(ctx, agent, "MCP client", "shop", "")
	if conflict, ok := errors.AsType[*skills.ConflictError](err); !ok || !errors.Is(err, skills.ErrStale) || len(conflict.Paths) != 1 || !strings.HasSuffix(conflict.Paths[0], "shop/index.ts") {
		t.Fatal("a draft that overlaps a newer main is refused", err)
	}
	if _, _, err := e.svc.SaveDraft(ctx, agent, "Agent", "shop", []skills.FileChange{{Path: "notes.md", Content: new("x")}}, true, "Fresh"); err != nil {
		t.Fatal(err)
	}
	if res, err := e.svc.ApplyDraft(ctx, agent, "MCP client", "shop", ""); err != nil || !res.Applied {
		t.Fatal("a fresh draft starts from main", res, err)
	}
	if len(n.self) != 2 {
		t.Fatal(n.self)
	}
	if _, err := e.svc.Revert(ctx, n.self[0].ID); !errors.Is(err, skills.ErrChanged) {
		t.Fatal("an older self-apply is not reverted over a newer one", err)
	}
	if l, _ := e.svc.Applies(ctx, "shop", 0); len(l) != 2 || l[0].Kind != skills.ApplySelf || l[1].Status != skills.ApplyApplied {
		t.Fatal(l)
	}
}

func TestAgentAppliesWithinItsOwnRights(t *testing.T) {
	t.Parallel()
	e, n := shop(t)
	ctx := t.Context()
	src := "import { fn } from \"popcan\"\nexport const meta = { name: \"Card\", hosts: [\"api.example.com\"], needs: [\"net\", \"widgets\"] }\nexport const go = fn({ why: \"Go\", needs: [\"net\", \"widgets\"] }, () => 1)\n"
	if _, _, err := e.svc.SaveDraft(ctx, builtin, "Agent", "card", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "New"); err != nil {
		t.Fatal(err)
	}
	e.review.Store(true)
	res, err := e.svc.ApplyDraft(ctx, builtin, "Agent", "card", "")
	if err != nil || !res.Review || res.Applied {
		t.Fatal("the owner asked to review every change", res, err)
	}
	if err := e.svc.DiscardProposal(ctx, res.Apply); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.SaveDraft(ctx, builtin, "Agent", "card", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "New"); err != nil {
		t.Fatal(err)
	}
	e.review.Store(false)
	res, err = e.svc.ApplyDraft(ctx, builtin, "Agent", "card", "")
	if err != nil || !res.Applied || res.Review {
		t.Fatal("a new skill within the agent's rights is applied", res, err)
	}
	sk, err := e.svc.Get(ctx, "card")
	if err != nil || sk.Functions[0].Status != skills.StatusApproved || len(n.self) != 1 {
		t.Fatal(sk, err, n.self)
	}

	edit(t, e, builtin, `needs: ["net", "devices"] }
export const promos = fn({ why: "Promos", needs: ["net"]`, `needs: ["net", "devices", "devices.shell"] }
export const promos = fn({ why: "Promos", needs: ["net", "devices.shell"]`)
	if res, _ := e.svc.ApplyDraft(ctx, builtin, "Agent", "shop", ""); !res.Review || res.Applied {
		t.Fatal("a need the agent does not hold goes to the owner", res)
	}
}

func TestSaveDraftEdits(t *testing.T) {
	t.Parallel()
	e, _ := shop(t)
	ctx := t.Context()
	save := func(ch skills.FileChange) error {
		_, _, err := e.svc.SaveDraft(ctx, agent, "Agent", "shop", []skills.FileChange{ch}, false, "Edit")
		return err
	}
	if err := save(skills.FileChange{Path: "index.ts", Edits: []skills.Edit{{Old: "export const COUNT = 1", New: "export const COUNT = 2"}, {Old: "COUNT = 2", New: "COUNT = 3"}}}); err != nil {
		t.Fatal(err)
	}
	files, _, draft, _ := e.svc.Working(agent, "shop")
	if !draft || !strings.Contains(files["index.ts"], "export const COUNT = 3") || files["index.test.ts"] != shopTest {
		t.Fatal(files["index.ts"])
	}
	for _, c := range []struct {
		ch   skills.FileChange
		want string
	}{
		{skills.FileChange{Path: "index.ts", Edits: []skills.Edit{{Old: "COUNT", New: "N"}}}, "edit 0: old appears 2 times"},
		{skills.FileChange{Path: "index.ts", Edits: []skills.Edit{{Old: "COUNT = 3", New: "COUNT = 4"}, {Old: "nope", New: ""}}}, "edit 1: old is not in the file"},
		{skills.FileChange{Path: "new.ts", Edits: []skills.Edit{{Old: "a", New: "b"}}}, "edits need an existing file"},
		{skills.FileChange{Path: "index.ts", Content: new("x"), Edits: []skills.Edit{{Old: "a", New: "b"}}}, "takes one of content, edits and delete"},
	} {
		if err := save(c.ch); !errors.Is(err, skills.ErrInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.want, err)
		}
	}
	if files, _, _, _ := e.svc.Working(agent, "shop"); !strings.Contains(files["index.ts"], "export const COUNT = 3") {
		t.Fatal("a failed edit changed the draft")
	}
}
