package numbers

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound = errors.New("numbers: not found")
	ErrInvalid  = errors.New("numbers: invalid input")
	ErrFull     = errors.New("numbers: too many services")
	ErrNoSMS    = errors.New("numbers: this line cannot send SMS")
	// ErrEmergency is a number nobody may write to by accident: emergency services take calls from a real phone.
	ErrEmergency = errors.New("numbers: this is an emergency number, and Popcan does not write to those")
	ErrSend      = errors.New("numbers: the provider did not take the message")
	// ErrUnsure: nobody knows whether the message left.
	ErrUnsure       = errors.New("numbers: the message may have been sent")
	ErrProvider     = errors.New("numbers: the provider refused the credentials")
	ErrHookUnknown  = errors.New("numbers: unknown hook")
	ErrHookAuth     = errors.New("numbers: hook signature rejected")
	ErrHookBad      = errors.New("numbers: malformed hook")
	ErrForbidden    = errors.New("numbers: not allowed for this caller")
	ErrPaused       = errors.New("numbers: the monthly spending limit is reached")
	ErrRelease      = errors.New("numbers: the provider did not release the number")
	ErrConfirm      = errors.New("numbers: the typed number does not match")
	ErrNoAgent      = errors.New("numbers: the built-in agent is not available")
	ErrDraft        = errors.New("numbers: the agent wrote no draft")
	ErrPriceUnknown = errors.New("numbers: the price of an SMS on this service is not known yet")
	ErrPartial      = errors.New("numbers: only part of the message was sent")
	ErrResending    = errors.New("numbers: the message is being sent again")
	ErrTooMany      = errors.New("numbers: too many messages wait for approval")
	// ErrLong is a text the service of this line does not take whole.
	ErrLong = errors.New("numbers: the text is too long for this line")
)

const (
	MaxAccounts    = 20
	MaxMessages    = 100000
	threadMessages = 200
	// MaxBlocked is how many messages of blocked numbers and likely spam are kept; the oldest go first.
	MaxBlocked  = 1000
	readerName  = "Numbers"
	HookPath    = "/api/v1/hooks/numbers/"
	pollBack    = 24 * time.Hour
	errAuth     = "auth"
	errConnect  = "connect"
	errProvider = "provider"
	errSecret   = "secret"
)

// shortExtension is a number of the owner's own SIP server that is too short for a phone number.
var shortExtension = regexp.MustCompile(`^[0-9]{1,2}$`)

var accents = []string{"primary", "ok", "warn", "danger", "agent", "brand"}

type NumbersAccountInput struct {
	Provider  string `json:"provider" enum:"zadarma,twilio,telnyx,vonage,plivo"`
	Name      string `json:"name" maxLength:"100"`
	Account   string `json:"account,omitempty" maxLength:"200"`
	Secret    string `json:"secret,omitempty" maxLength:"4096"`
	PublicKey string `json:"publicKey,omitempty" maxLength:"200"`
	SigSecret string `json:"signatureSecret,omitempty" maxLength:"200"`
}

type NumbersAccount struct {
	ID        string `json:"id"`
	Provider  string `json:"provider" enum:"zadarma,twilio,telnyx,vonage,plivo,fritzbox,sip"`
	Name      string `json:"name"`
	Account   string `json:"account,omitempty"`
	HasSecret bool   `json:"hasSecret"`
	PublicKey string `json:"publicKey,omitempty"`
	HookPath  string `json:"hookPath"`
	SignsURL  bool   `json:"signsUrl"`
	Polls     bool   `json:"polls"`
	Calls     bool   `json:"calls"`
	Releases  bool   `json:"releases"`
	HookAt    int64  `json:"hookAt,omitempty" doc:"When the provider last called the webhook, to about an hour; missing until it did"`
	Error     string `json:"error,omitempty" enum:"auth,connect,provider,secret"`
	CheckedAt int64  `json:"checkedAt"`
	Created   int64  `json:"created"`
}

type NumbersLine struct {
	ID       string   `json:"id"`
	Account  string   `json:"account"`
	Provider string   `json:"provider" enum:"zadarma,twilio,telnyx,vonage,plivo,fritzbox,sip"`
	Number   string   `json:"number"`
	Label    string   `json:"label"`
	Accent   string   `json:"accent" enum:"primary,ok,warn,danger,agent,brand"`
	Caps     []string `json:"caps"`
	Enabled  bool     `json:"enabled"`
	SMS      bool     `json:"sms"`
	PolledAt int64    `json:"polledAt"`
	Created  int64    `json:"created"`
}

type NumbersLineInput struct {
	Label   string `json:"label" maxLength:"60"`
	Accent  string `json:"accent,omitempty" enum:"primary,ok,warn,danger,agent,brand"`
	Enabled bool   `json:"enabled"`
	SMS     *bool  `json:"sms,omitempty"`
}

type NumbersOverview struct {
	Accounts   []NumbersAccount `json:"accounts"`
	Lines      []NumbersLine    `json:"lines"`
	Unread     int              `json:"unread" doc:"SMS not read, missed calls and voicemail not seen"`
	Threads    int              `json:"threads"`
	Blocked    []string         `json:"blocked"`
	Paused     bool             `json:"paused"`
	SignupLine string           `json:"signupLine,omitempty"`
	HookOrigin string           `json:"hookOrigin,omitempty"`
	HomeBoxes  bool             `json:"homeBoxes" doc:"A box in the home network can be connected"`
}

type SmsThread struct {
	ID       string `json:"id"`
	Line     string `json:"line"`
	Peer     string `json:"peer"`
	Name     string `json:"name,omitempty"`
	LastText string `json:"lastText"`
	LastDir  string `json:"lastDir" enum:"in,out"`
	LastAt   int64  `json:"lastAt"`
	Unread   int    `json:"unread"`
	HasCode  bool   `json:"hasCode"`
	Lure     bool   `json:"lure"`
	Blocked  bool   `json:"blocked"`
}

type SmsThreadList struct {
	Items []SmsThread `json:"items"`
	Next  string      `json:"next,omitempty"`
}

type SmsMessage struct {
	ID        string `json:"id"`
	Direction string `json:"direction" enum:"in,out"`
	Text      string `json:"text"`
	Code      string `json:"code,omitempty"`
	Lure      bool   `json:"lure"`
	Blocked   bool   `json:"blocked"`
	Reason    string `json:"blockedReason,omitempty" enum:"blocked,spam"`
	Source    string `json:"source" enum:"hook,poll,sent"`
	Status    string `json:"status,omitempty" enum:"failed,partial,unsure"`
	At        int64  `json:"at"`

	Parts []string `json:"parts,omitempty" enum:"sent,unsure,stayed" doc:"What became of each SMS of a text that went as several, in their order"`
}

type SmsThreadDetail struct {
	SmsThread
	Messages []SmsMessage `json:"messages"`
}

type NumbersCall struct {
	ID        string `json:"id"`
	Line      string `json:"line"`
	Peer      string `json:"peer"`
	Name      string `json:"name,omitempty"`
	Direction string `json:"direction" enum:"in,out"`
	Status    string `json:"status" enum:"ringing,answered,completed,missed,busy,failed"`
	Duration  int    `json:"duration"`
	Blocked   bool   `json:"blocked"`
	At        int64  `json:"at"`
}

type SmsSendResult struct {
	Status   string           `json:"status" enum:"sent,pending"`
	Thread   *SmsThreadDetail `json:"thread,omitempty"`
	Approval string           `json:"approval,omitempty"`
	Note     string           `json:"note,omitempty" doc:"Why the message waits for the owner, when a sending limit stopped it"`
}

type SmsSendInput struct {
	Line string `json:"line" maxLength:"40"`
	To   string `json:"to" maxLength:"64"`
	Text string `json:"text" maxLength:"1600"`

	Replace string `json:"replace,omitempty" maxLength:"64" doc:"The id of a message to the same number that did not go out whole; this one takes its place, sent or not. For the owner's session only"`
}

type Settings interface {
	Get(ctx context.Context, key string) string
}

type Approvals interface {
	RequestApproval(ctx context.Context, r inbox.ApprovalRequest) (inbox.Ticket, error)
	Post(ctx context.Context, m inbox.Message) (string, error)
	Report(ctx context.Context, id string, res inbox.InboxResult)
}

type Drafter interface {
	Draft(ctx context.Context, system, prompt string) (string, error)
}

type Options struct {
	Store     *store.Store
	Secrets   secrets.Store
	Providers []telephony.Provider
	Settings  Settings
	Approvals Approvals
	// Gate decides what agents send without asking, and counts it. Without one everything waits for the owner.
	Gate    sendlimits.Gate
	Drafter Drafter
	// HomeBoxes says that a box in the home network can be set up.
	HomeBoxes bool
	Now       func() time.Time
	Log       *slog.Logger
}

type Service struct {
	st        *store.Store
	secrets   secrets.Store
	providers map[string]telephony.Provider
	settings  Settings
	approvals Approvals
	gate      sendlimits.Gate
	drafter   Drafter
	now       func() time.Time
	log       *slog.Logger
	onNew     func(ctx context.Context, m NewSMS)
	onGone    func(ctx context.Context)
	onDrop    func(ctx context.Context, sip string) error
	onDropBox func(ctx context.Context, account string) (left int)
	homeBoxes bool
	sendMu    sync.Mutex
	resending map[string]bool
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = store.NopLogger()
	}
	ps := map[string]telephony.Provider{}
	for _, p := range o.Providers {
		ps[p.Kind()] = p
	}
	return &Service{homeBoxes: o.HomeBoxes, resending: map[string]bool{}, st: o.Store, secrets: o.Secrets, providers: ps, settings: o.Settings, approvals: o.Approvals, gate: cmp.Or[sendlimits.Gate](o.Gate, sendlimits.Closed{}), drafter: o.Drafter, now: o.Now, log: o.Log}
}

// NewSMS is an inbound text just stored, for signals.
type NewSMS struct {
	ID     string
	Line   string
	Number string
	From   string
	Text   string
	Code   string
	Lure   bool
	At     time.Time
}

func (s *Service) OnNew(f func(ctx context.Context, m NewSMS)) { s.onNew = f }

// OnLinesGone is told after lines were deleted together with their calls.
func (s *Service) OnLinesGone(f func(ctx context.Context)) { s.onGone = f }

// OnDropSIP removes a SIP account when its provider is disconnected together with it.
func (s *Service) OnDropSIP(f func(ctx context.Context, sip string) error) { s.onDrop = f }

// OnDropBox is told before a box in the home network is disconnected, while its telephones can still call. It answers
// how many telephones stay on the box.
func (s *Service) OnDropBox(f func(ctx context.Context, account string) (left int)) { s.onDropBox = f }

func (s *Service) linesGone(ctx context.Context, numbers ...string) {
	if err := s.forgetTraces(ctx, s.st.Q); err != nil {
		s.log.Warn("codes of deleted messages not deleted")
	}
	for _, n := range numbers {
		if err := inbox.ForgetLine(ctx, s.st.Q, n, s.now()); err != nil {
			s.log.Warn("text of deleted messages stays in the requests to send them")
		}
	}
	if s.onGone != nil {
		s.onGone(context.WithoutCancel(ctx))
	}
}

// forgetTraces takes what was made of deleted messages and calls: their codes and their messages in Inbox.
func (s *Service) forgetTraces(ctx context.Context, q *db.Queries) error {
	if err := q.SignalsForget(ctx); err != nil {
		return err
	}
	return inbox.CloseEvents(ctx, q, "", s.now())
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) toAccount(r db.TelAccount) NumbersAccount {
	p := s.providers[r.Provider]
	_, polls := p.(telephony.Poller)
	_, calls := p.(telephony.CallLister)
	_, releases := p.(telephony.Releaser)
	a := NumbersAccount{
		ID: r.ID, Provider: r.Provider, Name: r.Name, Account: r.Account, HasSecret: r.SecretID != "",
		HookPath: HookPath + r.HookID, SignsURL: signsURL[r.Provider], Polls: polls, Calls: calls, Releases: releases,
		HookAt: r.HookAt, Error: r.Error, CheckedAt: r.CheckedAt, Created: r.CreatedAt,
	}
	if r.Provider == "telnyx" {
		a.PublicKey = r.PublicKey
	}
	return a
}

func toLine(r db.TelLine, provider string) NumbersLine {
	l := NumbersLine{ID: r.ID, Account: r.AccountID, Provider: provider, Number: r.Number, Label: r.Label, Accent: r.Accent, Caps: []string{}, Enabled: r.Enabled == 1, SMS: r.Sms == 1, PolledAt: r.PolledAt, Created: r.CreatedAt}
	_ = json.Unmarshal([]byte(r.Caps), &l.Caps)
	return l
}

func (s *Service) Overview(ctx context.Context) (NumbersOverview, error) {
	accs, err := s.st.Q.TelAccountList(ctx)
	if err != nil {
		return NumbersOverview{}, err
	}
	lines, err := s.st.Q.TelLineList(ctx)
	if err != nil {
		return NumbersOverview{}, err
	}
	out := NumbersOverview{Accounts: make([]NumbersAccount, 0, len(accs)), Lines: make([]NumbersLine, 0, len(lines)), Blocked: []string{}, HomeBoxes: s.homeBoxes}
	prov := map[string]string{}
	for _, a := range accs {
		out.Accounts = append(out.Accounts, s.toAccount(a))
		prov[a.ID] = a.Provider
	}
	for _, l := range lines {
		out.Lines = append(out.Lines, toLine(l, prov[l.AccountID]))
	}
	out.Unread = s.Unread(ctx)
	n, _ := s.st.Q.TelThreadCount(ctx)
	out.Threads = int(n)
	if b, err := s.st.Q.TelBlockedList(ctx); err == nil {
		out.Blocked = b
	}
	out.Paused = s.paused(ctx)
	if sl := s.setting(ctx, KeySignupLine); sl != "" && slices.ContainsFunc(out.Lines, func(l NumbersLine) bool { return l.ID == sl }) {
		out.SignupLine = sl
	}
	return out, nil
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func validKey(k string) bool {
	b, err := base64.StdEncoding.DecodeString(k)
	return err == nil && len(b) == 32
}

func (s *Service) cleanAccount(in NumbersAccountInput, creating bool) (NumbersAccountInput, error) {
	in.Name = textcap.Line(in.Name, 100)
	in.Account = textcap.Line(in.Account, 200)
	in.PublicKey = strings.TrimSpace(in.PublicKey)
	in.SigSecret = strings.TrimSpace(in.SigSecret)
	if _, ok := s.providers[in.Provider]; !ok || in.Name == "" || in.Provider == fritzbox.Kind {
		return in, ErrInvalid
	}
	switch in.Provider {
	case "zadarma", "twilio", "plivo":
		if in.Account == "" {
			return in, ErrInvalid
		}
		in.PublicKey = ""
	case "vonage":
		if in.Account == "" || (creating && in.SigSecret == "") || strings.ContainsAny(in.SigSecret, "\r\n") || strings.ContainsAny(in.Secret, "\r\n") {
			return in, ErrInvalid
		}
		in.PublicKey = ""
	case "telnyx":
		in.Account = ""
		if !validKey(in.PublicKey) {
			return in, ErrInvalid
		}
	}
	return in, nil
}

func (s *Service) creds(ctx context.Context, r db.TelAccount) (telephony.Credentials, error) {
	sec, err := s.secrets.Value(ctx, r.SecretID, readerName)
	if err != nil {
		return telephony.Credentials{}, err
	}
	c := telephony.Credentials{Account: r.Account, Secret: sec, Key: r.PublicKey}
	if r.Provider == "vonage" {
		c.Secret, c.Key = splitVonage(sec)
	}
	if r.Provider == fritzbox.Kind {
		b, err := s.st.Q.TelBoxGet(ctx, r.ID)
		if err != nil {
			return telephony.Credentials{}, err
		}
		c.Host, c.Key, c.Plain = b.Address, b.Certificate, b.Plain == 1
	}
	return c, nil
}

func splitVonage(sec string) (secret, sigSecret string) {
	secret, sigSecret, _ = strings.Cut(strings.ReplaceAll(sec, "\r", ""), "\n")
	sigSecret, _, _ = strings.Cut(strings.TrimLeft(sigSecret, "\n"), "\n")
	return strings.TrimSpace(secret), strings.TrimSpace(sigSecret)
}

func storedSecret(in NumbersAccountInput) string {
	if in.Provider == "vonage" {
		return in.Secret + "\n" + in.SigSecret
	}
	return in.Secret
}

func errCode(err error) string {
	switch {
	case errors.Is(err, telephony.ErrAuth):
		return errAuth
	case errors.Is(err, telephony.ErrConnect):
		return errConnect
	case errors.Is(err, secrets.ErrNotFound), errors.Is(err, secrets.ErrUnavailable):
		return errSecret
	}
	return errProvider
}

func (s *Service) Connect(ctx context.Context, in NumbersAccountInput) (NumbersAccount, error) {
	in, err := s.cleanAccount(in, true)
	if err != nil {
		return NumbersAccount{}, err
	}
	if in.Secret == "" {
		return NumbersAccount{}, ErrInvalid
	}
	if n, _ := s.st.Q.TelAccountCount(ctx); n >= MaxAccounts {
		return NumbersAccount{}, ErrFull
	}
	p := s.providers[in.Provider]
	key := in.PublicKey
	if in.Provider == "vonage" {
		key = in.SigSecret
	}
	nums, err := p.Numbers(ctx, telephony.Credentials{Account: in.Account, Secret: in.Secret, Key: key})
	if err != nil {
		s.log.Warn("numbers connect failed", "provider", in.Provider, "error", errCode(err))
		return NumbersAccount{}, ErrProvider
	}
	secID, err := s.secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "Numbers · " + in.Name, Username: in.Account, Value: storedSecret(in), Note: "Used by Popcan Numbers (" + in.Provider + ")"})
	if err != nil {
		return NumbersAccount{}, err
	}
	id := ids.New("ta_")
	now := s.now().Unix()
	if err := s.st.Q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: id, Provider: in.Provider, Name: in.Name, Account: in.Account, SecretID: secID, PublicKey: in.PublicKey, HookID: randomToken(), CreatedAt: now}); err != nil {
		_ = s.secrets.Delete(ctx, secID)
		return NumbersAccount{}, err
	}
	if err := s.storeNumbers(ctx, id, nums); err != nil {
		return NumbersAccount{}, err
	}
	_ = s.st.Q.TelAccountSetError(ctx, db.TelAccountSetErrorParams{Error: "", CheckedAt: now, ID: id})
	s.log.Info("numbers service connected", "account", id, "provider", in.Provider, "lines", len(nums))
	return s.Account(ctx, id)
}

func (s *Service) storeNumbers(ctx context.Context, account string, nums []telephony.Number) error {
	existing, _ := s.st.Q.TelLineCount(ctx)
	unlinked, _ := s.st.Q.TelUnlinked(ctx, account)
	nums = slices.DeleteFunc(slices.Clone(nums), func(n telephony.Number) bool { return slices.Contains(unlinked, n.Number) })
	for i, n := range nums {
		if existing+int64(i) >= 200 {
			break
		}
		caps := make([]string, 0, len(n.Caps))
		for _, c := range n.Caps {
			caps = append(caps, string(c))
		}
		slices.Sort(caps)
		b, _ := json.Marshal(caps)
		if err := s.st.Q.TelLineUpsert(ctx, db.TelLineUpsertParams{
			ID: ids.New("tl_"), AccountID: account, Number: n.Number, RemoteID: n.RemoteID, Label: n.Number,
			Accent: accents[(int(existing)+i)%len(accents)], Caps: string(b), CreatedAt: s.now().Unix(),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Account(ctx context.Context, id string) (NumbersAccount, error) {
	r, err := s.st.Q.TelAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return NumbersAccount{}, ErrNotFound
	}
	if err != nil {
		return NumbersAccount{}, err
	}
	return s.toAccount(r), nil
}

func (s *Service) UpdateAccount(ctx context.Context, id string, in NumbersAccountInput) (NumbersAccount, error) {
	r, err := s.st.Q.TelAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return NumbersAccount{}, ErrNotFound
	}
	if err != nil {
		return NumbersAccount{}, err
	}
	in.Provider = r.Provider
	if in.Provider == "telnyx" && in.PublicKey == "" {
		in.PublicKey = r.PublicKey
	}
	if in, err = s.cleanAccount(in, false); err != nil {
		return NumbersAccount{}, err
	}
	secID := r.SecretID
	value := in.Secret
	if in.Provider == "vonage" && (in.Secret != "" || in.SigSecret != "") {
		cur, err := s.creds(ctx, r)
		if err != nil {
			return NumbersAccount{}, err
		}
		in.Secret, in.SigSecret = cmp.Or(in.Secret, cur.Secret), cmp.Or(in.SigSecret, cur.Key)
		value = storedSecret(in)
	}
	if _, err := s.secrets.Put(ctx, secID, secrets.Secret{Kind: secrets.KindKey, Name: "Numbers · " + in.Name, Username: in.Account, Value: value, Note: "Used by Popcan Numbers (" + in.Provider + ")"}); err != nil {
		return NumbersAccount{}, err
	}
	if err := s.st.Q.TelAccountUpdate(ctx, db.TelAccountUpdateParams{Name: in.Name, Account: in.Account, SecretID: secID, PublicKey: in.PublicKey, ID: id}); err != nil {
		return NumbersAccount{}, err
	}
	_, _ = s.Refresh(ctx, id)
	return s.Account(ctx, id)
}

func (s *Service) Refresh(ctx context.Context, id string) (NumbersAccount, error) {
	r, err := s.st.Q.TelAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return NumbersAccount{}, ErrNotFound
	}
	if err != nil {
		return NumbersAccount{}, err
	}
	p := s.providers[r.Provider]
	if p == nil {
		return s.Account(ctx, id)
	}
	now := s.now().Unix()
	cred, err := s.creds(ctx, r)
	var nums []telephony.Number
	if err == nil {
		nums, err = p.Numbers(ctx, cred)
	}
	if err != nil {
		_ = s.st.Q.TelAccountSetError(ctx, db.TelAccountSetErrorParams{Error: errCode(err), CheckedAt: now, ID: id})
		return s.Account(ctx, id)
	}
	if err := s.storeNumbers(ctx, id, nums); err != nil {
		return NumbersAccount{}, err
	}
	_ = s.st.Q.TelAccountSetError(ctx, db.TelAccountSetErrorParams{Error: "", CheckedAt: now, ID: id})
	s.refreshBalance(ctx, r)
	return s.Account(ctx, id)
}

// Disconnect removes a provider account with its lines, and with sip also the SIP accounts that carry their calls.
// It answers how many telephones of Popcan stay on a box in the home network.
func (s *Service) Disconnect(ctx context.Context, id string, sip bool) (left int, err error) {
	r, err := s.st.Q.TelAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if r.Provider == fritzbox.Kind {
		// A telephone of a box is of no use without it.
		sip = true
		if s.onDropBox != nil {
			left = s.onDropBox(ctx, id)
			ctx = context.WithoutCancel(ctx)
		}
	}
	var trunks []string
	if sip {
		if trunks, err = s.st.Q.CallTrunksOfAccount(ctx, id); err != nil {
			return left, err
		}
	}
	for _, t := range trunks {
		if s.onDrop == nil {
			return left, ErrInvalid
		}
		if err := s.onDrop(ctx, t); err != nil {
			return left, err
		}
	}
	lines, err := s.st.Q.TelLineList(ctx)
	if err != nil {
		return left, err
	}
	if _, err := s.st.Q.TelAccountDelete(ctx, id); err != nil {
		return left, err
	}
	if r.SecretID != "" {
		_ = s.secrets.Delete(ctx, r.SecretID)
	}
	var numbers []string
	for _, l := range lines {
		if l.AccountID == id {
			numbers = append(numbers, l.Number)
		}
	}
	s.linesGone(ctx, numbers...)
	s.log.Info("numbers service removed", "account", id)
	return left, nil
}

func (s *Service) UpdateLine(ctx context.Context, id string, in NumbersLineInput) (NumbersLine, error) {
	label := textcap.Line(in.Label, 60)
	accent := in.Accent
	if accent == "" {
		accent = "primary"
	}
	if label == "" || !slices.Contains(accents, accent) {
		return NumbersLine{}, ErrInvalid
	}
	n, err := s.st.Q.TelLineUpdate(ctx, db.TelLineUpdateParams{Label: label, Accent: accent, Enabled: b2i(in.Enabled), ID: id})
	if err != nil {
		return NumbersLine{}, err
	}
	if n == 0 {
		return NumbersLine{}, ErrNotFound
	}
	if in.SMS != nil {
		if _, err := s.st.Q.TelLineSetSMS(ctx, db.TelLineSetSMSParams{Sms: b2i(*in.SMS), ID: id}); err != nil {
			return NumbersLine{}, err
		}
	}
	return s.line(ctx, id)
}

func (s *Service) line(ctx context.Context, id string) (NumbersLine, error) {
	r, err := s.st.Q.TelLineGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return NumbersLine{}, ErrNotFound
	}
	if err != nil {
		return NumbersLine{}, err
	}
	a, err := s.st.Q.TelAccountGet(ctx, r.AccountID)
	if err != nil {
		return NumbersLine{}, err
	}
	return toLine(r, a.Provider), nil
}

func (s *Service) ingest(ctx context.Context, line db.TelLine, m telephony.Message, source string) (bool, error) {
	return s.ingestAs(ctx, line, m, storing{source: source})
}

// storing is how a message is kept; replaces is the id of the one it takes the place of.
type storing struct {
	source, status, replaces string
	// quiet is an old message: it is read already and nobody is told.
	quiet bool
}

func (s *Service) ingestAs(ctx context.Context, line db.TelLine, m telephony.Message, how storing) (bool, error) {
	peer := m.From
	if m.Direction == telephony.Out {
		peer = m.To
	}
	peer = telephony.Normalize(peer)
	if peer == "" {
		return false, ErrInvalid
	}
	text := textcap.Clean(m.Text, telephony.MaxText)
	reason := ""
	if m.Direction == telephony.In {
		n, err := s.st.Q.TelIsBlocked(ctx, peer)
		if err != nil {
			return false, err
		}
		if n > 0 {
			reason = BlockedByOwner
		}
	}
	at := m.At
	if at.IsZero() || at.After(s.now().Add(time.Hour)) {
		at = s.now()
	}
	code, lure := "", false
	if m.Direction == telephony.In {
		code, lure = msgscan.Code(text), msgscan.Lure(text)
	}
	if reason == "" && m.Direction == telephony.In && lure && s.setting(ctx, KeyBlockSpam) == "true" && !s.known(ctx, peer) {
		reason = BlockedAsSpam
	}
	dir := string(m.Direction)
	unread := b2i(m.Direction == telephony.In && reason == "" && !how.quiet)
	added := false
	msgID := ids.New("ts_")
	remote := textcap.Line(m.RemoteID, 64)
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		if remote != "" && m.Direction == telephony.In {
			if n, err := q.TelIsGone(ctx, db.TelIsGoneParams{LineID: line.ID, RemoteID: remote}); err != nil || n > 0 {
				return err
			}
		}
		var tid string
		var err error
		if reason == BlockedByOwner {
			tid, err = q.TelThreadForBlocked(ctx, db.TelThreadForBlockedParams{ID: ids.New("tt_"), LineID: line.ID, Peer: peer})
		} else {
			tid, err = q.TelThreadUpsert(ctx, db.TelThreadUpsertParams{
				ID: ids.New("tt_"), LineID: line.ID, Peer: peer, LastText: textcap.Line(text, 200), LastDir: dir, LastAt: at.Unix(),
				Unread: unread, HasCode: b2i(code != ""), Lure: b2i(lure),
			})
		}
		if err != nil {
			return err
		}
		n, err := q.TelMessageInsert(ctx, db.TelMessageInsertParams{
			ID: msgID, ThreadID: tid, Direction: dir, Text: text, Code: code, Lure: b2i(lure),
			RemoteID: remote, Source: how.source, At: at.Unix(), CreatedAt: s.now().Unix(),
			BlockedReason: reason, Status: how.status, Folded: strings.ToLower(text), Parts: joinParts(m.Parts),
		})
		if err != nil {
			return err
		}
		if n == 0 {
			if err := q.TelThreadUndo(ctx, db.TelThreadUndoParams{Unread: unread, ID: tid}); err != nil {
				return err
			}
			return nil
		}
		added = true
		if how.replaces != "" {
			return q.TelMessageDelete(ctx, how.replaces)
		}
		return nil
	})
	if err != nil || !added {
		return false, err
	}
	if reason != "" {
		s.log.Info("sms stored as blocked", "line", line.ID, "reason", reason)
		return true, nil
	}
	if m.Direction == telephony.In && !how.quiet && s.onNew != nil {
		s.onNew(ctx, NewSMS{ID: msgID, Line: line.ID, Number: line.Number, From: peer, Text: text, Code: code, Lure: lure, At: at})
	}
	return true, nil
}

func joinParts(l []telephony.PartState) string {
	out := make([]string, len(l))
	for i, p := range l {
		out[i] = string(p)
	}
	return strings.Join(out, ",")
}

func (s *Service) prune(ctx context.Context) {
	_ = s.st.Q.TelBlockedPrune(ctx, MaxBlocked)
	n, err := s.st.Q.TelMessageCount(ctx)
	if err == nil && n > MaxMessages {
		_ = s.st.Q.TelMessagePrune(ctx, n-MaxMessages)
	}
}

func (s *Service) lineFor(ctx context.Context, account, number string) (db.TelLine, bool, error) {
	rows, err := s.st.Q.TelLineByNumber(ctx, db.TelLineByNumberParams{AccountID: account, Number: number})
	if err != nil || len(rows) == 0 {
		return db.TelLine{}, false, err
	}
	return rows[0], true, nil
}

func (s *Service) Hook(ctx context.Context, hookID string, req telephony.Request) (telephony.Reply, error) {
	if hookID == "" || len(hookID) > 64 {
		return telephony.Reply{}, ErrHookUnknown
	}
	r, err := s.st.Q.TelAccountByHook(ctx, hookID)
	if errors.Is(err, sql.ErrNoRows) {
		return telephony.Reply{}, ErrHookUnknown
	}
	if err != nil {
		return telephony.Reply{}, err
	}
	p := s.providers[r.Provider]
	if p == nil {
		return telephony.Reply{}, ErrHookUnknown
	}
	cred, err := s.creds(ctx, r)
	if err != nil {
		return telephony.Reply{}, ErrHookAuth
	}
	evs, reply, err := p.Webhook(ctx, cred, req, s.now())
	switch {
	case errors.Is(err, telephony.ErrSignature):
		s.log.Warn("numbers hook signature rejected", "account", r.ID)
		return telephony.Reply{}, ErrHookAuth
	case err != nil:
		return telephony.Reply{}, ErrHookBad
	}
	_ = s.st.Q.TelAccountHooked(ctx, db.TelAccountHookedParams{At: s.now().Unix(), ID: r.ID})
	added := 0
	var lost error
	for i, ev := range evs {
		if i == telephony.MaxEvents {
			break
		}
		switch {
		case ev.Message != nil:
			own := ev.Message.To
			if ev.Message.Direction == telephony.Out {
				own = ev.Message.From
			}
			line, ok, err := s.lineFor(ctx, r.ID, telephony.Normalize(own))
			if err != nil {
				lost = err
				continue
			}
			if !ok || line.Enabled != 1 || line.Sms != 1 {
				continue
			}
			ok, err = s.ingest(ctx, line, *ev.Message, "hook")
			if err != nil && !errors.Is(err, ErrInvalid) {
				lost = err
			}
			if ok {
				added++
			}
		case ev.Call != nil:
			s.recordCall(ctx, r.ID, *ev.Call)
		}
	}
	if added > 0 {
		s.prune(ctx)
		s.log.Info("sms received", "account", r.ID, "added", added)
	}
	if lost != nil {
		s.log.Warn("sms not stored, the provider is asked to send it again", "account", r.ID)
		return telephony.Reply{}, lost
	}
	return reply, nil
}

func (s *Service) recordCall(ctx context.Context, account string, c telephony.Call) bool {
	own, peer := c.To, c.From
	if c.Direction == telephony.Out {
		own, peer = c.From, c.To
	}
	var line db.TelLine
	var ok bool
	if n := telephony.Normalize(own); strings.HasPrefix(n, "+") {
		line, ok, _ = s.lineFor(ctx, account, n)
	} else {
		line, ok = s.onlyVoiceLine(ctx, account)
	}
	peer = telephony.Normalize(peer)
	if !ok || peer == "" {
		return false
	}
	if n, err := s.st.Q.CallLineHasTrunk(ctx, sql.NullString{String: line.ID, Valid: true}); err != nil || n > 0 {
		return false
	}
	remote := textcap.Line(c.RemoteID, 64)
	if n, err := s.st.Q.TelIsGone(ctx, db.TelIsGoneParams{LineID: line.ID, RemoteID: remote}); err != nil || n > 0 {
		return false
	}
	at := c.At
	if at.IsZero() || at.After(s.now().Add(time.Hour)) {
		at = s.now()
	}
	status := string(c.Status)
	if !slices.Contains(callStatuses, status) {
		status = string(telephony.CallFailed)
	}
	n, err := s.st.Q.TelCallInsert(ctx, db.TelCallInsertParams{
		ID: ids.New("tc_"), LineID: line.ID, Peer: peer, Direction: string(c.Direction), Status: status,
		Duration: int64(min(max(c.Duration, 0), 24*time.Hour) / time.Second), RemoteID: remote, At: at.Unix(),
		Seen: b2i(at.Unix() < line.CreatedAt),
	})
	return err == nil && n > 0
}

var callStatuses = []string{"ringing", "answered", "completed", "missed", "busy", "failed"}

func (s *Service) onlyVoiceLine(ctx context.Context, account string) (db.TelLine, bool) {
	lines, err := s.st.Q.TelLineList(ctx)
	if err != nil {
		return db.TelLine{}, false
	}
	var found []db.TelLine
	for _, l := range lines {
		if l.AccountID == account && strings.Contains(l.Caps, `"voice"`) {
			found = append(found, l)
		}
	}
	if len(found) != 1 {
		return db.TelLine{}, false
	}
	return found[0], true
}

func (s *Service) PollAll(ctx context.Context) {
	s.pollKinds(ctx, func(string) bool { return true })
}

func (s *Service) pollKinds(ctx context.Context, which func(kind string) bool) {
	accs, err := s.st.Q.TelAccountList(ctx)
	if err != nil {
		return
	}
	lines, err := s.st.Q.TelLineList(ctx)
	if err != nil {
		return
	}
	for _, a := range accs {
		p, ok := s.providers[a.Provider].(telephony.Poller)
		if !ok || ctx.Err() != nil || !which(a.Provider) {
			continue
		}
		s.pollAccount(ctx, a, p, lines, nil)
	}
	s.prune(ctx)
}

// pollAccount reads the messages of an account's lines and answers its error. seen is what a frequent poll knows.
func (s *Service) pollAccount(ctx context.Context, a db.TelAccount, p telephony.Poller, lines []db.TelLine, seen *homeSeen) string {
	home := a.Provider == fritzbox.Kind
	if home && a.SecretID == "" {
		// Popcan has no user on this box yet.
		return ""
	}
	cred, err := s.creds(ctx, a)
	if err != nil {
		s.pollSaid(ctx, a, errSecret, seen)
		return errSecret
	}
	failed := ""
	for _, l := range lines {
		if l.AccountID != a.ID || l.Enabled != 1 || l.Sms != 1 || !strings.Contains(l.Caps, `"sms"`) {
			continue
		}
		since := time.Unix(max(l.PolledAt, l.CreatedAt), 0).Add(-pollBack)
		if home && l.PolledAt > 0 {
			since = time.Unix(max(l.PolledAt-int64(homeBack/time.Second), l.CreatedAt-int64(pollBack/time.Second)), 0)
		}
		started := s.now()
		msgs, err := p.Poll(ctx, cred, l.Number, since)
		if err != nil {
			failed = errCode(err)
			continue
		}
		if seen.same(l.ID, msgs) && started.Unix()-l.PolledAt < int64(homeNotes/time.Second) {
			continue
		}
		added, stored := 0, true
		for _, m := range msgs {
			if m.Direction != telephony.In || telephony.Normalize(m.To) != l.Number {
				continue
			}
			old := home && l.PolledAt == 0 && (m.At.IsZero() || m.At.Unix() < l.CreatedAt)
			ok, err := s.ingestAs(ctx, l, m, storing{source: "poll", quiet: old})
			if err != nil && !errors.Is(err, ErrInvalid) {
				stored = false
			}
			if ok {
				added++
			}
		}
		if stored {
			_ = s.st.Q.TelLineSetPolled(ctx, db.TelLineSetPolledParams{PolledAt: started.Unix(), ID: l.ID})
			seen.keep(l.ID, msgs)
		} else {
			s.log.Warn("sms not stored, polled again later", "line", l.ID)
		}
		if added > 0 {
			s.log.Info("sms polled", "line", l.ID, "added", added)
		}
	}
	s.pollSaid(ctx, a, failed, seen)
	return failed
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.pollKinds(ctx, func(kind string) bool { return kind != fritzbox.Kind })
		s.PollCalls(ctx, false)
		s.RefreshBalances(ctx, false)
		_ = s.st.Q.TelPendingPrune(ctx, s.now().Add(-pendingTTL).Unix())
		s.BackfillPrices(ctx)
		s.sweepSpend(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) Threads(ctx context.Context, v Viewer, line, cursor string, limit int) (SmsThreadList, error) {
	read := s.readPolicy(ctx, v)
	if read == ReadNothing {
		return SmsThreadList{}, ErrForbidden
	}
	cur, ok := page.Parse(cursor)
	if !ok {
		return SmsThreadList{}, ErrInvalid
	}
	lim := page.Limit(limit)
	rows, err := s.st.Q.TelThreadList(ctx, db.TelThreadListParams{Line: line, BeforeAt: cur.At, BeforeID: cur.ID, Lim: int64(lim) + 1})
	if err != nil {
		return SmsThreadList{}, err
	}
	blocked := s.blockedSet(ctx)
	names := s.contactNames(ctx)
	out := SmsThreadList{Items: make([]SmsThread, 0, min(lim, len(rows)))}
	if len(rows) > lim {
		rows = rows[:lim]
		out.Next = page.Cursor{At: rows[lim-1].LastAt, ID: rows[lim-1].ID}.String()
	}
	for _, r := range rows {
		if read == ReadCodes && r.HasCode != 1 {
			continue
		}
		t := toThread(r, blocked, names)
		if read == ReadCodes {
			t.LastText = ""
		}
		out.Items = append(out.Items, t)
	}
	return out, nil
}

func (s *Service) blockedSet(ctx context.Context) map[string]bool {
	b, _ := s.st.Q.TelBlockedList(ctx)
	m := make(map[string]bool, len(b))
	for _, n := range b {
		m[n] = true
	}
	return m
}

func toThread(r db.TelThread, blocked map[string]bool, names map[string]string) SmsThread {
	return SmsThread{ID: r.ID, Line: r.LineID, Peer: r.Peer, Name: names[r.Peer], LastText: r.LastText, LastDir: r.LastDir, LastAt: r.LastAt, Unread: int(r.Unread), HasCode: r.HasCode == 1, Lure: r.Lure == 1, Blocked: blocked[r.Peer]}
}

func (s *Service) Thread(ctx context.Context, v Viewer, id string) (SmsThreadDetail, error) {
	read := s.readPolicy(ctx, v)
	if read == ReadNothing {
		return SmsThreadDetail{}, ErrForbidden
	}
	r, err := s.st.Q.TelThreadGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !v.Owner && (read == ReadCodes && r.HasCode != 1 || r.LastAt == 0) {
		return SmsThreadDetail{}, ErrNotFound
	}
	if err != nil {
		return SmsThreadDetail{}, err
	}
	msgs, err := s.st.Q.TelMessages(ctx, db.TelMessagesParams{ThreadID: id, Refused: b2i(v.Owner), Lim: threadMessages})
	if err != nil {
		return SmsThreadDetail{}, err
	}
	d := SmsThreadDetail{SmsThread: toThread(r, s.blockedSet(ctx), s.contactNames(ctx)), Messages: make([]SmsMessage, 0, len(msgs))}
	if read == ReadCodes {
		d.LastText = ""
	}
	for _, m := range msgs {
		sm := SmsMessage{ID: m.ID, Direction: m.Direction, Text: m.Text, Code: m.Code, Lure: m.Lure == 1, Blocked: m.BlockedReason != "", Reason: m.BlockedReason, Source: m.Source, Status: m.Status, At: m.At}
		if m.Parts != "" {
			sm.Parts = strings.Split(m.Parts, ",")
		}
		if read == ReadCodes {
			if m.Code == "" {
				continue
			}
			sm.Text = ""
		}
		d.Messages = append(d.Messages, sm)
	}
	return d, nil
}

func (s *Service) MarkThread(ctx context.Context, id string, unread bool) error {
	v := int64(0)
	if unread {
		v = 1
	}
	n, err := s.st.Q.TelThreadSetUnread(ctx, db.TelThreadSetUnreadParams{Unread: v, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if !unread {
		return inbox.CloseEvents(ctx, s.st.Q, id, s.now())
	}
	return nil
}

func (s *Service) DeleteThread(ctx context.Context, id string) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		now := s.now()
		t, err := q.TelThreadGet(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		l, err := q.TelLineGet(ctx, t.LineID)
		if err != nil {
			return err
		}
		if err := q.TelGoneThread(ctx, db.TelGoneThreadParams{At: now.Unix(), Thread: id, Since: now.Add(-telephony.Relisted).Unix()}); err != nil {
			return err
		}
		if _, err := q.TelThreadDelete(ctx, id); err != nil {
			return err
		}
		if err := inbox.ForgetConversation(ctx, q, l.Number, t.Peer); err != nil {
			return err
		}
		return s.forgetTraces(ctx, q)
	})
}

func (s *Service) Block(ctx context.Context, number string, on bool) error {
	n := telephony.Normalize(number)
	if n == "" && shortExtension.MatchString(number) {
		n = number
	}
	if n == "" {
		return ErrInvalid
	}
	if on {
		return s.st.Q.TelBlock(ctx, db.TelBlockParams{Number: n, CreatedAt: s.now().Unix()})
	}
	return s.st.Q.TelUnblock(ctx, n)
}

func (s *Service) sendable(ctx context.Context, lineID, to, text string) (db.TelLine, string, string, error) {
	l, err := s.st.Q.TelLineGet(ctx, lineID)
	if errors.Is(err, sql.ErrNoRows) {
		return db.TelLine{}, "", "", ErrNotFound
	}
	if err != nil {
		return db.TelLine{}, "", "", err
	}
	if telephony.IsEmergency(telephony.DialKeys(to), false) || telephony.IsEmergency(telephony.Normalize(to), false) {
		return db.TelLine{}, "", "", ErrEmergency
	}
	if l.Enabled != 1 || l.Sms != 1 || !strings.Contains(l.Caps, `"sms"`) {
		return db.TelLine{}, "", "", ErrNoSMS
	}
	to = telephony.Normalize(to)
	text = textcap.Clean(text, telephony.MaxText)
	if !strings.HasPrefix(to, "+") || text == "" {
		return db.TelLine{}, "", "", ErrInvalid
	}
	if s.pieces(ctx, l, text) == 0 {
		return db.TelLine{}, "", "", ErrLong
	}
	if _, err := s.checkSpend(ctx, l.AccountID); err != nil {
		return db.TelLine{}, "", "", err
	}
	return l, to, text, nil
}

// sendNow also answers whether the SMS left, which is true as well when nobody can say.
func (s *Service) sendNow(ctx context.Context, l db.TelLine, to, text, replaces string) (t db.TelThread, left bool, err error) {
	a, err := s.st.Q.TelAccountGet(ctx, l.AccountID)
	if err != nil {
		return db.TelThread{}, false, err
	}
	cred, err := s.creds(ctx, a)
	if err != nil {
		return db.TelThread{}, false, ErrSend
	}
	spend, err := s.reserve(ctx, l)
	if err != nil {
		return db.TelThread{}, false, err
	}
	m, err := s.providers[a.Provider].Send(ctx, cred, l.Number, to, text)
	ctx = context.WithoutCancel(ctx)
	partial := errors.Is(err, telephony.ErrPartial)
	if err != nil && !partial {
		s.log.Warn("sms send failed", "line", l.ID, "error", errCode(err))
		if mayHaveLeft(err) {
			return db.TelThread{}, true, ErrUnsure
		}
		_ = s.st.Q.TelSpendCancel(ctx, spend)
		return db.TelThread{}, false, ErrSend
	}
	s.settle(ctx, spend, m)
	status := ""
	if partial {
		status = StatusPartial
	}
	m.Direction, m.From, m.To, m.At, m.Text = telephony.Out, l.Number, to, s.now(), text
	if _, err := s.ingestAs(ctx, l, m, storing{source: "sent", status: status, replaces: replaces}); err != nil {
		return db.TelThread{}, true, err
	}
	if partial {
		s.log.Warn("sms partly sent", "line", l.ID, "spend", spend)
		return db.TelThread{}, true, ErrPartial
	}
	s.log.Info("sms sent", "line", l.ID)
	if replaces != "" {
		_ = inbox.CloseEvents(ctx, s.st.Q, "", s.now())
	}
	t, err = s.st.Q.TelThreadByPeer(ctx, db.TelThreadByPeerParams{LineID: l.ID, Peer: to})
	return t, true, err
}

func mayHaveLeft(err error) bool {
	if errors.Is(err, telephony.ErrUnsure) {
		return true
	}
	for _, sure := range []error{telephony.ErrAuth, telephony.ErrRejected, telephony.ErrInvalid, telephony.ErrUnsupported, telephony.ErrConnect} {
		if errors.Is(err, sure) {
			return false
		}
	}
	return true
}

func (s *Service) Send(ctx context.Context, v Viewer, in SmsSendInput) (SmsSendResult, error) {
	l, to, text, err := s.sendable(ctx, in.Line, in.To, in.Text)
	if err != nil {
		return SmsSendResult{}, err
	}
	if in.Replace != "" {
		if !v.Owner {
			return SmsSendResult{}, ErrForbidden
		}
		done, err := s.resend(ctx, l, to, in.Replace)
		if err != nil {
			return SmsSendResult{}, err
		}
		defer done()
	}
	var msg sendlimits.Message
	var pass sendlimits.Pass
	if !v.Owner {
		switch s.setting(ctx, KeySendSMS) {
		case SendAsk, SendLimit:
		default:
			return SmsSendResult{}, ErrForbidden
		}
		msg = s.message(ctx, l, to, text)
		if pass, err = s.gate.Pass(ctx, msg); err != nil {
			return SmsSendResult{}, err
		}
		if pass.Waits() {
			return s.askToSend(ctx, v, l, to, text, pass)
		}
	}
	if pass.Item != "" {
		// The request belongs to a run. The row under its id is what is left when the server stops meanwhile.
		if err := s.st.Q.TelPendingInsert(ctx, db.TelPendingInsertParams{ID: pass.Item, LineID: l.ID, Peer: to, Text: text, TokenID: textcap.Line(v.TokenID, 64), CreatedAt: s.now().Unix()}); err != nil {
			s.log.Warn("an sms on its way is not noted", "line", l.ID)
		}
		defer s.settled(ctx, pass.Item)
	}
	t, left, err := s.sendNow(ctx, l, to, text, in.Replace)
	if !v.Owner {
		msg.Thread = t.ID
		if err != nil {
			msg.Failure = failReason(err) + "."
		}
		s.gate.Done(context.WithoutCancel(ctx), msg, pass, left)
	} else if errors.Is(err, ErrSend) || errors.Is(err, ErrUnsure) {
		m := telephony.Message{Direction: telephony.Out, From: l.Number, To: to, Text: text, At: s.now()}
		if _, err := s.ingestAs(context.WithoutCancel(ctx), l, m, storing{source: "sent", status: unsentStatus(err), replaces: in.Replace}); err != nil {
			s.log.Warn("failed sms not recorded", "line", l.ID)
		}
	}
	if err != nil {
		return SmsSendResult{}, err
	}
	d, err := s.Thread(ctx, v, t.ID)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
		return SmsSendResult{Status: StatusSent}, nil
	}
	if err != nil {
		return SmsSendResult{}, err
	}
	return SmsSendResult{Status: StatusSent, Thread: &d}, nil
}

// resend holds a message that did not go out whole while it is sent again, so that two presses send it once.
func (s *Service) resend(ctx context.Context, l db.TelLine, to, id string) (done func(), err error) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.resending[id] {
		return nil, ErrResending
	}
	r, err := s.st.Q.TelMessageOnLine(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if r.LineID != l.ID || r.Peer != to || r.Direction != string(telephony.Out) || r.Status == "" {
		return nil, ErrInvalid
	}
	s.resending[id] = true
	return func() {
		s.sendMu.Lock()
		delete(s.resending, id)
		s.sendMu.Unlock()
	}, nil
}

func (s *Service) Calls(ctx context.Context, v Viewer, limit int) ([]NumbersCall, error) {
	if s.readPolicy(ctx, v) != ReadEverything {
		return nil, ErrForbidden
	}
	rows, err := s.st.Q.TelCallList(ctx, db.TelCallListParams{Waited: b2i(v.Owner), Lim: int64(page.Limit(limit))})
	if err != nil {
		return nil, err
	}
	blocked := s.blockedSet(ctx)
	names := s.contactNames(ctx)
	out := make([]NumbersCall, 0, len(rows))
	for _, r := range rows {
		out = append(out, NumbersCall{ID: r.ID, Line: r.LineID, Peer: r.Peer, Name: names[r.Peer], Direction: r.Direction, Status: r.Status, Duration: int(r.Duration), Blocked: blocked[r.Peer], At: r.At})
	}
	return out, nil
}

func (s *Service) Unread(ctx context.Context) int {
	texts, _ := s.st.Q.TelUnread(ctx)
	calls, _ := s.st.Q.CallsUnseen(ctx)
	return int(texts + calls)
}
