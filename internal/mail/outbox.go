package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxPendingSends = 50
	outboxPrefix    = "mo_"
	OutboxPending   = "pending"
	OutboxSent      = "sent"
	OutboxDenied    = "denied"
	OutboxFailed    = "failed"
	// OutboxUnsure means that the server did not confirm the message, which may have left.
	OutboxUnsure  = "unsure"
	ApprovalAsker = "mail"
)

type MailAgentSend struct {
	ID       string `json:"id"`
	Status   string `json:"status" enum:"pending,sent,denied,failed,unsure" doc:"unsure: the mail server did not confirm it, so it may have been sent; do not send it again by yourself"`
	Approval string `json:"approval,omitempty"`
	Note     string `json:"note,omitempty" doc:"Why the message waits for the owner, when a sending limit stopped it"`
}

func toAgentSend(r db.MailOutbox) MailAgentSend {
	return MailAgentSend{ID: r.ID, Status: r.Status, Approval: r.Approval}
}

func (s *Service) tokenName(ctx context.Context, token string) string {
	name, err := s.st.Q.MailTokenName(ctx, token)
	if err != nil || name == "" {
		name = "API token"
	}
	return textcap.Line(name, 100)
}

func (s *Service) RequestSend(ctx context.Context, in MailSendInput) (MailAgentSend, error) {
	return s.RequestSendAs(ctx, "", in)
}

// RequestSendAs names who sends to the owner, for a caller without a token of its own.
func (s *Service) RequestSendAs(ctx context.Context, sender string, in MailSendInput) (MailAgentSend, error) {
	if s.neverSends(ctx) || s.approve == nil {
		return MailAgentSend{}, ErrForbidden
	}
	v := s.viewFor(ctx)
	if !v.sees(in.Account) {
		return MailAgentSend{}, ErrForbidden
	}
	var orig MailMessage
	if in.ReplyTo != "" {
		m, err := s.MessageFor(ctx, in.ReplyTo, v)
		if err != nil {
			return MailAgentSend{}, err
		}
		if m.Account != in.Account {
			return MailAgentSend{}, ErrInvalid
		}
		orig = m
	}
	r, err := s.st.Q.MailAccountGet(ctx, in.Account)
	if errors.Is(err, sql.ErrNoRows) {
		return MailAgentSend{}, ErrNotFound
	}
	if err != nil {
		return MailAgentSend{}, err
	}
	acc := toAccount(r)
	if !acc.CanSend || !acc.Enabled {
		return MailAgentSend{}, ErrNoSMTP
	}
	from, err := fromAddress(acc, in.From)
	if err != nil {
		return MailAgentSend{}, err
	}
	to, cc, err := everybody(in)
	if err != nil {
		return MailAgentSend{}, err
	}
	draft := MailSendInput{
		Account: in.Account, To: in.To, Cc: in.Cc, Subject: textcap.Line(in.Subject, 1000), Body: textcap.Clean(in.Body, maxBody),
		ReplyTo: in.ReplyTo, From: from,
	}
	if draft.Body == "" && draft.Subject == "" {
		return MailAgentSend{}, ErrInvalid
	}
	if n, _ := s.st.Q.MailOutboxPending(ctx); n >= MaxPendingSends {
		return MailAgentSend{}, ErrFull
	}
	agent, token := isAgent(ctx)
	if sender == "" {
		sender = "Owner"
		if agent {
			sender = s.tokenName(ctx, token)
		}
	}
	rcpt := make([]string, 0, len(to)+len(cc))
	for _, a := range append(append(to[:0:0], to...), cc...) {
		rcpt = append(rcpt, a.Address)
	}
	title := "Send mail to " + strings.Join(rcpt, ", ")
	if orig.ID != "" {
		title = "Reply to " + strings.Join(rcpt, ", ")
	}
	now := s.now().Unix()
	id := ids.New(outboxPrefix)
	req := Approval{
		Ref: id, Sender: sender, Title: title,
		Body:    "An agent wants to send a message from " + acc.Name + " (" + strconv.Itoa(len(rcpt)) + " recipients). It is sent only if you allow it.",
		Details: shown("From: " + from + "\nTo: " + strings.Join(rcpt, ", ") + "\nSubject: " + draft.Subject + "\n\n" + draft.Body),
	}
	msg := sendlimits.Message{Channel: sendlimits.Mail, Count: len(rcpt), Sender: sender, Key: jsonOf(draft), Title: req.Title, Body: req.Body, Details: req.Details, To: rcpt}
	pass, err := s.gate.Pass(ctx, msg)
	if err != nil {
		return MailAgentSend{}, err
	}
	req.Effect, req.To = msg.Effect(), strings.Join(rcpt, ", ")
	req.Limit, req.Task, req.Grant = pass.Stop, pass.Task, pass.Grant
	alone := !pass.Waits()
	if err := s.st.Q.MailOutboxInsert(ctx, db.MailOutboxInsertParams{ID: id, AccountID: in.Account, Draft: jsonOf(draft), TokenID: token, CreatedAt: now, UpdatedAt: now}); err != nil {
		if alone {
			s.gate.Done(ctx, msg, pass, false)
		}
		return MailAgentSend{}, err
	}
	if alone {
		if pass.Item != "" {
			_ = s.st.Q.MailOutboxSetApproval(ctx, db.MailOutboxSetApprovalParams{Approval: pass.Item, ID: id})
		}
		left, err := s.sendOut(ctx, id)
		msg.Mail = id
		if err != nil {
			msg.Failure = FailReason(err)
		}
		s.gate.Done(context.WithoutCancel(ctx), msg, pass, left)
		if err != nil {
			return MailAgentSend{}, err
		}
		return s.AgentSend(ctx, id)
	}
	ticket, err := s.approve(ctx, req)
	if err != nil {
		_, _ = s.st.Q.MailOutboxFinish(ctx, db.MailOutboxFinishParams{Status: OutboxFailed, UpdatedAt: now, ID: id})
		return MailAgentSend{}, err
	}
	_ = s.st.Q.MailOutboxSetApproval(ctx, db.MailOutboxSetApprovalParams{Approval: ticket, ID: id})
	s.log.Info("mail send requested", "outbox", id, "account", in.Account, "recipients", len(rcpt), "limit", pass.Stop != nil)
	out, err := s.AgentSend(ctx, id)
	if pass.Stop != nil {
		out.Note = pass.Stop.Note()
	}
	return out, err
}

// shown cuts what the owner reads before they allow a message, and says so.
func shown(text string) string {
	n := utf8.RuneCountInString(text)
	if n <= inbox.MaxDetails {
		return text
	}
	return textcap.Clean(text, inbox.MaxDetails-100) + "\n\n[Cut here. The whole text has " + strconv.Itoa(n) + " characters.]"
}

func (s *Service) AgentSend(ctx context.Context, id string) (MailAgentSend, error) {
	r, err := s.st.Q.MailOutboxGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return MailAgentSend{}, ErrNotFound
	}
	if err != nil {
		return MailAgentSend{}, err
	}
	if agent, token := isAgent(ctx); agent && token != r.TokenID {
		return MailAgentSend{}, ErrNotFound
	}
	return toAgentSend(r), nil
}

// Resolved follows the owner's answer. What they allow counts towards no limit.
func (s *Service) Resolved(ctx context.Context, id string, allowed bool) error {
	if !allowed {
		_, err := s.st.Q.MailOutboxFinish(ctx, db.MailOutboxFinishParams{Status: OutboxDenied, UpdatedAt: s.now().Unix(), ID: id})
		s.log.Info("mail send denied", "outbox", id)
		return err
	}
	_, err := s.sendOut(ctx, id)
	return err
}

// Untold is an allowed mail whose request does not say what became of it, because the server stopped.
type Untold struct {
	ID   string
	Item string
	Err  error
}

// Untold is asked at the start, before anything can send. A mail that had not left by then does not leave any more.
func (s *Service) Untold(ctx context.Context) ([]Untold, error) {
	rows, err := s.st.Q.MailOutboxUntold(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Untold, 0, len(rows))
	for _, r := range rows {
		u := Untold{ID: r.ID, Item: r.Item}
		switch r.Status {
		case OutboxSent:
		case OutboxUnsure:
			u.Err = ErrUnsure
		case OutboxPending:
			u.Err = ErrStopped
			if _, err := s.st.Q.MailOutboxFinish(ctx, db.MailOutboxFinishParams{Status: OutboxFailed, UpdatedAt: s.now().Unix(), ID: r.ID}); err != nil {
				return out, err
			}
		default:
			u.Err = ErrSend
		}
		out = append(out, u)
	}
	return out, nil
}

// FailReason says why a mail the owner allowed did not leave, for them to read.
func FailReason(err error) string {
	switch {
	case errors.Is(err, ErrUnsure):
		return "The mail server did not confirm it, so it may have been sent."
	case errors.Is(err, ErrStopped):
		return "Popcan stopped before it was sent."
	}
	return "The mail server did not take the message."
}

// sendOut sends a waiting message once. left is false when it certainly never went out.
func (s *Service) sendOut(ctx context.Context, id string) (left bool, err error) {
	kept := context.WithoutCancel(ctx)
	r, err := s.st.Q.MailOutboxGet(kept, id)
	if err != nil || r.Status != OutboxPending {
		return false, err
	}
	now := s.now().Unix()
	var draft MailSendInput
	if err := json.Unmarshal([]byte(r.Draft), &draft); err != nil {
		_, _ = s.st.Q.MailOutboxFinish(kept, db.MailOutboxFinishParams{Status: OutboxFailed, UpdatedAt: now, ID: id})
		return false, err
	}
	// Until the server answered nobody knows, and Popcan may stop before that.
	n, err := s.st.Q.MailOutboxFinish(kept, db.MailOutboxFinishParams{Status: OutboxUnsure, UpdatedAt: now, ID: id})
	if err != nil || n == 0 {
		return false, err
	}
	_, left, err = s.send(ctx, draft)
	status := OutboxSent
	switch {
	case err != nil && left:
		status = OutboxUnsure
	case err != nil:
		status = OutboxFailed
	}
	if serr := s.st.Q.MailOutboxSetStatus(kept, db.MailOutboxSetStatusParams{Status: status, ID: id}); serr != nil {
		s.log.Warn("what became of a mail not kept", "outbox", id)
	}
	if err != nil {
		s.log.Warn("agent mail not sent", "outbox", id, "unsure", left)
		if left {
			return true, ErrUnsure
		}
		return false, ErrSend
	}
	s.log.Info("agent mail sent", "outbox", id)
	return true, nil
}
