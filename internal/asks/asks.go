// Package asks decides what goes ahead by itself and what waits for the owner: questions, confirmations and payments.
// The owner sees every request in the Inbox; a card in a chat is another way to answer the same request.
package asks

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrInvalid  = errors.New("asks: that request cannot be shown to the owner")
	ErrNotFound = errors.New("asks: no such request of yours")
	ErrClosed   = errors.New("asks: this request is already answered or has expired")
	ErrCode     = errors.New("asks: the card's code is used up or not valid; show the card again or answer in the Inbox")
	ErrFull     = errors.New("asks: too many requests wait for the owner already")
	ErrStorage  = errors.New("asks: could not be saved")
)

const (
	KindQuestion = "question"
	KindConfirm  = "confirm"
	KindPay      = "pay"

	StatusPending  = "pending"
	StatusAllowed  = "allowed"
	StatusAnswered = "answered"
	StatusDenied   = "denied"
	StatusExpired  = "expired"

	Asker = "asks"

	TTL           = time.Hour
	UnattendedTTL = 24 * time.Hour
	// Fresh is how long an owner's yes waits for the run or chat it was given to.
	Fresh       = time.Hour
	freshAnswer = 24 * time.Hour
	// NoHolds is how long a no to a delete answers the same call of the same caller, wherever it asks from.
	NoHolds      = 15 * time.Minute
	keep         = 90 * 24 * time.Hour
	day          = 24 * time.Hour
	maxPendingOf = 20
	// Requests of callers from outside are counted apart, for one list and together, so they never use up the owner's.
	maxPendingOfList  = 5
	maxPendingOutside = 25
	MaxTitle          = 200
	MaxBody           = 4000
	MaxDetails        = 8000
	MaxTo             = 200
	currencyUnits     = askform.Milli
)

// Caller is who asks. Run is the skill run the request belongs to, and After the waiting run it goes on from.
type Caller struct {
	Key        string
	Label      string
	Chat       string
	Run        string
	After      string
	Unattended bool
	// OnlyOwner requests never go ahead by a standing grant or by the answers in the settings.
	OnlyOwner bool
	// Own requests are about what the owner does themselves. The answers about agents do not touch them; they always wait.
	Own bool
	// List is the list of the caller from outside the run works for.
	List string
	// steered requests are never let go by an answer of the owner about agents, only refused.
	steered bool
}

type Request struct {
	Kind string
	// Action is what exactly would happen; together with the rest of the request it is what the owner's yes is bound to.
	Action  string
	Step    int
	Title   string
	Body    string
	Details string
	Options []string
	Fields  []askform.AskField
	// Amount is in thousandths and means nothing unless Known.
	Amount   int64
	Known    bool
	Currency string
	To       string
	// TTL shortens how long the owner has.
	TTL time.Duration
	// Grant lets the owner allow this kind of step always. Payments take none.
	Grant string
	// Once makes the owner's yes good for one call, also inside the run it was given to and for a caller without a chat.
	Once bool
	// Limit is the sending limit that stopped a message: only the owner lets it go, whatever their switches say.
	// It is shown and not part of what they agree to, since the count goes on.
	Limit *askform.AskLimit
	// Task is the scheduled task it is asked for.
	Task string
	// EachRun says that an event started this run of the task, so its question is about something of its own.
	EachRun bool
	// Apps are the apps it happens in, the main one first, and Acts what happens there: the owner's rules for them decide first.
	Apps []string
	Acts []Act
	// Key, when set, is all the owner's yes is bound to.
	Key string
	// Effect is what a yes does and Quote what a stranger said about it, for the owner's eyes. Neither is part of the yes.
	Effect string
	Quote  *inbox.InboxQuote
	// Rechecked says that whoever asks looks at the owner's answers again before anything happens. A new answer may then
	// close the request although nothing but the owner's yes lets it go now.
	Rechecked bool
}

type Ask struct {
	ID         string
	Kind       string
	Status     string
	Title      string
	Body       string
	Fields     []askform.AskField
	Payment    *askform.AskPayment
	Limit      *askform.AskLimit
	Answer     string
	Who        string
	Caller     string
	Chat       string
	Run        string
	Item       string
	Auto       bool
	Unattended bool
	ExpiresAt  int64
	App        string

	told bool
}

func (a Ask) Told() bool { return a.told }

type grantedKey struct{}

// Granted marks calls of a skill run whose sends the owner already let go.
func Granted(ctx context.Context) context.Context { return context.WithValue(ctx, grantedKey{}, true) }

func IsGranted(ctx context.Context) bool { v, _ := ctx.Value(grantedKey{}).(bool); return v }

type Inbox interface {
	RequestApproval(ctx context.Context, r inbox.ApprovalRequest) (inbox.Ticket, error)
	Ask(ctx context.Context, r inbox.QuestionRequest) (string, error)
	Get(ctx context.Context, id string) (inbox.InboxItem, error)
	Decide(ctx context.Context, id, nonce string, d inbox.Decision) error
	Answer(ctx context.Context, id, nonce, answer string) error
	Record(ctx context.Context, l inbox.LogLine) error
	Withdraw(ctx context.Context, id string) error
	Granted(ctx context.Context, key string) bool
	Close(ctx context.Context, id, status string) error
	TakeBack(ctx context.Context, id, why string) error
	AskedAgain(ctx context.Context, id string) error
	Report(ctx context.Context, id string, res inbox.InboxResult)
}

type Deps struct {
	Q      *db.Queries
	Inbox  Inbox
	Policy agentpolicy.Source
	Rule   Rule
	Now    func() time.Time
	Log    *slog.Logger
	Audit  func(ctx context.Context, actor, action, target string)
	// Ended is why an answer cannot reach whoever asked, or nothing while it can. EndedNow is asked at the moment of a
	// yes and may look closer. Either may be nil.
	Ended    Ended
	EndedNow Ended
}

type Ended func(ctx context.Context, run, chat, caller string) string

type Service struct {
	d Deps
	// policy keeps two payments from passing the day's limit together.
	policy sync.Mutex

	mu     sync.Mutex
	codes  map[string]code
	waited map[string]bool
	wake   chan struct{}
	closed []func(ctx context.Context, a Ask)
}

func New(d Deps) *Service {
	return &Service{d: d, codes: map[string]code{}, waited: map[string]bool{}, wake: make(chan struct{})}
}

// PaysItself says whether payments within the owner's limits go ahead without them.
func (s *Service) PaysItself(ctx context.Context) bool { return s.d.Policy(ctx).PaysAlone() }

func (s *Service) OnClosed(f func(ctx context.Context, a Ask)) {
	s.mu.Lock()
	s.closed = append(s.closed, f)
	s.mu.Unlock()
}

func askOf(r db.OwnerAsk) Ask {
	a := Ask{
		ID: r.ID, Kind: r.Kind, Status: r.Status, Title: r.Title, Body: r.Body, Answer: r.Answer, Who: r.Who, Caller: r.Caller, Chat: r.Chat, Run: r.Run,
		Item: r.Item, Auto: r.Auto == 1, Unattended: r.Unattended == 1, ExpiresAt: r.ExpiresAt, App: r.App, told: r.Told == 1,
	}
	_ = json.Unmarshal([]byte(r.Fields), &a.Fields)
	if r.SendLimit != "" {
		_ = json.Unmarshal([]byte(r.SendLimit), &a.Limit)
	}
	if r.Kind == KindPay {
		a.Payment = &askform.AskPayment{Currency: r.Currency, To: r.Recipient}
		if r.Known == 1 {
			a.Payment.Amount = askform.FormatAmount(r.Amount)
		}
	}
	return a
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func clean(r Request) (Request, error) {
	r.Title, r.Body, r.To = textcap.Line(r.Title, MaxTitle), textcap.Clean(r.Body, MaxBody), textcap.Line(r.To, MaxTo)
	if r.Title == "" || len(r.Details) > 4*MaxDetails {
		return r, ErrInvalid
	}
	switch r.Kind {
	case KindQuestion:
		if len(r.Fields) > 0 {
			f, err := askform.Clean(r.Fields)
			if err != nil {
				return r, err
			}
			r.Fields = f
		}
		if askform.Secret(r.Title) {
			return r, fmt.Errorf("%w: ask for passwords, codes and card numbers with credentials_request", askform.ErrInvalid)
		}
	case KindConfirm:
	case KindPay:
		r.Grant = ""
		if r.Known && (!askform.Currency(r.Currency) || r.Amount < 0) || !r.Known && (r.Amount != 0 || r.Currency != "") {
			return r, fmt.Errorf("%w: an amount comes with a currency such as EUR", askform.ErrInvalid)
		}
	default:
		return r, ErrInvalid
	}
	return r, nil
}

// bind names everything the owner agrees to, so that any change needs another request.
func bind(r Request) string {
	if r.Key != "" {
		return keyBind(r)
	}
	sum := sha256.Sum256([]byte(jsonOf([]any{r.Kind, r.Action, r.Step, r.Known, r.Amount, r.Currency, r.To, r.Title, r.Body, r.Details, r.Options, r.Fields})))
	return hex.EncodeToString(sum[:])
}

func (s *Service) row(c Caller, r Request, b string, now time.Time) db.AskInsertParams {
	ttl := TTL
	if c.Unattended || r.Kind == KindQuestion && c.Chat != "" && c.Run == "" {
		ttl = UnattendedTTL
	}
	if r.TTL > 0 {
		ttl = min(ttl, r.TTL)
	}
	fields := r.Fields
	if fields == nil {
		fields = []askform.AskField{}
	}
	limit, app := "", ""
	if len(r.Apps) > 0 {
		app = r.Apps[0]
	}
	if r.Limit != nil {
		limit = jsonOf(r.Limit)
	}
	return db.AskInsertParams{
		ID: ids.New("ask_"), Kind: r.Kind, Caller: c.Key, Who: textcap.Line(c.Label, 80), Chat: c.Chat, Run: c.Run, Step: int64(r.Step), Bind: b,
		Title: r.Title, Body: r.Body, Fields: jsonOf(fields), Amount: r.Amount, Known: b2i(r.Known), Currency: r.Currency, Recipient: r.To,
		Status: StatusPending, Unattended: b2i(c.Unattended), CreatedAt: now.Unix(), ExpiresAt: now.Add(ttl).Unix(), SendLimit: limit, App: app, List: c.List, Follows: followed(c, r),
	}
}

// Request puts a question to the owner, or answers what they said to the same question of the run or chat this goes on from.
// A confirmation or a payment goes ahead by itself when the owner's answers let it.
func (s *Service) Request(ctx context.Context, c Caller, r Request) (Ask, error) {
	r, err := clean(r)
	if err != nil {
		return Ask{}, err
	}
	if c.Key == "" {
		return Ask{}, ErrInvalid
	}
	level, byApp := agentpolicy.AskOwner, false
	c.OnlyOwner = c.OnlyOwner || c.Own
	c.steered = c.OnlyOwner && !r.Rechecked || r.Limit != nil
	if r.Kind != KindQuestion && !c.Own {
		acts := r.Acts
		if r.Kind == KindPay && !slices.Contains(acts, Pay) {
			acts = append(slices.Clone(acts), Pay)
		}
		level, byApp = s.decide(ctx, r.Apps, acts)
	}
	if level == agentpolicy.Refuse {
		out := Ask{Kind: r.Kind, Status: StatusDenied, Title: r.Title, Caller: c.Key, Chat: c.Chat, Run: c.Run}
		if len(r.Apps) > 0 {
			out.App = r.Apps[0]
		}
		if byApp {
			s.audit(ctx, c.Key, "app-rule-refused", out.App)
		} else {
			s.audit(ctx, c.Key, "agent-policy-refused", r.Kind)
		}
		return out, nil
	}
	if byApp && level == agentpolicy.AskOwner {
		c.OnlyOwner = true
	}
	if c.OnlyOwner {
		r.Grant = ""
	}
	s.policy.Lock()
	defer s.policy.Unlock()
	now, b := s.d.Now(), bind(r)
	if a, ok := s.before(ctx, c, r, b, now); ok {
		return a, nil
	}
	if old, err := s.d.Q.AskSame(ctx, db.AskSameParams{Caller: c.Key, Run: c.Run, Chat: c.Chat, Bind: b, Now: now.Unix()}); err == nil {
		if level != agentpolicy.Go || c.steered {
			return askOf(old), nil
		}
		if ok, err := s.affordable(ctx, r, now); err != nil || !ok || !s.close(ctx, old, StatusAllowed, true) {
			return askOf(old), nil
		}
	}
	if r.Limit == nil && !c.OnlyOwner && r.Kind == KindConfirm && s.d.Inbox.Granted(ctx, r.Grant) {
		return Ask{Kind: r.Kind, Status: StatusAllowed, Title: r.Title, Caller: c.Key, Chat: c.Chat}, nil
	}
	if r.Limit == nil && level == agentpolicy.Go && !c.OnlyOwner {
		ok, err := s.affordable(ctx, r, now)
		if err != nil {
			return Ask{}, err
		}
		if ok {
			return s.auto(ctx, c, r, b, now)
		}
	}
	if (r.Once || c.Run == "") && slices.Contains(r.Acts, Delete) {
		if old, err := s.d.Q.AskDeniedSince(ctx, db.AskDeniedSinceParams{Caller: c.Key, Bind: b, Since: now.Add(-NoHolds).Unix()}); err == nil {
			return askOf(old), nil
		}
	}
	return s.ask(ctx, c, r, b, now)
}

// Answered is what the owner already said to this very request, for the run or chat that goes on. It asks nothing.
func (s *Service) Answered(ctx context.Context, c Caller, r Request) (Ask, bool) {
	r, err := clean(r)
	if err != nil || c.Key == "" {
		return Ask{}, false
	}
	s.policy.Lock()
	defer s.policy.Unlock()
	return s.before(ctx, c, r, bind(r), s.d.Now())
}

// before finds the owner's own answer to this very request. It is moved to its new run, or marked used, so it counts once.
func (s *Service) before(ctx context.Context, c Caller, r Request, b string, now time.Time) (Ask, bool) {
	kind := r.Kind
	since := now.Add(-Fresh).Unix()
	if kind == KindQuestion {
		since = now.Add(-freshAnswer).Unix()
	}
	if c.Run != "" {
		if r.Once {
			old, err := s.d.Q.AskAnsweredIn(ctx, db.AskAnsweredInParams{Caller: c.Key, Run: c.Run, Bind: b, Since: since})
			if err == nil && old.Status == StatusDenied {
				return askOf(old), true
			}
		}
		if c.After == "" {
			return Ask{}, false
		}
		old, err := s.d.Q.AskAnsweredIn(ctx, db.AskAnsweredInParams{Caller: c.Key, Run: c.After, Bind: b, Since: since})
		if err != nil {
			// The approval this run's predecessor gave itself is asked for again, and must not count twice against the day's limit.
			_ = s.d.Q.AskRetireAuto(ctx, db.AskRetireAutoParams{Caller: c.Key, Run: c.After, Bind: b})
			return Ask{}, false
		}
		if n, err := s.d.Q.AskAdopt(ctx, db.AskAdoptParams{Run: c.Run, ID: old.ID, After: c.After}); err != nil || n != 1 {
			return Ask{}, false
		}
		if r.Once && old.Status == StatusAllowed {
			if n, err := s.d.Q.AskUse(ctx, old.ID); err != nil || n != 1 {
				return Ask{}, false
			}
		}
		old.Run = c.Run
		return askOf(old), true
	}
	if kind == KindQuestion {
		return Ask{}, false
	}
	once := int64(0)
	if r.Once {
		once = 1
	}
	old, err := s.d.Q.AskAnsweredInChat(ctx, db.AskAnsweredInChatParams{Caller: c.Key, Chat: c.Chat, Once: once, Bind: b, Since: since})
	if err != nil {
		return Ask{}, false
	}
	if n, err := s.d.Q.AskUse(ctx, old.ID); err != nil || n != 1 {
		return Ask{}, false
	}
	return askOf(old), true
}

// affordable says whether a payment keeps to the owner's limits. Everything else does.
func (s *Service) affordable(ctx context.Context, r Request, now time.Time) (bool, error) {
	if r.Kind != KindPay {
		return true, nil
	}
	p := s.d.Policy(ctx)
	if !p.PaysAlone() || !r.Known || r.Currency != p.PayCurrency || r.Amount > units(p.PayLimit) {
		return false, nil
	}
	spent, err := s.d.Q.AskPaidSince(ctx, db.AskPaidSinceParams{Currency: r.Currency, ClosedAt: now.Add(-day).Unix()})
	if err != nil {
		return false, ErrStorage
	}
	return spent <= units(p.PayDayLimit)-r.Amount, nil
}

func units(n int64) int64 {
	if n > math.MaxInt64/currencyUnits {
		return math.MaxInt64
	}
	return n * currencyUnits
}

func (s *Service) auto(ctx context.Context, c Caller, r Request, b string, now time.Time) (Ask, error) {
	row := s.row(c, r, b, now)
	row.Status, row.Auto, row.ClosedAt = StatusAllowed, 1, now.Unix()
	if s.d.Q.AskInsert(ctx, row) != nil {
		return Ask{}, ErrStorage
	}
	a, err := s.get(ctx, row.ID)
	if err != nil {
		return Ask{}, err
	}
	s.record(ctx, a, r.Action)
	return a, nil
}

// Passed records something that went ahead by itself and needs no request of its own.
func (s *Service) Passed(ctx context.Context, c Caller, title, action string) {
	s.record(ctx, Ask{Kind: KindConfirm, Title: textcap.Line(title, MaxTitle), Who: textcap.Line(c.Label, 80), Caller: c.Key, Chat: c.Chat, Run: c.Run}, action)
}

func (s *Service) record(ctx context.Context, a Ask, action string) {
	ctx = context.WithoutCancel(ctx)
	now := s.d.Now()
	verb, target := "auto-approve", a.ID
	if a.Kind == KindPay {
		verb = "auto-pay"
	}
	if target == "" {
		target = action
	}
	s.audit(ctx, a.Caller, verb, auditTarget(target, a.Payment))
	l := inbox.LogLine{Key: "auto:" + a.Caller + ":" + now.Format(time.DateOnly), Sender: a.Who, Title: "Went ahead without asking: " + a.Who, Line: now.Format("15:04") + " " + a.Title, Chat: a.Chat}
	if a.Kind == KindPay {
		l.Key, l.Title, l.Line = "auto-pay:"+a.ID, "Paid without asking: "+money(a.Payment), a.Title
		if a.Run != "" {
			l.Line += " (run " + a.Run + ")"
		}
	}
	if err := s.d.Inbox.Record(ctx, l); err != nil {
		s.d.Log.Warn("an automatic approval could not be shown in the Inbox", "err", err)
	}
}

// auditTarget is made of what the audit keeps: ids, names and numbers, no free text.
func auditTarget(id string, p *askform.AskPayment) string {
	if p == nil {
		return id
	}
	if p.Amount == "" {
		return id + ":unknown"
	}
	return id + ":" + p.Amount + ":" + p.Currency
}

func money(p *askform.AskPayment) string {
	if p == nil {
		return ""
	}
	out := "unknown amount"
	if p.Amount != "" {
		out = p.Amount + " " + p.Currency
	}
	if p.To != "" {
		out += " to " + p.To
	}
	return out
}

func (s *Service) audit(ctx context.Context, actor, action, target string) {
	if s.d.Audit != nil {
		s.d.Audit(ctx, actor, action, target)
	}
}

func (s *Service) room(ctx context.Context, c Caller, now time.Time) error {
	full := false
	if c.List != "" {
		n, err := s.d.Q.AskPendingOutside(ctx, db.AskPendingOutsideParams{List: c.List, Now: now.Unix()})
		if err != nil {
			return ErrStorage
		}
		full = n.Own >= maxPendingOfList || n.Every >= maxPendingOutside
	} else {
		n, err := s.d.Q.AskPendingOf(ctx, db.AskPendingOfParams{Caller: c.Key, ExpiresAt: now.Unix()})
		if err != nil {
			return ErrStorage
		}
		full = n >= maxPendingOf
	}
	if full {
		return ErrFull
	}
	return nil
}

func factsOf(r Request) inbox.Facts {
	f := inbox.Facts{Effect: r.Effect, To: r.To, Quote: r.Quote}
	switch {
	case r.Kind == KindQuestion:
	case r.Kind == KindPay:
		f.Warning = inbox.WarnPays
	case slices.Contains(r.Acts, Delete):
		f.Warning = inbox.WarnDeletes
	case slices.Contains(r.Acts, Pay):
		f.Warning = inbox.WarnPays
	case slices.Contains(r.Acts, Send):
		f.Warning = inbox.WarnSends
	}
	return f
}

// limits adds what agents may pay without the owner, while they may.
func (s *Service) limits(ctx context.Context, p *askform.AskPayment) *askform.AskPayment {
	if p == nil {
		return nil
	}
	p.Unknown = p.Amount == ""
	pol := s.d.Policy(ctx)
	if !pol.PaysAlone() {
		return p
	}
	p.Limit, p.DayLimit, p.LimitCurrency = strconv.FormatInt(pol.PayLimit, 10), strconv.FormatInt(pol.PayDayLimit, 10), pol.PayCurrency
	if spent, err := s.d.Q.AskPaidSince(ctx, db.AskPaidSinceParams{Currency: pol.PayCurrency, ClosedAt: s.d.Now().Add(-day).Unix()}); err == nil {
		p.Spent = askform.FormatAmount(spent)
	}
	return p
}

func (s *Service) ask(ctx context.Context, c Caller, r Request, b string, now time.Time) (Ask, error) {
	older := s.older(ctx, c, r, b)
	if len(older) == 0 {
		if err := s.room(ctx, c, now); err != nil {
			return Ask{}, err
		}
	}
	row := s.row(c, r, b, now)
	ttl := time.Unix(row.ExpiresAt, 0).Sub(now)
	facts := factsOf(r)
	var err error
	if r.Kind == KindQuestion {
		row.Item, err = s.d.Inbox.Ask(ctx, inbox.QuestionRequest{
			Asker: Asker, Ref: row.ID, Sender: row.Who, SenderKey: "agent:" + c.Key, Title: r.Title, Body: r.Body, Details: r.Details,
			Options: r.Options, AllowText: len(r.Options) == 0 && len(r.Fields) == 0, Fields: r.Fields, TTL: ttl, Chat: c.Chat, TaskID: r.Task, Facts: facts,
		})
	} else {
		var t inbox.Ticket
		t, err = s.d.Inbox.RequestApproval(ctx, inbox.ApprovalRequest{
			Asker: Asker, Ref: row.ID, Sender: row.Who, SenderKey: "agent:" + c.Key, Title: r.Title, Body: r.Body, Details: r.Details, TTL: ttl, Chat: c.Chat, GrantKey: r.Grant, Limit: r.Limit, TaskID: r.Task, Facts: facts,
			Payment: s.limits(ctx, askOf(db.OwnerAsk{Kind: r.Kind, Known: row.Known, Amount: row.Amount, Currency: row.Currency, Recipient: row.Recipient}).Payment),
		})
		row.Item = t.ID
	}
	switch {
	case errors.Is(err, inbox.ErrFull):
		return Ask{}, ErrFull
	case errors.Is(err, inbox.ErrInvalid):
		return Ask{}, ErrInvalid
	case err != nil:
		return Ask{}, ErrStorage
	}
	if s.d.Q.AskInsert(ctx, row) != nil {
		_ = s.d.Inbox.Withdraw(context.WithoutCancel(ctx), row.Item)
		return Ask{}, ErrStorage
	}
	ctx = context.WithoutCancel(ctx)
	for _, o := range older {
		_ = s.d.Inbox.AskedAgain(ctx, o.Item)
	}
	return s.get(ctx, row.ID)
}

// older are the open questions of earlier runs of the task that this one takes the place of: all of them, or for runs
// that events start only those with the same words.
func (s *Service) older(ctx context.Context, c Caller, r Request, b string) []db.OwnerAsk {
	if r.Kind != KindQuestion || r.Task == "" || c.Run != "" || c.Chat == "" {
		return nil
	}
	rows, err := s.d.Q.AskPendingOfTask(ctx, db.AskPendingOfTaskParams{Task: r.Task, Caller: c.Key, Chat: c.Chat})
	if err != nil {
		return nil
	}
	if r.EachRun {
		rows = slices.DeleteFunc(rows, func(o db.OwnerAsk) bool { return o.Bind != b })
	}
	return rows
}

func (s *Service) get(ctx context.Context, id string) (Ask, error) {
	r, err := s.d.Q.AskGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Ask{}, ErrNotFound
	}
	if err != nil {
		return Ask{}, ErrStorage
	}
	return askOf(r), nil
}

func (s *Service) Get(ctx context.Context, id string) (Ask, error) { return s.get(ctx, id) }

// Own is a request this caller made itself, in the same chat.
func (s *Service) Own(ctx context.Context, c Caller, id string) (Ask, error) {
	a, err := s.get(ctx, id)
	if err != nil {
		return Ask{}, err
	}
	if a.Run != "" || a.Caller != c.Key || a.Chat != c.Chat {
		return Ask{}, ErrNotFound
	}
	return a, nil
}

// Wait answers the request once the owner did, or as it is after max.
func (s *Service) Wait(ctx context.Context, id string, max time.Duration) (Ask, error) {
	t := time.NewTimer(max)
	defer t.Stop()
	for {
		s.mu.Lock()
		wake := s.wake
		s.mu.Unlock()
		a, err := s.get(ctx, id)
		if err != nil || a.Status != StatusPending || max <= 0 {
			return a, err
		}
		select {
		case <-ctx.Done():
			return a, ctx.Err()
		case <-t.C:
			return a, nil
		case <-wake:
		}
	}
}

// FirstWait is true once for an open request. A chat does not wait again: it goes on by itself after the answer.
func (s *Service) FirstWait(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waited[id] {
		return false
	}
	s.waited[id] = true
	return true
}

// Withdraw takes a pending request back from the owner, because what asked for it ended.
func (s *Service) Withdraw(ctx context.Context, id string) {
	if a, err := s.get(ctx, id); err == nil && a.Status == StatusPending && a.Item != "" {
		_ = s.d.Inbox.TakeBack(ctx, a.Item, "Whoever asked no longer waits.")
	}
}

// takeBack closes a request whose answer can reach nobody, and tells nobody but the owner.
func (s *Service) takeBack(ctx context.Context, a Ask, why string) {
	ctx = context.WithoutCancel(ctx)
	_, _ = s.d.Q.AskTold(ctx, a.ID)
	if a.Item != "" && s.d.Inbox.TakeBack(ctx, a.Item, why) == nil {
		return
	}
	if s.settle(ctx, a.ID, StatusExpired, "") == nil {
		s.d.Inbox.Report(ctx, a.Item, inbox.InboxResult{State: inbox.ResultNothing, Reason: why})
	}
}

// EndRun takes back what a run that ended still asks. A yes it never used says that it changed nothing.
func (s *Service) EndRun(ctx context.Context, run, why string) {
	for _, a := range s.OfRun(ctx, run) {
		switch {
		case a.Status == StatusPending:
			s.takeBack(ctx, a, why)
		case (a.Status == StatusAllowed || a.Status == StatusAnswered) && !a.Auto && s.Tell(ctx, a.ID):
			s.Nothing(ctx, a.ID, why)
		}
	}
}

// Nothing says on the request why its answer changed nothing.
func (s *Service) Nothing(ctx context.Context, id, why string) {
	if a, err := s.get(ctx, id); err == nil && a.Item != "" {
		s.d.Inbox.Report(ctx, a.Item, inbox.InboxResult{State: inbox.ResultNothing, Reason: why})
	}
}

// EndGone takes back every request whose asker is gone.
func (s *Service) EndGone(ctx context.Context) {
	if s.d.Ended == nil {
		return
	}
	rows, err := s.d.Q.AskPendingAll(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if why := s.d.Ended(ctx, r.Run, r.Chat, r.Caller); why != "" {
			s.takeBack(ctx, askOf(r), why)
		}
	}
}

// EndAbout takes back every request with such a title, because the owner did the thing themselves or decided otherwise.
func (s *Service) EndAbout(ctx context.Context, about func(title string) bool, why string) {
	rows, err := s.d.Q.AskPendingAll(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if about(r.Title) {
			s.takeBack(ctx, askOf(r), why)
		}
	}
}

// OfRun are the requests of one skill run, newest first.
func (s *Service) OfRun(ctx context.Context, run string) []Ask {
	if run == "" {
		return nil
	}
	rows, err := s.d.Q.AskOfRun(ctx, run)
	if err != nil {
		return nil
	}
	out := make([]Ask, 0, len(rows))
	for _, r := range rows {
		out = append(out, askOf(r))
	}
	return out
}

// Tell is true for the one caller that passes the outcome on.
func (s *Service) Tell(ctx context.Context, id string) bool {
	n, err := s.d.Q.AskTold(ctx, id)
	return err == nil && n == 1
}

// Waiting says whether a chat nobody watches waits for the owner.
func (s *Service) Waiting(ctx context.Context, chat string) bool {
	n, err := s.d.Q.AskWaitingChat(ctx, db.AskWaitingChatParams{Chat: chat, ExpiresAt: s.d.Now().Unix()})
	return err == nil && n > 0 && chat != ""
}

// Unread says whether the owner answered a question of a chat that has not gone on with the answer yet.
func (s *Service) Unread(ctx context.Context, chat string) bool {
	return slices.ContainsFunc(s.Untold(ctx), func(a Ask) bool {
		return a.Chat == chat && (a.Status == StatusAnswered || a.Status == StatusDenied)
	})
}

// EndChat takes the answers a stopped chat has not read, so that none of them reaches what the owner writes there next.
func (s *Service) EndChat(ctx context.Context, chat, why string) {
	for _, a := range s.Untold(ctx) {
		if a.Chat == chat && s.Tell(ctx, a.ID) && a.Status != StatusExpired && a.Status != StatusDenied {
			s.Nothing(ctx, a.ID, why)
		}
	}
}

// Untold are the answers whose chats were not told yet, after a restart.
func (s *Service) Untold(ctx context.Context) []Ask {
	now := s.d.Now()
	rows, err := s.d.Q.AskUntoldChats(ctx, db.AskUntoldChatsParams{Since: now.Add(-Fresh).Unix(), Questions: now.Add(-freshAnswer).Unix()})
	if err != nil {
		return nil
	}
	out := make([]Ask, 0, len(rows))
	for _, r := range rows {
		out = append(out, askOf(r))
	}
	return out
}

// Resolved takes the owner's answer from the Inbox, whichever way it got there.
func (s *Service) Resolved(ctx context.Context, r inbox.Resolution) error {
	status := StatusExpired
	switch r.Decision {
	case inbox.AllowOnce, inbox.AllowAlways:
		status = StatusAllowed
	case inbox.Answered:
		status = StatusAnswered
	case inbox.Deny:
		status = StatusDenied
	}
	ctx = context.WithoutCancel(ctx)
	if _, err := s.get(ctx, r.Ref); errors.Is(err, ErrNotFound) && status != StatusExpired {
		// The card is up a moment before its request is stored, and this lock is held until it is.
		s.policy.Lock()
		s.policy.Unlock() //nolint:staticcheck // Only waits.
	}
	ended := s.d.EndedNow
	if status == StatusDenied {
		ended = s.d.Ended
	}
	if status != StatusExpired && ended != nil {
		if a, err := s.get(ctx, r.Ref); err == nil && a.Status == StatusPending {
			if why := ended(ctx, a.Run, a.Chat, a.Caller); why != "" {
				_, _ = s.d.Q.AskTold(ctx, a.ID)
				_ = s.settle(ctx, a.ID, StatusExpired, "")
				return &inbox.NothingError{Why: why}
			}
		}
	}
	if r.Again {
		_, _ = s.d.Q.AskTold(ctx, r.Ref)
	}
	err := s.settle(ctx, r.Ref, status, r.Answer)
	if errors.Is(err, ErrStorage) {
		s.d.Log.Warn("an answer of the owner waits for the next sweep", "ask", r.Ref)
		return nil
	}
	return err
}

// Extend lets a pending request wait for the owner until then; the Inbox decides how long.
func (s *Service) Extend(ctx context.Context, id string, until time.Time) error {
	n, err := s.d.Q.AskExtend(ctx, db.AskExtendParams{Until: until.Unix(), ID: id})
	if err != nil {
		return ErrStorage
	}
	if n == 1 {
		return nil
	}
	a, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	if a.Status != StatusPending {
		return ErrClosed
	}
	return nil
}

func (s *Service) settle(ctx context.Context, id, status, answer string) error {
	a, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	if a.Kind == KindQuestion && status == StatusAllowed || a.Kind != KindQuestion && status == StatusAnswered {
		return ErrInvalid
	}
	n, err := s.d.Q.AskClose(ctx, db.AskCloseParams{Status: status, Answer: answer, Now: s.d.Now().Unix(), ID: id})
	if err != nil {
		return ErrStorage
	}
	if n != 1 {
		if now, err := s.get(ctx, id); err != nil || now.Status != status {
			return ErrClosed
		}
		return nil
	}
	a.Status, a.Answer = status, answer
	s.publish(ctx, a)
	return nil
}

// publish wakes whoever waits for the request and tells those that go on after it.
func (s *Service) publish(ctx context.Context, a Ask) {
	closed := s.wakeUp(a.ID)
	for _, f := range closed {
		f(ctx, a)
	}
}

func (s *Service) wakeUp(id string) []func(ctx context.Context, a Ask) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.codes, id)
	delete(s.waited, id)
	close(s.wake)
	s.wake = make(chan struct{})
	return s.closed
}

// byRule says whether a changed answer closed the item. A tap of the owner leaves their decision on it.
func byRule(it inbox.InboxItem) bool {
	return it.Answer == "" && (it.Status == inbox.StatusAllowed || it.Status == inbox.StatusDenied)
}

// Sweep settles what the Inbox already closed, such as an answer given right before the server stopped, and forgets old requests.
func (s *Service) Sweep(ctx context.Context) {
	now := s.d.Now()
	rows, err := s.d.Q.AskPendingAll(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		// A changed answer closes the item and then the request under this lock, and what it closes is no answer of the owner.
		s.policy.Lock()
		it, err := s.d.Inbox.Get(ctx, r.Item)
		s.policy.Unlock()
		switch {
		case errors.Is(err, inbox.ErrNotFound):
			_ = s.settle(ctx, r.ID, StatusExpired, "")
		case err != nil:
		case it.Status == inbox.StatusPending && r.ExpiresAt <= now.Unix():
			_ = s.d.Inbox.Withdraw(ctx, r.Item)
		case byRule(it):
			n, err := s.d.Q.AskFollow(ctx, db.AskFollowParams{Status: it.Status, Now: now.Unix(), ID: r.ID})
			if err == nil && n == 1 {
				a := askOf(r)
				a.Status = it.Status
				s.publish(ctx, a)
			}
		case it.Status != inbox.StatusPending:
			answer := ""
			if it.Status == inbox.StatusAnswered {
				answer = it.Answer
			}
			_ = s.settle(ctx, r.ID, it.Status, answer)
		}
	}
	_ = s.d.Q.AskPrune(ctx, now.Add(-keep).Unix())
}
