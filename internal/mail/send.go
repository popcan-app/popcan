package mail

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"strings"

	gomail "github.com/emersion/go-message/mail"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxRecipients = 50
	maxBody       = 64 << 10
	maxRefs       = 20
)

type MailSendInput struct {
	Account string   `json:"account" maxLength:"40"`
	To      []string `json:"to" maxItems:"50"`
	Cc      []string `json:"cc,omitempty" maxItems:"50"`
	Subject string   `json:"subject" maxLength:"1000"`
	Body    string   `json:"body" maxLength:"65536"`
	ReplyTo string   `json:"replyTo,omitempty" maxLength:"40"`
	From    string   `json:"from,omitempty" maxLength:"320"`
}

func cleanRecipients(in []string) ([]*gomail.Address, error) {
	out := make([]*gomail.Address, 0, len(in))
	for _, a := range in {
		a = strings.ToLower(strings.TrimSpace(a))
		if a == "" {
			continue
		}
		if !validAddress(a) {
			return nil, ErrInvalid
		}
		out = append(out, &gomail.Address{Address: a})
	}
	return out, nil
}

func domainOf(addr string) string {
	_, d, _ := strings.Cut(addr, "@")
	return d
}

func (s *Service) Send(ctx context.Context, in MailSendInput) (MailMessage, error) {
	r, err := s.st.Q.MailAccountGet(ctx, in.Account)
	if errors.Is(err, sql.ErrNoRows) {
		return MailMessage{}, ErrNotFound
	}
	if err != nil {
		return MailMessage{}, err
	}
	acc := s.toAccount(r, nil)
	if !acc.CanSend || s.sender == nil {
		return MailMessage{}, ErrNoSMTP
	}
	from, err := fromAddress(acc, in.From)
	if err != nil {
		return MailMessage{}, err
	}
	to, err := cleanRecipients(in.To)
	if err != nil {
		return MailMessage{}, err
	}
	cc, err := cleanRecipients(in.Cc)
	if err != nil {
		return MailMessage{}, err
	}
	if len(to) == 0 || len(to)+len(cc) > maxRecipients {
		return MailMessage{}, ErrInvalid
	}
	subject := textcap.Line(in.Subject, 1000)
	body := textcap.Clean(in.Body, maxBody)
	if body == "" && subject == "" {
		return MailMessage{}, ErrInvalid
	}
	if acc.Signature != "" {
		body += "\n\n-- \n" + acc.Signature
	}
	var inReplyTo string
	var refs []string
	if in.ReplyTo != "" {
		orig, err := s.Message(ctx, in.ReplyTo)
		if err != nil {
			return MailMessage{}, err
		}
		if orig.MessageID != "" {
			inReplyTo = orig.MessageID
			refs = append(append(refs, orig.References...), orig.MessageID)
			if len(refs) > maxRefs {
				refs = refs[len(refs)-maxRefs:]
			}
		}
	}
	now := s.now()
	msgID := strings.TrimPrefix(ids.New("p"), "p") + "@" + domainOf(from)
	var h gomail.Header
	h.SetDate(now)
	h.SetAddressList("From", []*gomail.Address{{Name: acc.DisplayName, Address: from}})
	h.SetAddressList("To", to)
	if len(cc) > 0 {
		h.SetAddressList("Cc", cc)
	}
	h.SetSubject(subject)
	h.SetMessageID(msgID)
	if inReplyTo != "" {
		h.SetMsgIDList("In-Reply-To", []string{inReplyTo})
		h.SetMsgIDList("References", refs)
	}
	h.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	h.Set("Content-Transfer-Encoding", "quoted-printable")
	var buf bytes.Buffer
	w, err := gomail.CreateSingleInlineWriter(&buf, h)
	if err != nil {
		return MailMessage{}, ErrInvalid
	}
	if _, err := io.WriteString(w, body); err != nil {
		return MailMessage{}, ErrInvalid
	}
	if err := w.Close(); err != nil {
		return MailMessage{}, ErrInvalid
	}
	raw := buf.Bytes()
	secID := r.SmtpSecretID
	if secID == "" {
		secID = r.SecretID
	}
	pw := ""
	if acc.SMTP.Username != "" {
		if pw, err = s.secrets.Value(ctx, secID, readerName); err != nil {
			return MailMessage{}, ErrNoSMTP
		}
	}
	srv := mailbox.Server{Host: acc.SMTP.Host, Port: acc.SMTP.Port, Security: mailbox.Security(acc.SMTP.Security), Username: acc.SMTP.Username, Password: pw}
	rcpt := make([]string, 0, len(to)+len(cc))
	for _, a := range append(append([]*gomail.Address{}, to...), cc...) {
		rcpt = append(rcpt, a.Address)
	}
	if err := s.sender.Send(ctx, srv, from, rcpt, raw); err != nil {
		s.log.Warn("mail send failed", "account", r.ID, "error", classify(err))
		if errors.Is(err, mailbox.ErrAuth) {
			_ = s.st.Q.MailAccountSetError(ctx, db.MailAccountSetErrorParams{Error: errAuth, SyncedAt: r.SyncedAt, ID: r.ID})
		}
		return MailMessage{}, ErrSend
	}
	id, err := s.ingest(ctx, r, raw, "sent", FolderSent, true)
	if err != nil || id == "" {
		return MailMessage{}, ErrSend
	}
	s.log.Info("mail sent", "account", r.ID, "recipients", len(rcpt), "reply", inReplyTo != "")
	return s.Message(ctx, id)
}
