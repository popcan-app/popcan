package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	gomail "github.com/emersion/go-message/mail"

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
	ApprovalAsker   = "mail"
)

type MailAgentSend struct {
	ID       string `json:"id"`
	Status   string `json:"status" enum:"pending,sent,denied,failed"`
	Approval string `json:"approval,omitempty"`
	Message  string `json:"message,omitempty"`
	Note     string `json:"note,omitempty" doc:"Why the message waits for the owner, when a sending limit stopped it"`
}

func toAgentSend(r db.MailOutbox) MailAgentSend {
	return MailAgentSend{ID: r.ID, Status: r.Status, Approval: r.Approval, Message: r.SentID}
}

func (s *Service) RequestSend(ctx context.Context, in MailSendInput) (MailAgentSend, error) {
	policy := s.agentSend(ctx)
	if policy == SendNever || s.approve == nil {
		return MailAgentSend{}, ErrForbidden
	}
	v := s.viewFor(ctx)
	if !v.sees(in.Account) {
		return MailAgentSend{}, ErrForbidden
	}
	if policy == SendReplies && in.ReplyTo == "" {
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
	acc := s.toAccount(r, nil)
	if !acc.CanSend || !acc.Enabled {
		return MailAgentSend{}, ErrNoSMTP
	}
	from, err := fromAddress(acc, in.From)
	if err != nil {
		return MailAgentSend{}, err
	}
	to, err := cleanRecipients(in.To)
	if err != nil {
		return MailAgentSend{}, err
	}
	cc, err := cleanRecipients(in.Cc)
	if err != nil {
		return MailAgentSend{}, err
	}
	if len(to) == 0 || len(to)+len(cc) > maxRecipients {
		return MailAgentSend{}, ErrInvalid
	}
	if policy == SendReplies && !onlyReplyParties(orig, append(append(to[:0:0], to...), cc...)) {
		return MailAgentSend{}, ErrForbidden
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
	_, token := isAgent(ctx)
	sender, _ := s.creator(ctx)
	if sender == "" {
		sender = "Owner"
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
	msg := sendlimits.Message{Channel: sendlimits.Mail, Count: len(rcpt), Sender: sender, Key: jsonOf(draft), Title: req.Title, Body: req.Body, Details: req.Details}
	var pass sendlimits.Pass
	alone := policy == SendAuto && s.auto != nil && s.auto(ctx)
	if alone {
		if pass, err = s.gate.Pass(ctx, msg); err != nil {
			return MailAgentSend{}, err
		}
		req.Limit, req.Task, alone = pass.Stop, pass.Task, pass.Stop == nil
	}
	if err := s.st.Q.MailOutboxInsert(ctx, db.MailOutboxInsertParams{ID: id, AccountID: in.Account, Draft: jsonOf(draft), TokenID: token, CreatedAt: now, UpdatedAt: now}); err != nil {
		if alone {
			s.gate.Done(ctx, msg, pass, false)
		}
		return MailAgentSend{}, err
	}
	if alone {
		left, err := s.sendOut(ctx, id)
		s.gate.Done(ctx, msg, pass, left)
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

func onlyReplyParties(orig MailMessage, rcpts []*gomail.Address) bool {
	parties := map[string]bool{}
	add := func(a string) {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
			parties[a] = true
		}
	}
	add(orig.From.Address)
	add(orig.ReplyTo)
	for _, a := range append(append([]MailAddress{}, orig.To...), orig.Cc...) {
		add(a.Address)
	}
	for _, r := range rcpts {
		if !parties[r.Address] {
			return false
		}
	}
	return true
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

// sendOut sends a waiting message once. left is false when it certainly never went out.
func (s *Service) sendOut(ctx context.Context, id string) (left bool, err error) {
	r, err := s.st.Q.MailOutboxGet(ctx, id)
	if err != nil || r.Status != OutboxPending {
		return false, err
	}
	now := s.now().Unix()
	var draft MailSendInput
	if err := json.Unmarshal([]byte(r.Draft), &draft); err != nil {
		_, _ = s.st.Q.MailOutboxFinish(ctx, db.MailOutboxFinishParams{Status: OutboxFailed, UpdatedAt: now, ID: id})
		return false, err
	}
	n, err := s.st.Q.MailOutboxFinish(ctx, db.MailOutboxFinishParams{Status: OutboxSent, UpdatedAt: now, ID: id})
	if err != nil || n == 0 {
		return false, err
	}
	m, left, err := s.send(ctx, draft)
	if err != nil {
		_ = s.st.Q.MailOutboxSetStatus(ctx, db.MailOutboxSetStatusParams{Status: OutboxFailed, ID: id})
		s.log.Warn("agent mail not sent", "outbox", id, "unsure", left)
		return left, ErrSend
	}
	_ = s.st.Q.MailOutboxSetSent(ctx, db.MailOutboxSetSentParams{SentID: m.ID, ID: id})
	s.log.Info("agent mail sent", "outbox", id)
	return true, nil
}
