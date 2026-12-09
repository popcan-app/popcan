package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const (
	skillsAsker  = "skills"
	toolboxAsker = "toolbox"
	cardTTL      = 24 * time.Hour
	answerKeep   = "Keep"
	answerRevert = "Revert"
	answerReview = "Send to review"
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

func (n skillNotices) SelfApplied(ctx context.Context, a skills.SkillApply, diff []skills.FileDiff) {
	if n.audit != nil {
		_ = n.audit.Record(ctx, "agent:"+a.Actor, "skills-self-apply", a.Slug, http.StatusOK)
	}
	_, _ = n.in.Ask(ctx, inbox.QuestionRequest{
		Asker: skillsAsker, Ref: a.ID, Sender: a.Caller, SenderKey: "agent:" + a.Actor,
		Title: a.Caller + " changed the skill " + a.Slug, Body: noteText(a.Note, nil), Details: patchText(diff),
		Options: []string{answerKeep, answerRevert}, TTL: cardTTL,
	})
}

func (n skillNotices) Proposed(ctx context.Context, a skills.SkillApply, diff []skills.FileDiff) {
	_, _ = n.in.Ask(ctx, inbox.QuestionRequest{
		Asker: skillsAsker, Ref: a.ID, Sender: a.Caller, SenderKey: "agent:" + a.Actor,
		Title: a.Caller + " proposes a change to the skill " + a.Slug, Body: noteText(a.Note, a.Reasons), Details: patchText(diff),
		Options: []string{answerReview, answerDrop}, TTL: cardTTL,
	})
}

func resolveSkillCard(ctx context.Context, sk *skills.Service, r inbox.Resolution) error {
	if r.Decision != inbox.Answered {
		return nil
	}
	var err error
	switch r.Answer {
	case answerRevert:
		_, err = sk.Revert(ctx, r.Ref)
	case answerReview:
		_, err = sk.TakeDraft(ctx, r.Ref)
	case answerDrop:
		err = sk.DiscardProposal(ctx, r.Ref)
	}
	return err
}

type ownerAsk struct{ in *inbox.Service }

func askRef(c toolbox.Caller) string { return c.Kind + ":" + c.ID }

func (o ownerAsk) Ask(ctx context.Context, c toolbox.Caller, question string, options []string) (string, error) {
	if o.in == nil {
		return "", errors.New("toolbox: the Inbox is not available")
	}
	return o.in.Ask(ctx, inbox.QuestionRequest{
		Asker: toolboxAsker, Ref: askRef(c), Sender: c.Label, SenderKey: "agent:" + askRef(c),
		Title: question, Options: options, AllowText: len(options) == 0, TTL: time.Hour,
	})
}

func (o ownerAsk) Answer(ctx context.Context, c toolbox.Caller, id string) (string, string, error) {
	if o.in == nil {
		return "", "", toolbox.ErrQuestion
	}
	status, answer, err := o.in.Question(ctx, id, toolboxAsker, askRef(c))
	if errors.Is(err, inbox.ErrNotFound) {
		return "", "", toolbox.ErrQuestion
	}
	return status, answer, err
}
