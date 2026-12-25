package inbox

import (
	"context"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// The details of a request to send a mail begin with its sender and recipients.
	mailAsker = "mail"
	mailFrom  = "From: "
	mailTo    = "\nTo: "

	// Those of a request to send an SMS begin with its line.
	smsAsker = "numbers"
	smsFrom  = "From "

	sendsMail = "Send a mail"
	sendsSMS  = "Send an SMS"

	forgotSMS  = "\nIts text was deleted with the conversation."
	forgotLine = "\nIts text was deleted with the line."
	forgotMail = "\nIts text was deleted with the mailbox."
)

// ForgetConversation clears the text of the SMS to peer in the settled requests about the line with this number. Who
// asked, what was answered and when stays.
func ForgetConversation(ctx context.Context, q *db.Queries, number, peer string) error {
	return forgetSMS(ctx, q, number, peer, forgotSMS)
}

// ForgetLine does the same for everybody the line wrote to, and ends the requests that still wait to send from it.
func ForgetLine(ctx context.Context, q *db.Queries, number string, now time.Time) error {
	if err := q.InboxLineGone(ctx, db.InboxLineGoneParams{
		AnsweredIn: InChange, Now: now.Unix(), Result: gone("The line was deleted, so nothing was sent.", now), Title: sendlimits.SMSTitle(""), Line: ownLine(number),
	}); err != nil {
		return err
	}
	return forgetSMS(ctx, q, number, "", forgotLine)
}

// ForgetMailbox clears subject and text of the mails from address, and ends the requests that still wait to send one.
func ForgetMailbox(ctx context.Context, q *db.Queries, address string, now time.Time) error {
	from := mailFrom + address + "\n"
	if err := q.InboxMailboxGone(ctx, db.InboxMailboxGoneParams{
		AnsweredIn: InChange, Now: now.Unix(), Result: gone("The mailbox was removed, so nothing was sent.", now), Sender: from,
	}); err != nil {
		return err
	}
	return q.InboxForgetMail(ctx, db.InboxForgetMailParams{Note: forgotMail, Sender: from})
}

func forgetSMS(ctx context.Context, q *db.Queries, number, peer, note string) error {
	anyone := int64(0)
	if peer == "" {
		anyone = 1
	}
	title := sendlimits.SMSTitle(peer)
	if err := q.InboxForgetSMS(ctx, db.InboxForgetSMSParams{Note: note, Title: title, Anyone: anyone, Line: ownLine(number)}); err != nil {
		return err
	}
	return q.AskForget(ctx, db.AskForgetParams{Title: title, Anyone: anyone})
}

func sending(r db.InboxItem) string {
	by := func(asker string) bool { return r.Asker == asker || r.Asker == "asks" }
	switch {
	case Kind(r.Kind) != KindApproval:
	case r.Asker == mailAsker, by(mailAsker) && strings.HasPrefix(r.Details, mailFrom) && strings.Contains(r.Details, mailTo):
		return sendsMail
	case by(smsAsker) && strings.HasPrefix(r.Title, sendlimits.SMSTitle("")) && strings.HasPrefix(r.Details, smsFrom):
		return sendsSMS
	}
	return ""
}

func ownLine(number string) string { return " (" + number + ")" }

func gone(why string, now time.Time) string {
	return jsonOf(InboxResult{State: ResultNothing, At: now.Unix(), Reason: why})
}
