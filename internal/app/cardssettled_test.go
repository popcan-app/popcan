package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

type changeEnv struct {
	*sendEnv
	sk    *skills.Service
	agent skills.Caller
}

func newChangeEnv(t *testing.T) changeEnv {
	e := newSendEnv(t)
	return changeEnv{e, e.a.Agents.Skills, skills.Caller{Kind: "token", ID: "tok_1", Allow: func(string) bool { return false }}}
}

func (e changeEnv) propose(text string) skills.ApplyResult {
	e.t.Helper()
	if _, err := e.sk.EditWorkspace(e.t.Context(), e.agent, "Helper", []skills.FileChange{{Path: "AGENTS.local.md", Content: &text}}, false, "Rule"); err != nil {
		e.t.Fatal(err)
	}
	res, err := e.sk.ApplyWorkspace(e.t.Context(), e.agent, "Helper", "")
	if err != nil || !res.Review {
		e.t.Fatalf("%+v %v", res, err)
	}
	return res
}

func (e changeEnv) cards(status string) []inbox.InboxItem {
	e.t.Helper()
	l, _, err := e.a.Surfaces.Inbox.List(e.t.Context(), inbox.FilterAll, "", 50)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []inbox.InboxItem
	for _, it := range l {
		if it.Sender == "Helper" && it.Kind == inbox.KindQuestion && it.Status == status {
			out = append(out, it)
		}
	}
	return out
}

func TestACardOfAChangeClosesWithTheChange(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		settle func(e changeEnv, id string) error
		status string
		answer string
	}{
		"taken":     {func(e changeEnv, id string) error { _, err := e.sk.TakeDraft(e.t.Context(), id); return err }, inbox.StatusAnswered, answerAccept},
		"discarded": {func(e changeEnv, id string) error { return e.sk.DiscardProposal(e.t.Context(), id) }, inbox.StatusAnswered, answerDrop},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newChangeEnv(t)
			res := e.propose("Be kind.\n")
			open := e.cards(inbox.StatusPending)
			if len(open) != 1 || open[0].Warning != inbox.WarnInstructions || open[0].Effect == "" || open[0].ExpiresAt-open[0].CreatedAt != int64(7*24*time.Hour/time.Second) {
				t.Fatalf("%+v", open)
			}
			if err := c.settle(e, res.Apply); err != nil {
				t.Fatal(err)
			}
			if left := e.cards(inbox.StatusPending); len(left) != 0 {
				t.Fatalf("the card is still open: %+v", left)
			}
			if done := e.cards(c.status); len(done) != 1 || done[0].Answer != c.answer || done[0].AnsweredIn != inbox.InChange || done[0].AnsweredAt == 0 {
				t.Fatalf("%+v", done)
			}
		})
	}
}

func TestANewerProposalClosesTheOldCard(t *testing.T) {
	t.Parallel()
	e := newChangeEnv(t)
	e.propose("Be kind.\n")
	old := e.cards(inbox.StatusPending)[0]
	e.propose("Be brief.\n")
	if open := e.cards(inbox.StatusPending); len(open) != 1 || open[0].ID == old.ID || !strings.Contains(open[0].Details, "Be brief.") {
		t.Fatalf("%+v", open)
	}
	if err := e.a.Surfaces.Inbox.Answer(t.Context(), old.ID, old.Nonce, answerAccept); !errors.Is(err, inbox.ErrNoEffect) {
		t.Fatal(err)
	}
}

func TestAnUnansweredProposalLapsesAndCanBeAskedAgain(t *testing.T) {
	t.Parallel()
	e := newChangeEnv(t)
	res := e.propose("Be kind.\n")
	card := e.cards(inbox.StatusPending)[0]
	if err := e.a.Surfaces.Inbox.Withdraw(t.Context(), card.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sk.TakeDraft(t.Context(), res.Apply); !errors.Is(err, skills.ErrChanged) {
		t.Fatalf("a lapsed change was taken: %v", err)
	}
	again, err := e.sk.ApplyWorkspace(t.Context(), e.agent, "Helper", "")
	if err != nil || !again.Review || again.Apply == res.Apply || len(e.cards(inbox.StatusPending)) != 1 {
		t.Fatalf("%+v %v", again, err)
	}
}

func TestDecliningACardOfAChangeDiscardsIt(t *testing.T) {
	t.Parallel()
	e := newChangeEnv(t)
	res := e.propose("Be kind.\n")
	card := e.cards(inbox.StatusPending)[0]
	if err := e.a.Surfaces.Inbox.Decide(t.Context(), card.ID, card.Nonce, inbox.Deny); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sk.TakeDraft(t.Context(), res.Apply); !errors.Is(err, skills.ErrChanged) {
		t.Fatal(err)
	}
}

func (e changeEnv) write(path, text string) {
	e.t.Helper()
	free := skills.Caller{Kind: "agent", ID: "builtin", Allow: func(string) bool { return true }}
	if _, err := e.sk.EditWorkspace(e.t.Context(), free, "Helper", []skills.FileChange{{Path: path, Content: &text}}, false, "Write"); err != nil {
		e.t.Fatal(err)
	}
	if res, err := e.sk.ApplyWorkspace(e.t.Context(), free, "Helper", ""); err != nil || !res.Applied {
		e.t.Fatalf("%+v %v", res, err)
	}
}

func TestOnlyTheNewestChangeOfAFileKeepsItsCard(t *testing.T) {
	t.Parallel()
	e := newChangeEnv(t)
	e.write("shared/other.ts", "export const other = 1\n")
	for _, text := range []string{"export const plan = 1\n", "export const plan = 2\n", "export const plan = 3\n"} {
		e.write("shared/plan.ts", text)
	}
	open := e.cards(inbox.StatusPending)
	if len(open) != 2 || !strings.Contains(open[0].Details+open[1].Details, "+export const plan = 3") || !strings.Contains(open[0].Details+open[1].Details, "+export const other") {
		t.Fatalf("%d cards are open: %+v", len(open), open)
	}
	closed := e.cards(inbox.StatusExpired)
	if len(closed) != 2 || closed[0].Result == nil || !strings.Contains(closed[0].Result.Reason, "newer change") {
		t.Fatalf("%+v", closed)
	}
	if err := e.a.Surfaces.Inbox.Answer(t.Context(), closed[0].ID, closed[0].Nonce, answerRevert); !errors.Is(err, inbox.ErrNoEffect) {
		t.Fatal(err)
	}
	for _, it := range open {
		if err := e.a.Surfaces.Inbox.Answer(t.Context(), it.ID, it.Nonce, answerRevert); err != nil {
			t.Fatalf("a card was offered that cannot be reverted: %v", err)
		}
	}
	if text, err := e.sk.WorkspaceRead(t.Context(), e.agent, "shared/plan.ts", true); err != nil || text != "export const plan = 2\n" {
		t.Fatalf("%q %v", text, err)
	}
}

func TestADeletedSkillTakesItsCardsAlong(t *testing.T) {
	t.Parallel()
	e := newChangeEnv(t)
	body := strings.Replace(textingSkill, `return "done"`, `return "sent"`, 1)
	if _, _, err := e.sk.SaveDraft(t.Context(), e.agent, "Helper", "texts", []skills.FileChange{{Path: "index.ts", Content: &body}}, false, "Sent"); err != nil {
		t.Fatal(err)
	}
	if res, err := e.sk.ApplyDraft(t.Context(), e.agent, "Helper", "texts", ""); err != nil || !res.Applied && !res.Review {
		t.Fatalf("%+v %v", res, err)
	}
	if open := e.cards(inbox.StatusPending); len(open) != 1 {
		t.Fatalf("%+v", open)
	}
	if err := e.sk.Delete(t.Context(), "texts", "Owner"); err != nil {
		t.Fatal(err)
	}
	if open := e.cards(inbox.StatusPending); len(open) != 0 {
		t.Fatalf("%+v", open)
	}
	if closed := e.cards(inbox.StatusExpired); len(closed) != 1 || closed[0].Result == nil || closed[0].Result.Reason != "The skill was deleted." {
		t.Fatalf("%+v", closed)
	}
}

type slowCard struct {
	skillNotices
	late *bool
	then func()
}

func (n slowCard) SelfApplied(ctx context.Context, a skills.SkillApply, diff []skills.FileDiff) {
	if !*n.late {
		*n.late = true
		n.then()
	}
	n.skillNotices.SelfApplied(ctx, a, diff)
}

func TestOfTwoChangesAtOnceTheLaterKeepsItsCard(t *testing.T) {
	t.Parallel()
	e := newChangeEnv(t)
	e.sk.SetNotices(slowCard{skillNotices{in: e.a.Surfaces.Inbox, loc: e.a.Settings.Location}, new(bool), func() {
		e.write("shared/plan.ts", "export const plan = 2\n")
	}})
	e.write("shared/plan.ts", "export const plan = 1\n")
	open := e.cards(inbox.StatusPending)
	if len(open) != 1 || !strings.Contains(open[0].Details, "+export const plan = 2") {
		t.Fatalf("%d cards are open: %+v", len(open), open)
	}
	if err := e.a.Surfaces.Inbox.Answer(t.Context(), open[0].ID, open[0].Nonce, answerRevert); err != nil {
		t.Fatal(err)
	}
}

func TestTheCardOfANewSkillOffersNoRevert(t *testing.T) {
	t.Parallel()
	e := newChangeEnv(t)
	free := skills.Caller{Kind: "agent", ID: "builtin", Allow: func(string) bool { return true }}
	body := "import { fn } from \"popcan\"\nexport const meta = { name: \"Greet\" }\nexport const hi = fn({ why: \"Hi\" }, () => 1)\n"
	if _, _, err := e.sk.SaveDraft(t.Context(), free, "Helper", "greet", []skills.FileChange{{Path: "index.ts", Content: &body}}, false, "Greet"); err != nil {
		t.Fatal(err)
	}
	if res, err := e.sk.ApplyDraft(t.Context(), free, "Helper", "greet", ""); err != nil || !res.Applied {
		t.Fatalf("%+v %v", res, err)
	}
	open := e.cards(inbox.StatusPending)
	if len(open) != 1 || slices.Contains(open[0].Options, answerRevert) {
		t.Fatalf("%+v", open)
	}
}

func TestTheOwnersOwnEditClosesTheCardOfAnOlderChange(t *testing.T) {
	t.Parallel()
	e := newChangeEnv(t)
	body := strings.Replace(textingSkill, `return "done"`, `return "sent"`, 1)
	if _, _, err := e.sk.SaveDraft(t.Context(), e.agent, "Helper", "texts", []skills.FileChange{{Path: "index.ts", Content: &body}}, false, "Sent"); err != nil {
		t.Fatal(err)
	}
	if res, err := e.sk.ApplyDraft(t.Context(), e.agent, "Helper", "texts", ""); err != nil || !res.Applied {
		t.Fatalf("%+v %v", res, err)
	}
	for _, c := range []struct {
		text string
		open int
	}{{body, 1}, {textingSkill, 0}} {
		if _, err := e.sk.Save(t.Context(), "texts", scripthost.Files{"index.ts": c.text}, "Edit", "Owner"); err != nil {
			t.Fatal(err)
		}
		if open := e.cards(inbox.StatusPending); len(open) != c.open {
			t.Fatalf("%d cards are open, not %d", len(open), c.open)
		}
	}
}
