package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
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
	if err := e.a.Surfaces.Inbox.Answer(t.Context(), old.ID, old.Nonce, answerAccept); !errors.Is(err, inbox.ErrNotPending) && !errors.Is(err, inbox.ErrNotFound) {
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
