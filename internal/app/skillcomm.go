package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/telephony"
)

func (a *App) skillMail() skills.Mail {
	if a.Surfaces.Mail == nil {
		return nil
	}
	return skillMail{m: a.Surfaces.Mail}
}

func (a *App) skillSMS() skills.SMS {
	if a.Surfaces.Numbers == nil {
		return nil
	}
	return skillSMS{n: a.Surfaces.Numbers}
}

func asPrincipal(ctx context.Context, c skills.CommCaller) context.Context {
	if c.Owner {
		return api.WithPrincipal(ctx, auth.Principal{Kind: "owner"})
	}
	return api.WithPrincipal(ctx, auth.Principal{Kind: "skill", TokenID: c.ID})
}

func mailErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, mail.ErrForbidden):
		return skills.ErrCommDenied
	case errors.Is(err, mail.ErrNotFound):
		return skills.ErrCommNotFound
	case errors.Is(err, mail.ErrInvalid), errors.Is(err, mail.ErrNoSMTP):
		return skills.ErrCommInvalid
	case errors.Is(err, mail.ErrFull), errors.Is(err, inbox.ErrFull):
		return skills.ErrCommLimit
	case errors.Is(err, mail.ErrUnsure):
		return skills.ErrCommUnsure
	case errors.Is(err, mail.ErrSend):
		return skills.ErrCommFailed
	}
	return err
}

func smsErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, numbers.ErrForbidden):
		return skills.ErrCommDenied
	case errors.Is(err, numbers.ErrNotFound):
		return skills.ErrCommNotFound
	case errors.Is(err, numbers.ErrInvalid), errors.Is(err, numbers.ErrNoSMS):
		return skills.ErrCommInvalid
	case errors.Is(err, numbers.ErrPaused), errors.Is(err, numbers.ErrPriceUnknown), errors.Is(err, numbers.ErrTooMany):
		return skills.ErrCommLimit
	case errors.Is(err, numbers.ErrUnsure), errors.Is(err, numbers.ErrPartial):
		return skills.ErrCommUnsure
	case errors.Is(err, numbers.ErrSend):
		return skills.ErrCommFailed
	}
	return err
}

// sending marks a message of a run that was agreed to as a whole.
func sending(ctx context.Context) context.Context {
	if skills.Agreed(ctx) {
		return asks.Granted(ctx)
	}
	return ctx
}

type skillMail struct{ m *mail.Service }

func address(a mail.MailAddress) string {
	if a.Name == "" {
		return a.Address
	}
	return a.Name + " <" + a.Address + ">"
}

func (s skillMail) Search(ctx context.Context, c skills.CommCaller, q skills.MailQuery) ([]skills.MailSummary, error) {
	folder := cmp.Or(q.Folder, "inbox")
	if folder == "all" {
		folder = ""
	}
	l, err := s.m.MessagesAs(asPrincipal(ctx, c), mail.MailFilter{Folder: folder, Q: q.Query, Limit: q.Limit})
	if err != nil {
		return nil, mailErr(err)
	}
	out := make([]skills.MailSummary, 0, len(l.Items))
	for _, m := range l.Items {
		out = append(out, skills.MailSummary{ID: m.ID, From: address(m.From), Subject: m.Subject, Date: m.At, Snippet: m.Preview, Unread: m.Unread})
	}
	return out, nil
}

func (s skillMail) Read(ctx context.Context, c skills.CommCaller, id string) (skills.MailBody, error) {
	m, err := s.m.MessageAs(asPrincipal(ctx, c), id)
	if err != nil {
		return skills.MailBody{}, mailErr(err)
	}
	to := make([]string, 0, len(m.To))
	for _, a := range m.To {
		to = append(to, address(a))
	}
	return skills.MailBody{ID: m.ID, From: address(m.From), To: to, Subject: m.Subject, Date: m.At, Text: m.Body, Unread: m.Unread}, nil
}

func (s skillMail) account(ctx context.Context, from string) (string, error) {
	accounts, err := s.m.SendersAs(ctx)
	if err != nil {
		return "", mailErr(err)
	}
	for _, acc := range accounts {
		if from == "" || strings.EqualFold(acc.Address, from) || slices.ContainsFunc(acc.SendAs, func(x string) bool { return strings.EqualFold(x, from) }) {
			return acc.ID, nil
		}
	}
	return "", skills.ErrCommInvalid
}

func (s skillMail) send(ctx context.Context, c skills.CommCaller, in mail.MailSendInput) (skills.SendResult, error) {
	if c.Owner {
		m, err := s.m.Send(ctx, in)
		if err != nil {
			return skills.SendResult{}, mailErr(err)
		}
		return skills.SendResult{Status: skills.SendSent, ID: m.ID}, nil
	}
	r, err := s.m.RequestSend(sending(ctx), in)
	if err != nil {
		return skills.SendResult{}, mailErr(err)
	}
	switch r.Status {
	case mail.OutboxPending:
		return skills.SendResult{Status: skills.SendPending, ID: r.ID, Note: r.Note}, nil
	case mail.OutboxSent:
		return skills.SendResult{Status: skills.SendSent, ID: r.Message}, nil
	}
	return skills.SendResult{}, skills.ErrCommFailed
}

func (s skillMail) Send(ctx context.Context, c skills.CommCaller, d skills.MailDraft) (skills.SendResult, error) {
	ctx = asPrincipal(ctx, c)
	acc, err := s.account(ctx, d.From)
	if err != nil {
		return skills.SendResult{}, err
	}
	return s.send(ctx, c, mail.MailSendInput{Account: acc, To: d.To, Subject: d.Subject, Body: d.Text, From: d.From})
}

func (s skillMail) Reply(ctx context.Context, c skills.CommCaller, id, text string) (skills.SendResult, error) {
	ctx = asPrincipal(ctx, c)
	orig, err := s.m.MessageAs(ctx, id)
	if err != nil {
		return skills.SendResult{}, mailErr(err)
	}
	subject := orig.Subject
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = "Re: " + subject
	}
	to := cmp.Or(orig.ReplyTo, orig.From.Address)
	return s.send(ctx, c, mail.MailSendInput{Account: orig.Account, To: []string{to}, Subject: subject, Body: text, ReplyTo: orig.ID})
}

type skillSMS struct{ n *numbers.Service }

func viewer(c skills.CommCaller) numbers.Viewer {
	return numbers.Viewer{Owner: c.Owner, TokenID: c.ID}
}

func (s skillSMS) List(ctx context.Context, c skills.CommCaller, number string, limit int) ([]skills.SMSMessage, error) {
	v := viewer(c)
	want := telephony.Normalize(number)
	if number != "" && want == "" {
		return nil, skills.ErrCommInvalid
	}
	ov, err := s.n.Overview(ctx)
	if err != nil {
		return nil, smsErr(err)
	}
	lines := map[string]string{}
	for _, l := range ov.Lines {
		lines[l.ID] = l.Number
	}
	threads, err := s.n.Threads(ctx, v, "", "", skills.MaxCommList)
	if err != nil {
		return nil, smsErr(err)
	}
	out := []skills.SMSMessage{}
	seen := 0
	for _, t := range threads.Items {
		own := lines[t.Line]
		if want != "" && t.Peer != want && telephony.Normalize(own) != want {
			continue
		}
		if seen == limit {
			break
		}
		seen++
		d, err := s.n.Thread(ctx, v, t.ID)
		if errors.Is(err, numbers.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, smsErr(err)
		}
		for _, m := range d.Messages {
			if c.Outside && m.Code != "" {
				continue
			}
			from, to := t.Peer, own
			if m.Direction == "out" {
				from, to = own, t.Peer
			}
			out = append(out, skills.SMSMessage{ID: m.ID, Line: t.Line, From: from, To: to, Direction: m.Direction, Text: m.Text, Code: m.Code, Date: m.At})
		}
	}
	slices.SortStableFunc(out, func(x, y skills.SMSMessage) int {
		return cmp.Or(cmp.Compare(y.Date, x.Date), strings.Compare(y.ID, x.ID))
	})
	return out[:min(len(out), limit)], nil
}

func pickLine(ov numbers.NumbersOverview, from string) (string, error) {
	usable := func(l numbers.NumbersLine) bool { return l.Enabled && l.SMS }
	if from != "" {
		want := telephony.Normalize(from)
		for _, l := range ov.Lines {
			if want != "" && telephony.Normalize(l.Number) == want && usable(l) {
				return l.ID, nil
			}
		}
		return "", skills.ErrCommInvalid
	}
	if i := slices.IndexFunc(ov.Lines, func(l numbers.NumbersLine) bool { return l.ID == ov.SignupLine && usable(l) }); ov.SignupLine != "" && i >= 0 {
		return ov.Lines[i].ID, nil
	}
	if i := slices.IndexFunc(ov.Lines, usable); i >= 0 {
		return ov.Lines[i].ID, nil
	}
	return "", skills.ErrCommUnavailable
}

func (s skillSMS) Send(ctx context.Context, c skills.CommCaller, from, to, text string) (skills.SendResult, error) {
	ov, err := s.n.Overview(ctx)
	if err != nil {
		return skills.SendResult{}, smsErr(err)
	}
	line, err := pickLine(ov, from)
	if err != nil {
		return skills.SendResult{}, err
	}
	r, err := s.n.Send(sending(ctx), viewer(c), numbers.SmsSendInput{Line: line, To: to, Text: text})
	if err != nil {
		return skills.SendResult{}, smsErr(err)
	}
	switch r.Status {
	case numbers.StatusPending:
		return skills.SendResult{Status: skills.SendPending, ID: r.Approval, Note: r.Note}, nil
	case numbers.StatusSent:
		id := ""
		if r.Thread != nil && len(r.Thread.Messages) > 0 {
			id = r.Thread.Messages[len(r.Thread.Messages)-1].ID
		}
		return skills.SendResult{Status: skills.SendSent, ID: id}, nil
	}
	return skills.SendResult{}, skills.ErrCommFailed
}
