package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrCommDenied      = errors.New("skills: the owner's policy refuses this")
	ErrCommNotFound    = errors.New("skills: message not found")
	ErrCommInvalid     = errors.New("skills: invalid message")
	ErrCommEmergency   = errors.New("skills: this is an emergency number, and no SMS goes to those")
	ErrCommLimit       = errors.New("skills: a sending limit is reached")
	ErrCommFailed      = errors.New("skills: the message was not sent")
	ErrCommUnsure      = errors.New("skills: the message, or a part of it, may have been sent; do not send it again")
	ErrCommVisitor     = errors.New("skills: the message was not sent: a visitor's call cannot wait for the owner, so pages send only while the answer to \"Send mail and SMS\" in \"What agents may do\" is \"Up to a daily limit\"")
	ErrCommUnavailable = errors.New("skills: not available on this server")
)

const (
	SendSent        = "sent"
	SendPending     = "pending_approval"
	MaxCommList     = 50
	MaxSnippet      = 200
	MaxMailText     = 32 << 10
	MaxMailBody     = 64 << 10
	MaxMailSubject  = 1000
	MaxRecipients   = 50
	MaxSMSText      = 1600
	MaxSendNote     = 400
	riskSends       = "sends"
	defaultCommList = 20
)

type CommCaller struct {
	Owner bool
	ID    string
	// Event names the message a hook started the run on, as kind:id.
	Event string
	// Outside callers never read a message with a one-time code.
	Outside bool
	// Profile is the Android profile the run works in: an app it names is the copy there.
	Profile int
}

type MailQuery struct {
	Query string
	Limit int
}

type MailSummary struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	Subject string `json:"subject"`
	Date    int64  `json:"date"`
	Snippet string `json:"snippet"`
	Junk    bool   `json:"junk"`
}

type MailBody struct {
	ID      string   `json:"id"`
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Date    int64    `json:"date"`
	Text    string   `json:"text"`
}

type MailDraft struct {
	To      []string
	Subject string
	Text    string
	From    string
}

type SendResult struct {
	Status string `json:"status"`
	ID     string `json:"id"`
	// Note says why the message waits, when a sending limit stopped it.
	Note string `json:"note,omitempty"`
}

type SMSMessage struct {
	ID        string `json:"id"`
	Line      string `json:"line"`
	From      string `json:"from"`
	To        string `json:"to"`
	Direction string `json:"direction"`
	Text      string `json:"text"`
	Code      string `json:"code,omitempty"`
	Date      int64  `json:"date"`
}

type Mail interface {
	Search(ctx context.Context, c CommCaller, q MailQuery) ([]MailSummary, error)
	Read(ctx context.Context, c CommCaller, id string) (MailBody, error)
	Send(ctx context.Context, c CommCaller, d MailDraft) (SendResult, error)
	Reply(ctx context.Context, c CommCaller, id, text string) (SendResult, error)
}

type SMS interface {
	List(ctx context.Context, c CommCaller, number string, limit int) ([]SMSMessage, error)
	Send(ctx context.Context, c CommCaller, from, to, text string) (SendResult, error)
}

type runKey struct{}

type runInfo struct {
	caller Caller
	risk   []string
	event  string
	// profile is the Android profile the run works in, 0 for the main one.
	profile int
}

func withRun(ctx context.Context, c Caller, risk []string, event string, profile int) context.Context {
	return context.WithValue(ctx, runKey{}, runInfo{caller: c, risk: risk, event: event, profile: profile})
}

func runFrom(ctx context.Context) runInfo {
	ri, _ := ctx.Value(runKey{}).(runInfo)
	return ri
}

type untouchedKey struct{}

// Untouched says that nothing of this step paid, sent or deleted yet, so that a send may end the run with ErrWaiting
// and be made again by the run that goes on.
func Untouched(ctx context.Context) bool { v, _ := ctx.Value(untouchedKey{}).(bool); return v }

type agreedKey struct{}

// Agreed says that the owner, or their answers, let the whole run go ahead, and not only this message.
func Agreed(ctx context.Context) bool { v, _ := ctx.Value(agreedKey{}).(bool); return v }

func commCaller(ctx context.Context, slug string) CommCaller {
	ri := runFrom(ctx)
	if ri.caller.owner() {
		return CommCaller{Owner: true, ID: "owner", Event: ri.event, Profile: ri.profile}
	}
	id := ri.caller.ID
	if id == "" {
		id = ri.caller.Kind
	}
	if id == "" {
		id = "skill:" + slug
	}
	return CommCaller{ID: textcap.Line(id, 64), Event: ri.event, Outside: Outside(ri.caller.Kind), Profile: ri.profile}
}

func commErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, scripthost.ErrScript), errors.Is(err, scripthost.ErrCapability), errors.Is(err, scripthost.ErrTooLarge):
		return err
	case errors.Is(err, ErrCommDenied):
		return fmt.Errorf("%w: %s", scripthost.ErrCapability, errtext.Of(ErrCommDenied))
	}
	for _, k := range []error{ErrCommNotFound, ErrCommInvalid, ErrCommEmergency, ErrCommLimit, ErrCommVisitor, ErrCommFailed, ErrCommUnsure, ErrCommUnavailable} {
		if errors.Is(err, k) {
			return fmt.Errorf("%w: %s", scripthost.ErrScript, errtext.Of(k))
		}
	}
	return fmt.Errorf("%w: host call failed", scripthost.ErrScript)
}

func requireSends(ctx context.Context, strict bool, name string) error {
	if !strict || slices.Contains(runFrom(ctx).risk, riskSends) {
		return nil
	}
	return fmt.Errorf("%w: %s needs risk %s", scripthost.ErrCapability, name, riskSends)
}

func optObject(args []any, i int, v any) error {
	if i >= len(args) || args[i] == nil {
		return nil
	}
	if _, ok := args[i].(map[string]any); !ok {
		return errArgs
	}
	return into(args, i, v)
}

func listLimit(n int) (int, error) {
	switch {
	case n < 0 || n > MaxCommList:
		return 0, errArgs
	case n == 0:
		return defaultCommList, nil
	}
	return n, nil
}

func validID(id string) bool {
	return id != "" && len(id) <= 40 && textcap.Valid(id, 40)
}

func recipients(raw json.RawMessage) ([]string, error) {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		raw, _ = json.Marshal([]string{one})
	}
	var many []string
	if json.Unmarshal(raw, &many) != nil || len(many) == 0 || len(many) > MaxRecipients {
		return nil, errArgs
	}
	for _, r := range many {
		if r == "" || len(r) > 320 || !textcap.Valid(r, 320) {
			return nil, errArgs
		}
	}
	return many, nil
}

func capSummaries(in []MailSummary, limit int) []MailSummary {
	out := make([]MailSummary, 0, min(len(in), limit))
	for _, m := range in {
		if len(out) == limit {
			break
		}
		out = append(out, MailSummary{
			ID: textcap.Line(m.ID, 40), From: textcap.Line(m.From, 320), Subject: textcap.Line(m.Subject, MaxMailSubject),
			Date: m.Date, Snippet: textcap.Line(m.Snippet, MaxSnippet), Junk: m.Junk,
		})
	}
	return out
}

func capBody(m MailBody) MailBody {
	return MailBody{
		ID: textcap.Line(m.ID, 40), From: textcap.Line(m.From, 320), To: textcap.List(m.To, MaxRecipients, 320),
		Subject: textcap.Line(m.Subject, MaxMailSubject), Date: m.Date, Text: textcap.Clean(m.Text, MaxMailText),
	}
}

func capSMS(in []SMSMessage, limit int) []SMSMessage {
	out := make([]SMSMessage, 0, min(len(in), limit))
	for _, m := range in {
		if len(out) == limit {
			break
		}
		out = append(out, SMSMessage{
			ID: textcap.Line(m.ID, 40), Line: textcap.Line(m.Line, 40), From: textcap.Line(m.From, 64), To: textcap.Line(m.To, 64),
			Direction: textcap.Line(m.Direction, 8), Text: textcap.Clean(m.Text, MaxSMSText), Code: textcap.Line(m.Code, 32), Date: m.Date,
		})
	}
	return out
}

func capSend(r SendResult) (any, error) {
	if r.Status != SendSent && r.Status != SendPending {
		return nil, commErr(ErrCommFailed)
	}
	return SendResult{Status: r.Status, ID: textcap.Line(r.ID, 40), Note: textcap.Line(r.Note, MaxSendNote)}, nil
}

func mailModule(m Mail, slug string, strict bool) scripthost.Module {
	unavailable := func() error { return commErr(ErrCommUnavailable) }
	return scripthost.Module{
		"search": {Need: "mail", Call: func(ctx context.Context, a []any) (any, error) {
			var in struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			if err := optObject(a, 0, &in); err != nil {
				return nil, err
			}
			lim, err := listLimit(in.Limit)
			if err != nil || !textcap.Valid(in.Query, 100) {
				return nil, errArgs
			}
			if m == nil {
				return nil, unavailable()
			}
			res, err := m.Search(ctx, commCaller(ctx, slug), MailQuery{Query: in.Query, Limit: lim})
			if err != nil {
				return nil, commErr(err)
			}
			return capSummaries(res, lim), nil
		}},
		"read": {Need: "mail", Call: func(ctx context.Context, a []any) (any, error) {
			id, err := str(a, 0)
			if err != nil || !validID(id) {
				return nil, errArgs
			}
			if m == nil {
				return nil, unavailable()
			}
			b, err := m.Read(ctx, commCaller(ctx, slug), id)
			if err != nil {
				return nil, commErr(err)
			}
			return capBody(b), nil
		}},
		"send": {Need: "mail.send", Mutates: true, Call: func(ctx context.Context, a []any) (any, error) {
			if err := requireSends(ctx, strict, "mail.send"); err != nil {
				return nil, err
			}
			var in struct {
				To      json.RawMessage `json:"to"`
				Subject string          `json:"subject"`
				Text    string          `json:"text"`
				From    string          `json:"from"`
			}
			if len(a) == 0 || a[0] == nil {
				return nil, errArgs
			}
			if err := optObject(a, 0, &in); err != nil {
				return nil, err
			}
			to, err := recipients(in.To)
			if err != nil {
				return nil, err
			}
			if !textcap.Valid(in.Subject, MaxMailSubject) || len(in.Text) > MaxMailBody || !utf8.ValidString(in.Text) || !textcap.Valid(in.From, 320) ||
				strings.TrimSpace(in.Subject) == "" && strings.TrimSpace(in.Text) == "" {
				return nil, errArgs
			}
			if m == nil {
				return nil, unavailable()
			}
			r, err := m.Send(ctx, commCaller(ctx, slug), MailDraft{To: to, Subject: in.Subject, Text: in.Text, From: in.From})
			if err != nil {
				return nil, commErr(err)
			}
			return capSend(r)
		}},
		"reply": {Need: "mail.send", Mutates: true, Call: func(ctx context.Context, a []any) (any, error) {
			if err := requireSends(ctx, strict, "mail.reply"); err != nil {
				return nil, err
			}
			id, err := str(a, 0)
			if err != nil || !validID(id) {
				return nil, errArgs
			}
			var in struct {
				Text string `json:"text"`
			}
			if len(a) < 2 || a[1] == nil {
				return nil, errArgs
			}
			if err := optObject(a, 1, &in); err != nil {
				return nil, err
			}
			if strings.TrimSpace(in.Text) == "" || len(in.Text) > MaxMailBody || !utf8.ValidString(in.Text) {
				return nil, errArgs
			}
			if m == nil {
				return nil, unavailable()
			}
			r, err := m.Reply(ctx, commCaller(ctx, slug), id, in.Text)
			if err != nil {
				return nil, commErr(err)
			}
			return capSend(r)
		}},
	}
}

func smsModule(s SMS, slug string, strict bool) scripthost.Module {
	return scripthost.Module{
		"list": {Need: "sms", Call: func(ctx context.Context, a []any) (any, error) {
			var in struct {
				Number string `json:"number"`
				Limit  int    `json:"limit"`
			}
			if err := optObject(a, 0, &in); err != nil {
				return nil, err
			}
			lim, err := listLimit(in.Limit)
			if err != nil || !textcap.Valid(in.Number, 64) {
				return nil, errArgs
			}
			if s == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			res, err := s.List(ctx, commCaller(ctx, slug), in.Number, lim)
			if err != nil {
				return nil, commErr(err)
			}
			return capSMS(res, lim), nil
		}},
		"send": {Need: "sms.send", Mutates: true, Call: func(ctx context.Context, a []any) (any, error) {
			if err := requireSends(ctx, strict, "sms.send"); err != nil {
				return nil, err
			}
			var in struct {
				From string `json:"from"`
				To   string `json:"to"`
				Text string `json:"text"`
			}
			if len(a) == 0 || a[0] == nil {
				return nil, errArgs
			}
			if err := optObject(a, 0, &in); err != nil {
				return nil, err
			}
			if in.To == "" || !textcap.Valid(in.To, 64) || !textcap.Valid(in.From, 64) || strings.TrimSpace(in.Text) == "" || !textcap.Valid(in.Text, MaxSMSText) {
				return nil, errArgs
			}
			if s == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			r, err := s.Send(ctx, commCaller(ctx, slug), in.From, in.To, in.Text)
			if err != nil {
				return nil, commErr(err)
			}
			return capSend(r)
		}},
	}
}

func (s *Service) commModules(slug string) map[string]scripthost.Module {
	return map[string]scripthost.Module{
		"mail": mailModule(s.deps.Mail, slug, true),
		"sms":  smsModule(s.deps.SMS, slug, true),

		"calls": callsModule(s.deps.Calls, slug),
	}
}

type memMail struct {
	mu    sync.Mutex
	inbox []MailBody
	sent  []MailDraft
}

func (f *memMail) Search(_ context.Context, _ CommCaller, q MailQuery) ([]MailSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	needle := strings.ToLower(q.Query)
	out := []MailSummary{}
	for _, m := range f.inbox {
		if needle != "" && !strings.Contains(strings.ToLower(m.From+" "+m.Subject+" "+m.Text), needle) {
			continue
		}
		out = append(out, MailSummary{ID: m.ID, From: m.From, Subject: m.Subject, Date: m.Date, Snippet: m.Text})
	}
	return out, nil
}

func (f *memMail) Read(_ context.Context, _ CommCaller, id string) (MailBody, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.inbox {
		if m.ID == id {
			return m, nil
		}
	}
	return MailBody{}, ErrCommNotFound
}

func (f *memMail) Send(_ context.Context, _ CommCaller, d MailDraft) (SendResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) >= MaxCommList {
		return SendResult{}, ErrCommLimit
	}
	f.sent = append(f.sent, d)
	return SendResult{Status: SendSent, ID: "mail-" + strconv.Itoa(len(f.sent))}, nil
}

func (f *memMail) Reply(ctx context.Context, c CommCaller, id, text string) (SendResult, error) {
	m, err := f.Read(ctx, c, id)
	if err != nil {
		return SendResult{}, err
	}
	return f.Send(ctx, c, MailDraft{To: []string{m.From}, Subject: "Re: " + m.Subject, Text: text})
}

type memSMS struct {
	mu   sync.Mutex
	msgs []SMSMessage
	sent int
}

func (f *memSMS) List(_ context.Context, _ CommCaller, number string, limit int) ([]SMSMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []SMSMessage{}
	for i := len(f.msgs) - 1; i >= 0 && len(out) < limit; i-- {
		m := f.msgs[i]
		if number == "" || m.From == number || m.To == number {
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *memSMS) Send(_ context.Context, _ CommCaller, from, to, text string) (SendResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sent >= MaxCommList {
		return SendResult{}, ErrCommLimit
	}
	f.sent++
	if from == "" {
		from = "+15550100"
	}
	id := "sms-" + strconv.Itoa(f.sent)
	f.msgs = append(f.msgs, SMSMessage{ID: id, From: from, To: to, Direction: "out", Text: text})
	return SendResult{Status: SendSent, ID: id}, nil
}

func testCommModules(files scripthost.Files) map[string]scripthost.Module {
	m := &memMail{}
	if raw, ok := files["fixtures/mail.json"]; ok && json.Unmarshal([]byte(raw), &m.inbox) == nil && len(m.inbox) > 200 {
		m.inbox = m.inbox[:200]
	}
	sm := &memSMS{}
	if raw, ok := files["fixtures/sms.json"]; ok && json.Unmarshal([]byte(raw), &sm.msgs) == nil && len(sm.msgs) > 200 {
		sm.msgs = sm.msgs[:200]
	}
	return map[string]scripthost.Module{
		"mail":   mailModule(m, "test", false),
		"sms":    smsModule(sm, "test", false),
		"calls":  testCallsModule(files),
		"codes":  testCodesModule(files),
		"signin": testSignInModule(),
		"ask":    testAskModule(files),
	}
}
