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
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	skillsAsker  = "skills"
	cardTTL      = 7 * 24 * time.Hour
	answerKeep   = "Keep"
	answerRevert = "Revert"
	answerReview = "Send to review"
	answerAccept = "Accept"
	answerDrop   = "Discard"
	needsYou     = "Needs you: "
)

type skillNotices struct {
	in    *inbox.Service
	audit *audit.Log
	loc   func(ctx context.Context) *time.Location
}

func noteText(lead, note string, reasons []string) string {
	var parts []string
	if len(reasons) > 0 {
		parts = append(parts, lead+strings.Join(reasons, "; "))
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
		by := "agent:" + a.Actor
		if a.Actor == skills.ActorOf(skills.Caller{Kind: "owner"}) {
			by = a.Actor
		}
		_ = n.audit.Record(ctx, by, "skills-self-apply", cmp.Or(a.Slug, strings.Join(a.Modules, ":"), "workspace"), http.StatusOK)
	}
	who, lead := asking(ctx, a.Caller), "Applied, but check this: "
	if a.Actor == skills.ActorOf(skills.Caller{Kind: "owner"}) {
		lead = needsYou
	}
	title, body := who+" changed "+subject(a), noteText(lead, a.Note, a.Reasons)
	if len(a.Offline) > 0 {
		title, body = who+" took "+skills.PublicPages(a.Offline)+" offline", strings.TrimSpace(wentText+"\n\n"+body)
	}
	options := []string{answerKeep, answerRevert}
	if a.Adds {
		options = []string{answerKeep}
	}
	_, _ = n.in.Ask(ctx, inbox.QuestionRequest{
		Asker: skillsAsker, Ref: a.ID, Sender: who, SenderKey: "agent:" + sender(a.Actor),
		Title: title, Body: body, Details: patchText(diff),
		Options: options, TTL: cardTTL, Skill: a.Slug, Facts: factsOfChange(a, ""),
	})
}

func inboxRights(in []skills.SkillRight) []inbox.InboxRight {
	out := make([]inbox.InboxRight, 0, len(in))
	for _, r := range in {
		out = append(out, inbox.InboxRight(r))
	}
	return out
}

func factsOfChange(a skills.SkillApply, effect string) inbox.Facts {
	f := inbox.Facts{Effect: effect, Added: inboxRights(a.Added), Kept: inboxRights(a.Kept)}
	if effect != "" && len(a.Offline) > 0 {
		f.Warning = inbox.WarnOffline
	} else if effect != "" && slices.ContainsFunc(a.Paths, workspace.Steers) {
		f.Warning = inbox.WarnInstructions
	}
	return f
}

// Settled closes the card of a change that was settled without it.
func (n skillNotices) Settled(ctx context.Context, id, status string) {
	switch status {
	case skills.ApplyTaken:
		n.in.Settle(ctx, skillsAsker, id, inbox.StatusAnswered, answerAccept, answerReview)
	case skills.ApplyDiscarded:
		n.in.Settle(ctx, skillsAsker, id, inbox.StatusAnswered, answerDrop)
	case skills.ApplyReverted:
		n.in.Settle(ctx, skillsAsker, id, inbox.StatusAnswered, answerRevert)
	case skills.ApplyGone:
		n.in.TakeBackAll(ctx, skillsAsker, id, "The skill was deleted.")
	default:
		n.in.TakeBackAll(ctx, skillsAsker, id, "A newer change took the place of this one.")
	}
}

func (n skillNotices) Proposed(ctx context.Context, a skills.SkillApply, diff []skills.FileDiff) {
	who := asking(ctx, a.Caller)
	body, take := noteText(needsYou, a.Note, a.Reasons), answerReview
	if slices.ContainsFunc(a.Paths, workspace.Steers) {
		body, take = steersText+"\n\n"+body, answerAccept
		diff = slices.Clone(diff)
		slices.SortStableFunc(diff, func(x, y skills.FileDiff) int { return cmp.Compare(steersLast(x), steersLast(y)) })
	}
	title, effect := who+" proposes a change to "+subject(a), "The new code is put in place. Its functions wait for your review."
	if take == answerAccept {
		effect = "The new instructions or package.json are in force at once. Functions still wait for your review."
	}
	if len(a.Offline) > 0 {
		title, body, take = who+" wants to take "+skills.PublicPages(a.Offline)+" offline", offlineText+"\n\n"+body, answerAccept
		effect = "The page goes offline and its links stop working for good."
	}
	if a.Published > 0 {
		body = "Published on " + n.day(ctx, a.Published) + ", after this change was first put to you.\n\n" + body
	}
	if a.Replaces != "" {
		_ = n.in.Drop(ctx, skillsAsker, a.Replaces)
	}
	_, _ = n.in.Ask(ctx, inbox.QuestionRequest{
		Asker: skillsAsker, Ref: a.ID, Sender: who, SenderKey: "agent:" + sender(a.Actor),
		Title: title, Body: body, Details: patchText(diff),
		Options: []string{take, answerDrop}, TTL: cardTTL, Skill: a.Slug, Facts: factsOfChange(a, effect),
	})
}

func (n skillNotices) day(ctx context.Context, at int64) string {
	loc := time.UTC
	if n.loc != nil {
		loc = n.loc(ctx)
	}
	return time.Unix(at, 0).In(loc).Format("2 January 2006, 15:04")
}

func (n skillNotices) Refused(ctx context.Context, a skills.SkillApply) {
	_ = n.in.Drop(ctx, skillsAsker, a.Replaces)
	_, _ = n.in.Post(ctx, inbox.Message{
		Kind: inbox.KindInfo, Sender: "Popcan", Title: "A change of " + a.Caller + " was not put in place",
		Body: "It would take " + skills.PublicPages(a.Offline) + " offline, published on " + n.day(ctx, a.Published) + " after the change was proposed, and you do not let agents delete. To take a page offline yourself, open Pages.",
	})
}

func (n skillNotices) RevertAsks(ctx context.Context, a skills.SkillApply, diff []skills.FileDiff) error {
	_ = n.in.Drop(ctx, skillsAsker, a.ID)
	_, err := n.in.Ask(ctx, inbox.QuestionRequest{
		Asker: skillsAsker, Ref: a.ID, Sender: a.Caller, SenderKey: "agent:" + sender(a.Actor),
		Title: "Taking back the change of " + a.Caller + " takes " + skills.PublicPages(a.Offline) + " offline",
		Body:  "Published on " + n.day(ctx, a.Published) + ", after this change. " + backText, Details: patchText(diff),
		Options: []string{answerKeep, answerRevert}, TTL: cardTTL, Skill: a.Slug,
		Facts: factsOfChange(a, "The change is taken back, the page goes offline and its links stop working for good."),
	})
	return err
}

const (
	backText    = "Visitors can open it now. Reverting ends all its links at once, and they do not come back with the file."
	offlineText = "Visitors can open this now. Accepting ends all its links at once, and they do not come back with the file."
	wentText    = "It was public. Its links no longer work, and if you take this back the page is private until you publish it again."
)

const steersText = "Accepting puts the new instructions or package.json in force at once. Functions still wait for your review."

func steersLast(f skills.FileDiff) int {
	if workspace.Steers(f.Path) {
		return 0
	}
	return 1
}

func resolveSkillCard(ctx context.Context, sk *skills.Service, r inbox.Resolution) error {
	var err error
	switch {
	case r.Decision == inbox.Expired:
		if err := sk.Lapse(ctx, r.Ref); err != nil && !errors.Is(err, skills.ErrChanged) && !errors.Is(err, skills.ErrNotFound) {
			return err
		}
		return nil
	case r.Decision == inbox.Deny:
		if err = sk.DiscardProposal(ctx, r.Ref); errors.Is(err, skills.ErrChanged) || errors.Is(err, skills.ErrNotFound) {
			return nil
		}
	case r.Decision != inbox.Answered:
		return nil
	case r.Answer == answerRevert:
		_, err = sk.Revert(ctx, r.Ref)
	case r.Answer == answerReview, r.Answer == answerAccept:
		_, err = sk.TakeDraft(ctx, r.Ref)
	case r.Answer == answerDrop:
		err = sk.DiscardProposal(ctx, r.Ref)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, skills.ErrPublished):
		return &inbox.NothingError{Why: "A page was published after this was put to you. A new request says what would go offline."}
	case errors.Is(err, skills.ErrChanged), errors.Is(err, skills.ErrNotFound), errors.Is(err, skills.ErrStale):
		return &inbox.NothingError{Why: "The change was settled, replaced or changed before you answered."}
	}
	return &inbox.NothingError{Why: "Popcan could not do it now, and the change is as it was. Open the skill to decide again."}
}
