package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	skillsAsker  = "skills"
	toolboxAsker = "toolbox"
	cardTTL      = 24 * time.Hour
	answerKeep   = "Keep"
	answerRevert = "Revert"
	answerReview = "Send to review"
	answerAccept = "Accept"
	answerDrop   = "Discard"
)

type skillNotices struct {
	in    *inbox.Service
	audit *audit.Log
}

func noteText(note string, reasons []string) string {
	var parts []string
	if len(reasons) > 0 {
		parts = append(parts, "Needs you: "+strings.Join(reasons, "; "))
	}
	if note != "" {
		parts = append(parts, note)
	}
	return strings.Join(parts, "\n\n")
}

func patchText(diff []skills.FileDiff) string {
	var b strings.Builder
	for _, f := range diff {
		b.WriteString(f.Patch)
	}
	return b.String()
}

// asking names who asks: the agent of the chat the call came from, else the caller's own label.
func asking(ctx context.Context, label string) string {
	if r, ok := chatref.From(ctx); ok && r.Agent != "" {
		return r.Agent
	}
	return label
}

// subject names what a change is of: one skill, several, or the workspace's other files.
func subject(a skills.SkillApply) string {
	switch {
	case a.Slug != "":
		return "the skill " + a.Slug
	case len(a.Modules) == 1:
		return "the skill " + a.Modules[0]
	case len(a.Modules) > 3:
		return fmt.Sprintf("%d skills", len(a.Modules))
	case len(a.Modules) > 1:
		return "the skills " + strings.Join(a.Modules, ", ")
	}
	return "the workspace"
}

// sender is who an actor's cards come from: muting an agent mutes it in every chat.
func sender(actor string) string {
	if who, chat, ok := strings.Cut(actor, "-chat-"); ok && ids.Valid(chat, "") {
		return who
	}
	return actor
}

func (n skillNotices) SelfApplied(ctx context.Context, a skills.SkillApply, diff []skills.FileDiff) {
	if n.audit != nil {
		_ = n.audit.Record(ctx, "agent:"+a.Actor, "skills-self-apply", cmp.Or(a.Slug, strings.Join(a.Modules, ":"), "workspace"), http.StatusOK)
	}
	who := asking(ctx, a.Caller)
	_, _ = n.in.Ask(ctx, inbox.QuestionRequest{
		Asker: skillsAsker, Ref: a.ID, Sender: who, SenderKey: "agent:" + sender(a.Actor),
		Title: who + " changed " + subject(a), Body: noteText(a.Note, nil), Details: patchText(diff),
		Options: []string{answerKeep, answerRevert}, TTL: cardTTL, Skill: a.Slug,
	})
}

func (n skillNotices) Proposed(ctx context.Context, a skills.SkillApply, diff []skills.FileDiff) {
	who := asking(ctx, a.Caller)
	body, take := noteText(a.Note, a.Reasons), answerReview
	if slices.ContainsFunc(a.Paths, workspace.Steers) {
		body, take = steersText+"\n\n"+body, answerAccept
		diff = slices.Clone(diff)
		slices.SortStableFunc(diff, func(x, y skills.FileDiff) int { return cmp.Compare(steersLast(x), steersLast(y)) })
	}
	_, _ = n.in.Ask(ctx, inbox.QuestionRequest{
		Asker: skillsAsker, Ref: a.ID, Sender: who, SenderKey: "agent:" + sender(a.Actor),
		Title: who + " proposes a change to " + subject(a), Body: body, Details: patchText(diff),
		Options: []string{take, answerDrop}, TTL: cardTTL, Skill: a.Slug,
	})
}

const steersText = "Accepting puts the new instructions or package.json in force at once. Functions still wait for your review."

func steersLast(f skills.FileDiff) int {
	if workspace.Steers(f.Path) {
		return 0
	}
	return 1
}

func resolveSkillCard(ctx context.Context, sk *skills.Service, r inbox.Resolution) error {
	if r.Decision != inbox.Answered {
		return nil
	}
	var err error
	switch r.Answer {
	case answerRevert:
		_, err = sk.Revert(ctx, r.Ref)
	case answerReview, answerAccept:
		_, err = sk.TakeDraft(ctx, r.Ref)
	case answerDrop:
		err = sk.DiscardProposal(ctx, r.Ref)
	}
	return err
}

type ownerAsk struct{ in *inbox.Service }

func askerKey(c toolbox.Caller) string { return c.Kind + ":" + c.ID }

// askRef ties a question to the caller and, inside an agent chat, to that chat, so another chat cannot read its answer.
func askRef(ctx context.Context, c toolbox.Caller) string {
	if chat := chatref.Chat(ctx); chat != "" {
		return askerKey(c) + "@" + chat
	}
	return askerKey(c)
}

func (o ownerAsk) Ask(ctx context.Context, c toolbox.Caller, question string, options []string) (string, error) {
	if o.in == nil {
		return "", errors.New("toolbox: the Inbox is not available")
	}
	return o.in.Ask(ctx, inbox.QuestionRequest{
		Asker: toolboxAsker, Ref: askRef(ctx, c), Sender: asking(ctx, c.Label), SenderKey: "agent:" + askerKey(c),
		Title: question, Options: options, AllowText: len(options) == 0, TTL: time.Hour,
	})
}

func (o ownerAsk) Answer(ctx context.Context, c toolbox.Caller, id string) (string, string, error) {
	if o.in == nil {
		return "", "", toolbox.ErrQuestion
	}
	status, answer, err := o.in.Question(ctx, id, toolboxAsker, askRef(ctx, c))
	if errors.Is(err, inbox.ErrNotFound) {
		return "", "", toolbox.ErrQuestion
	}
	return status, answer, err
}
