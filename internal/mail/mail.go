package mail

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound = errors.New("mail: not found")
	ErrInvalid  = errors.New("mail: invalid input")
	ErrFull     = errors.New("mail: too many mailboxes")
	ErrNoSMTP   = errors.New("mail: this mailbox cannot send")
	// ErrNoSender says the same whether there is no such mailbox or agents may not see it.
	ErrNoSender = errors.New("mail: agents may use no such mailbox to send; if the owner has one, they let agents see it and set up its sending in Mail, Set up")
	ErrSend     = errors.New("mail: the server did not take the message")
	// ErrUnsure: nobody knows whether the message left.
	ErrUnsure      = errors.New("mail: the message may have been sent; do not send it again")
	ErrStopped     = errors.New("mail: popcan stopped before the message was sent")
	ErrUnavailable = errors.New("mail: mail sync is not connected")
	ErrNoPhone     = errors.New("mail: the phone did not open the link")
	ErrForbidden   = errors.New("mail: agents may not do this")
	ErrExists      = errors.New("mail: already exists")
)

const (
	MaxAccounts    = 20
	MaxMessages    = 50000
	fetchBatch     = 50
	fetchRounds    = 4
	readerName     = "Mail"
	accountPrefix  = "ma_"
	messagePrefix  = "mm_"
	previewRunes   = 200
	searchRunes    = 4000
	addressRunes   = 1000
	syncTimeout    = 2 * time.Minute
	maxClockSkew   = 24 * time.Hour
	checkEvery     = 5 * time.Minute
	errAuth        = "auth"
	errConnect     = "connect"
	errServer      = "server"
	errSecret      = "secret"
	errInvalidConf = "invalid"
	errStorage     = "storage"
)

var errNotStored = errors.New("mail: a message could not be stored")

var accents = []string{"primary", "ok", "warn", "danger", "agent", "brand"}

type MailServerConfig struct {
	Host     string `json:"host" maxLength:"253"`
	Port     int    `json:"port" minimum:"1" maximum:"65535"`
	Security string `json:"security" enum:"tls,starttls,none"`
	Username string `json:"username,omitempty" maxLength:"320"`
}

type MailAccountInput struct {
	Name         string            `json:"name" maxLength:"100"`
	Address      string            `json:"address" maxLength:"320"`
	Accent       string            `json:"accent,omitempty" enum:"primary,ok,warn,danger,agent,brand"`
	IMAP         *MailServerConfig `json:"imap,omitempty"`
	SMTP         *MailServerConfig `json:"smtp,omitempty"`
	Password     string            `json:"password,omitempty" maxLength:"4096"`
	SMTPPassword string            `json:"smtpPassword,omitempty" maxLength:"4096"`
	DisplayName  string            `json:"displayName,omitempty" maxLength:"200"`
	Enabled      *bool             `json:"enabled,omitempty"`
	Agents       *bool             `json:"agents,omitempty" doc:"Whether agents may see this mailbox. A new one stays hidden from them until this is answered; a stored one keeps its answer when left out"`
}

type MailAccount struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Address     string            `json:"address"`
	Accent      string            `json:"accent" enum:"primary,ok,warn,danger,agent,brand"`
	IMAP        *MailServerConfig `json:"imap,omitempty"`
	SMTP        *MailServerConfig `json:"smtp,omitempty"`
	HasPassword bool              `json:"hasPassword"`
	CanSend     bool              `json:"canSend"`
	DisplayName string            `json:"displayName"`
	Enabled     bool              `json:"enabled"`
	Agents      string            `json:"agents" enum:"new,yes,no" doc:"Whether agents may see it; new: the owner has not answered yet, and it is hidden"`
	Error       string            `json:"error,omitempty" enum:"auth,connect,server,secret,invalid,storage"`
	SyncedAt    int64             `json:"syncedAt"`
	Created     int64             `json:"created"`
}

type MailAccountList struct {
	Items []MailAccount `json:"items"`
}

type MailAddress struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
}

type MailMessageSummary struct {
	ID          string      `json:"id"`
	Account     string      `json:"account"`
	Junk        bool        `json:"junk" doc:"The mail server put it into its junk folder"`
	From        MailAddress `json:"from"`
	Subject     string      `json:"subject"`
	Preview     string      `json:"preview"`
	Code        string      `json:"code,omitempty"`
	Lure        string      `json:"lure,omitempty" enum:"words,strong" doc:"words: a link and words that are common in scams; strong: the mail server also took it for junk, so it may be phishing"`
	Attachments int         `json:"attachments"`
	At          int64       `json:"at"`
}

type MailMessage struct {
	MailMessageSummary
	MessageID  string        `json:"messageId,omitempty"`
	References []string      `json:"references"`
	ReplyTo    string        `json:"replyTo,omitempty"`
	To         []MailAddress `json:"to"`
	Cc         []MailAddress `json:"cc"`
	Body       string        `json:"body"`
	Received   int64         `json:"received"`
	LinkSite   string        `json:"linkSite,omitempty" doc:"The site of the link that signs in or confirms, when the mail has one"`
	Alias      *MailAlias    `json:"alias,omitempty" doc:"The address of the owner's alias service it came to, when Popcan made it"`
}

type MailAlias struct {
	Address string `json:"address"`
	Site    string `json:"site" doc:"The site it was made for"`
	Service string `json:"service" enum:"simplelogin,addy"`
}

type MailMessageList struct {
	Items []MailMessageSummary `json:"items"`
	Next  string               `json:"next,omitempty"`
}

type MailFilter struct {
	Account string
	Codes   bool
	Q       string
	Cursor  string
	Limit   int
	// Since leaves out what was stored earlier.
	Since time.Time
	view  view
}

type Config interface {
	Get(ctx context.Context, key string) string
}

type Approval struct {
	Ref     string
	Sender  string
	Title   string
	Body    string
	Details string
	// Limit is the sending limit that stopped the message, Task the scheduled task it is sent for.
	Limit *askform.AskLimit
	Task  string
	// Grant is what an "always" of the owner covers, when they may give one.
	Grant string
	// Effect and To are what a yes does and who gets the message.
	Effect string
	To     string
}

type Options struct {
	Store   *store.Store
	Secrets secrets.Store
	Fetcher mailbox.Fetcher
	Sender  mailbox.Sender
	Lister  mailbox.Lister
	Config  Config
	Approve func(ctx context.Context, a Approval) (string, error)
	// Gate decides what agents send without asking, and counts it. Without one everything waits for the owner.
	Gate sendlimits.Gate
	Now  func() time.Time
	Log  *slog.Logger
}

type Service struct {
	st      *store.Store
	secrets secrets.Store
	fetcher mailbox.Fetcher
	sender  mailbox.Sender
	lister  mailbox.Lister
	cfg     Config
	approve func(ctx context.Context, a Approval) (string, error)
	gate    sendlimits.Gate
	now     func() time.Time
	log     *slog.Logger
	syncMu  sync.Mutex
	// began is when the last sync of each mailbox began, by the wall clock: the other one stands still in sleep.
	began    sync.Map
	pruneMu  sync.Mutex
	wakeMu   sync.Mutex
	wake     chan struct{}
	onNew    func(ctx context.Context, m NewMail)
	openLink func(ctx context.Context, link string) error
}

type staticConfig map[string]string

func (c staticConfig) Get(_ context.Context, key string) string { return c[key] }

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = store.NopLogger()
	}
	if o.Config == nil {
		o.Config = staticConfig{}
	}
	return &Service{
		st: o.Store, secrets: o.Secrets, fetcher: o.Fetcher, sender: o.Sender, lister: o.Lister,
		cfg: o.Config, approve: o.Approve, gate: cmp.Or[sendlimits.Gate](o.Gate, sendlimits.Closed{}), now: o.Now, log: o.Log, wake: make(chan struct{}),
	}
}

func (s *Service) OnNew(f func(ctx context.Context, m NewMail)) { s.onNew = f }

type imapJSON struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
}

func encodeServer(c *MailServerConfig) string {
	if c == nil {
		return "{}"
	}
	b, _ := json.Marshal(imapJSON(*c))
	return string(b)
}

func decodeServer(s string) *MailServerConfig {
	var j imapJSON
	if json.Unmarshal([]byte(s), &j) != nil || j.Host == "" {
		return nil
	}
	c := MailServerConfig(j)
	return &c
}

func cleanServer(c *MailServerConfig) (*MailServerConfig, error) {
	if c == nil {
		return nil, nil
	}
	out := MailServerConfig{
		Host:     strings.ToLower(textcap.Line(c.Host, 253)),
		Port:     c.Port,
		Security: c.Security,
		Username: textcap.Line(c.Username, 320),
	}
	if !(mailbox.Server{Host: out.Host, Port: out.Port, Security: mailbox.Security(out.Security)}).Valid() {
		return nil, ErrInvalid
	}
	return &out, nil
}

func validAddress(a string) bool {
	if a == "" || len(a) > 320 || strings.Count(a, "@") != 1 || strings.ContainsAny(a, " \t\r\n<>\"\x00") {
		return false
	}
	at := strings.IndexByte(a, '@')
	return at > 0 && at < len(a)-1
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func toAccount(r db.MailAccount) MailAccount {
	a := MailAccount{
		ID: r.ID, Name: r.Name, Address: r.Address, Accent: r.Accent,
		IMAP: decodeServer(r.Imap), SMTP: decodeServer(r.Smtp), HasPassword: r.SecretID != "",
		DisplayName: r.DisplayName, Enabled: r.Enabled == 1, Agents: r.Agents, Error: r.Error, SyncedAt: r.SyncedAt, Created: r.CreatedAt,
	}
	if a.SMTP != nil {
		a.CanSend = r.SmtpSecretID != "" || r.SecretID != "" || a.SMTP.Username == ""
	}
	return a
}

func (s *Service) Accounts(ctx context.Context) (MailAccountList, error) {
	rows, err := s.st.Q.MailAccountList(ctx)
	if err != nil {
		return MailAccountList{}, err
	}
	out := MailAccountList{Items: make([]MailAccount, 0, len(rows))}
	for _, r := range rows {
		out.Items = append(out.Items, toAccount(r))
	}
	return out, nil
}

func (s *Service) AccountsFor(ctx context.Context, v view) (MailAccountList, error) {
	if v.agent && v.read == ReadNothing {
		return MailAccountList{}, ErrForbidden
	}
	l, err := s.Accounts(ctx)
	if err != nil || !v.agent {
		return l, err
	}
	out := MailAccountList{Items: make([]MailAccount, 0, len(l.Items))}
	for _, a := range l.Items {
		if v.sees(a.ID) {
			out.Items = append(out.Items, a)
		}
	}
	return out, nil
}

func (s *Service) Account(ctx context.Context, id string) (MailAccount, error) {
	r, err := s.st.Q.MailAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return MailAccount{}, ErrNotFound
	}
	if err != nil {
		return MailAccount{}, err
	}
	return toAccount(r), nil
}

type cleaned struct {
	name, address, accent, displayName string
	imap, smtp                         *MailServerConfig
	enabled                            bool
	agents                             string
}

func clean(in MailAccountInput, prev *db.MailAccount) (cleaned, error) {
	c := cleaned{
		name:        textcap.Line(in.Name, 100),
		address:     strings.ToLower(textcap.Line(in.Address, 320)),
		accent:      in.Accent,
		displayName: textcap.Line(in.DisplayName, 200),
		enabled:     in.Enabled == nil || *in.Enabled,
	}
	if prev != nil && in.Enabled == nil {
		c.enabled = prev.Enabled == 1
	}
	c.agents = agentsNew
	if prev != nil {
		c.agents = prev.Agents
	}
	if in.Agents != nil {
		c.agents = answer(*in.Agents)
	}
	if c.accent == "" {
		c.accent = "primary"
	}
	if c.name == "" || !validAddress(c.address) || !slices.Contains(accents, c.accent) {
		return c, ErrInvalid
	}
	var err error
	if c.imap, err = cleanServer(in.IMAP); err != nil {
		return c, err
	}
	if c.smtp, err = cleanServer(in.SMTP); err != nil {
		return c, err
	}
	if c.imap == nil || c.imap.Username == "" {
		return c, ErrInvalid
	}
	return c, nil
}

func (s *Service) putSecret(ctx context.Context, id, name, user, value string) (string, error) {
	if value == "" && id == "" {
		return "", nil
	}
	if value == "" {
		if _, err := s.secrets.Put(ctx, id, secrets.Secret{Kind: secrets.KindPassword, Name: name, Username: user, Note: "Used by Popcan Mail"}); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			return "", err
		}
		return id, nil
	}
	return s.secrets.Put(ctx, id, secrets.Secret{Kind: secrets.KindPassword, Name: name, Username: user, Value: value, Note: "Used by Popcan Mail"})
}

func (s *Service) Create(ctx context.Context, in MailAccountInput) (MailAccount, error) {
	c, err := clean(in, nil)
	if err != nil {
		return MailAccount{}, err
	}
	if n, _ := s.st.Q.MailAccountCount(ctx); n >= MaxAccounts {
		return MailAccount{}, ErrFull
	}
	if in.Password == "" {
		return MailAccount{}, ErrInvalid
	}
	id := ids.New(accountPrefix)
	var made []string
	undo := func() {
		for _, m := range made {
			_ = s.secrets.Delete(ctx, m)
		}
	}
	sec, err := s.putSecret(ctx, "", "Mail · "+c.name, c.imap.Username, in.Password)
	if err != nil {
		return MailAccount{}, err
	}
	made = append(made, sec)
	smtpUser := ""
	if c.smtp != nil {
		smtpUser = c.smtp.Username
	}
	smtpSec, err := s.putSecret(ctx, "", "Mail · "+c.name+" · SMTP", smtpUser, in.SMTPPassword)
	if err != nil {
		undo()
		return MailAccount{}, err
	}
	if smtpSec != "" {
		made = append(made, smtpSec)
	}
	now := s.now().Unix()
	if err := s.st.Q.MailAccountInsert(ctx, db.MailAccountInsertParams{
		ID: id, Name: c.name, Address: c.address, Accent: c.accent, Imap: encodeServer(c.imap), Smtp: encodeServer(c.smtp),
		SecretID: sec, SmtpSecretID: smtpSec, DisplayName: c.displayName, Enabled: b2i(c.enabled), Agents: c.agents, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		undo()
		return MailAccount{}, err
	}
	if err := s.st.Q.MailFolderInsert(ctx, db.MailFolderInsertParams{AccountID: id, Folder: inboxName}); err != nil {
		return MailAccount{}, err
	}
	s.log.Info("mail account added", "account", id)
	return s.Account(ctx, id)
}

func (s *Service) Update(ctx context.Context, id string, in MailAccountInput) (MailAccount, error) {
	prev, err := s.st.Q.MailAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return MailAccount{}, ErrNotFound
	}
	if err != nil {
		return MailAccount{}, err
	}
	c, err := clean(in, &prev)
	if err != nil {
		return MailAccount{}, err
	}
	smtpUser := ""
	if c.smtp != nil {
		smtpUser = c.smtp.Username
	}
	sec, err := s.putSecret(ctx, prev.SecretID, "Mail · "+c.name, c.imap.Username, in.Password)
	if err != nil {
		return MailAccount{}, err
	}
	smtpSec, err := s.putSecret(ctx, prev.SmtpSecretID, "Mail · "+c.name+" · SMTP", smtpUser, in.SMTPPassword)
	if err != nil {
		return MailAccount{}, err
	}
	if former := formerAddresses(prev); prev.Address != c.address && !slices.Contains(former, prev.Address) {
		if err := s.st.Q.MailAccountSetFormer(ctx, db.MailAccountSetFormerParams{Former: jsonOf(append(former, prev.Address)), ID: id}); err != nil {
			return MailAccount{}, err
		}
	}
	if err := s.st.Q.MailAccountUpdate(ctx, db.MailAccountUpdateParams{
		Name: c.name, Address: c.address, Accent: c.accent, Imap: encodeServer(c.imap), Smtp: encodeServer(c.smtp),
		SecretID: sec, SmtpSecretID: smtpSec, DisplayName: c.displayName, Enabled: b2i(c.enabled), Agents: c.agents, UpdatedAt: s.now().Unix(), ID: id,
	}); err != nil {
		return MailAccount{}, err
	}
	if old := decodeServer(prev.Imap); old != nil && (old.Host != c.imap.Host || old.Username != c.imap.Username) {
		_ = s.st.Q.MailAccountResetSync(ctx, id)
		_ = s.st.Q.MailFolderReset(ctx, id)
	}
	return s.Account(ctx, id)
}

// formerAddresses are those a mailbox had before; requests to send from them name them still.
func formerAddresses(r db.MailAccount) []string {
	var out []string
	_ = json.Unmarshal([]byte(r.Former), &out)
	return out
}

func (s *Service) Delete(ctx context.Context, id string) error {
	prev, err := s.st.Q.MailAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := s.st.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.MailAccountDelete(ctx, id); err != nil {
			return err
		}
		others, err := q.MailAccountAddresses(ctx)
		if err != nil {
			return err
		}
		for _, address := range append(formerAddresses(prev), prev.Address) {
			if address != prev.Address && slices.ContainsFunc(others, func(o db.MailAccountAddressesRow) bool { return o.Address == address }) {
				continue
			}
			if err := inbox.ForgetMailbox(ctx, q, address, s.now()); err != nil {
				return err
			}
		}
		if err := q.SignalsForget(ctx); err != nil {
			return err
		}
		return inbox.CloseEvents(ctx, q, "", s.now())
	}); err != nil {
		return err
	}
	for _, sec := range []string{prev.SecretID, prev.SmtpSecretID} {
		if sec != "" {
			_ = s.secrets.Delete(ctx, sec)
		}
	}
	s.log.Info("mail account removed", "account", id)
	return nil
}

func syntheticID(raw []byte) string {
	h := sha256.Sum256(raw)
	return "sha256-" + hex.EncodeToString(h[:16]) + "@popcan.invalid"
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func addrList(in []mailparse.Address) []MailAddress {
	out := make([]MailAddress, 0, len(in))
	for _, a := range in {
		out = append(out, MailAddress{Name: a.Name, Address: a.Addr})
	}
	return out
}

func searchText(parts ...string) string {
	return strings.ToLower(textcap.Line(strings.Join(parts, " "), searchRunes))
}

func (s *Service) ingest(ctx context.Context, acc db.MailAccount, m mailbox.Fetched, junk bool) (string, error) {
	p, err := mailparse.Parse(m.Raw)
	if err != nil {
		return "", err
	}
	if p.MessageID == "" {
		p.MessageID = syntheticID(m.Raw)
	}
	now := s.now()
	at := now
	if !p.Date.IsZero() && p.Date.Before(now.Add(maxClockSkew)) && p.Date.After(time.Unix(0, 0)) {
		at = p.Date
	}
	head := textcap.Clean(p.Text, 2000)
	scan := p.Subject + "\n" + head
	replyTo := ""
	if len(p.ReplyTo) > 0 {
		replyTo = p.ReplyTo[0].Addr
	}
	id, came := ids.New(messagePrefix), recipients(p)
	code, lure := msgscan.Code(scan), msgscan.Lure(scan)
	subject, shown := hideBoth(p.Subject, head, code)
	n, err := s.st.Q.MailMessageInsert(ctx, db.MailMessageInsertParams{
		ID: id, AccountID: acc.ID, Junk: b2i(junk), MessageID: p.MessageID,
		Refs: jsonOf(nonNil(p.References)), FromName: p.From.Name, FromAddr: p.From.Addr, ReplyTo: replyTo,
		ToAddrs: jsonOf(addrList(p.To)), CcAddrs: jsonOf(addrList(p.Cc)), Subject: p.Subject,
		Preview: textcap.Line(p.Text, previewRunes), Body: p.Text, Attachments: int64(p.Attachments),
		Code: code, Lure: b2i(lure), Search: searchText(p.From.Name, p.From.Addr, p.Subject, textcap.Line(strings.Join(came, " "), addressRunes), head),
		At: at.Unix(), CreatedAt: now.Unix(),
		AgentSearch: searchText(p.From.Name, p.From.Addr, subject, textcap.Line(strings.Join(addresses(p.To, p.Cc), " "), addressRunes), shown), Link: linkOf(p),
	})
	if err != nil || n == 0 {
		return "", err
	}
	s.arrived()
	if s.onNew != nil {
		s.onNew(ctx, NewMail{
			ID: id, Account: acc.ID, From: p.From.Addr, FromName: p.From.Name, To: came,
			Subject: p.Subject, Text: head, Code: code, Lure: lure, Links: p.Links, At: at, Received: m.Received, Junk: junk,
		})
	}
	return id, nil
}

// NewMail is a message just stored, for signals: who sent it, to which addresses, the code
// and the links found in it.
type NewMail struct {
	ID       string
	Account  string
	From     string
	FromName string
	To       []string
	Subject  string
	Text     string
	Code     string
	Lure     bool
	Links    []mailparse.Link
	At       time.Time
	// Received is when the mail server took it, zero when unknown. At is what the sender wrote.
	Received time.Time
	// Junk says that the mail server took it for junk.
	Junk bool
}

func recipients(p mailparse.Message) []string {
	return addresses(p.DeliveredTo, p.To, p.Cc)
}

func addresses(lists ...[]mailparse.Address) []string {
	var out []string
	for _, list := range lists {
		for _, a := range list {
			out = append(out, strings.ToLower(a.Addr))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (s *Service) prune(ctx context.Context) {
	s.pruneMu.Lock()
	defer s.pruneMu.Unlock()
	n, err := s.st.Q.MailMessageCount(ctx)
	if err == nil && n > MaxMessages {
		_ = s.st.Q.MailMessagePrune(ctx, n-MaxMessages)
	}
}

func classify(err error) string {
	switch {
	case errors.Is(err, mailbox.ErrAuth):
		return errAuth
	case errors.Is(err, mailbox.ErrConnect):
		return errConnect
	case errors.Is(err, mailbox.ErrInvalid):
		return errInvalidConf
	case errors.Is(err, secrets.ErrNotFound), errors.Is(err, secrets.ErrUnavailable):
		return errSecret
	case errors.Is(err, errNotStored):
		return errStorage
	}
	return errServer
}

func (s *Service) SyncNow(ctx context.Context, id string) (int, error) {
	r, err := s.st.Q.MailAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return s.syncAccount(ctx, r)
}

func (s *Service) syncAccount(ctx context.Context, r db.MailAccount) (int, error) {
	if s.fetcher == nil || s.secrets == nil {
		return 0, ErrUnavailable
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.began.Store(r.ID, s.now().Round(0))
	asked := ctx
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	cfg := decodeServer(r.Imap)
	fail := func(code string) (int, error) {
		if err := asked.Err(); err != nil {
			return 0, err
		}
		_ = s.st.Q.MailAccountSetError(ctx, db.MailAccountSetErrorParams{Error: code, SyncedAt: s.now().Unix(), ID: r.ID})
		s.log.Warn("mail sync failed", "account", r.ID, "error", code)
		return 0, nil
	}
	if cfg == nil {
		return fail(errInvalidConf)
	}
	pw, err := s.secrets.Value(ctx, r.SecretID, readerName)
	if err != nil {
		return fail(errSecret)
	}
	srv := mailbox.Server{Host: cfg.Host, Port: cfg.Port, Security: mailbox.Security(cfg.Security), Username: cfg.Username, Password: pw}
	s.findJunk(ctx, r, srv)
	folders, err := s.st.Q.MailFolderList(ctx, r.ID)
	if err != nil {
		return 0, err
	}
	added, failed := 0, ""
	for _, f := range folders {
		n, err := s.syncFolder(ctx, r, srv, f)
		added += n
		gone := errors.Is(err, mailbox.ErrNoFolder)
		if err == nil || gone {
			_ = s.st.Q.MailFolderMissing(ctx, db.MailFolderMissingParams{Missing: b2i(gone), AccountID: r.ID, Folder: f.Folder})
		}
		if gone && f.Junk == 1 {
			continue
		}
		if err != nil {
			failed = classify(err)
			if !errors.Is(err, mailbox.ErrProtocol) && !errors.Is(err, errNotStored) {
				break
			}
		}
	}
	if added > 0 {
		s.prune(ctx)
	}
	if failed != "" {
		_, _ = fail(failed)
		return added, nil
	}
	_ = s.st.Q.MailAccountSetError(ctx, db.MailAccountSetErrorParams{Error: "", SyncedAt: s.now().Unix(), ID: r.ID})
	s.log.Info("mail synced", "account", r.ID, "added", added)
	return added, nil
}

// syncFolder moves on only past messages that are stored or can never be read. At any other it stops and starts there again.
func (s *Service) syncFolder(ctx context.Context, r db.MailAccount, srv mailbox.Server, f db.MailFolder) (int, error) {
	cur := mailbox.Cursor{UIDValidity: uint32(f.UidValidity), LastUID: uint32(f.LastUid)}
	added := 0
	for range fetchRounds {
		msgs, next, err := s.fetcher.Fetch(ctx, srv, f.Folder, cur, fetchBatch)
		if err != nil {
			return added, err
		}
		var lost error
		for _, m := range msgs {
			id, err := s.ingest(ctx, r, m, f.Junk == 1)
			if err != nil && !unreadable(err) {
				next.LastUID, lost = m.UID-1, errNotStored
				break
			}
			if id != "" {
				added++
			}
		}
		cur = next
		if err := s.st.Q.MailFolderCursor(ctx, db.MailFolderCursorParams{UidValidity: int64(cur.UIDValidity), LastUid: int64(cur.LastUID), AccountID: r.ID, Folder: f.Folder}); err != nil {
			return added, errNotStored
		}
		if lost != nil {
			return added, lost
		}
		if len(msgs) < fetchBatch {
			break
		}
	}
	return added, nil
}

func (s *Service) SyncDue(ctx context.Context, every time.Duration) { s.SyncMailboxes(ctx, nil, every) }

// SyncMailboxes syncs the enabled mailboxes among ids (every one when ids is empty)
// whose last sync began at least every ago.
func (s *Service) SyncMailboxes(ctx context.Context, ids []string, every time.Duration) {
	rows, err := s.st.Q.MailAccountList(ctx)
	if err != nil {
		return
	}
	now := s.now()
	for _, r := range rows {
		if ctx.Err() != nil {
			return
		}
		if len(ids) > 0 && !slices.Contains(ids, r.ID) {
			continue
		}
		last := time.Unix(r.SyncedAt, 0)
		if at, ok := s.began.Load(r.ID); ok {
			last, _ = at.(time.Time)
		}
		// Whoever asks every so often comes a little early at times.
		if r.Enabled != 1 || now.Sub(last) < every-every/10 {
			continue
		}
		_, _ = s.syncAccount(ctx, r)
	}
}

func (s *Service) Run(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	var swept time.Time
	for {
		if now := s.now(); now.Sub(swept) >= time.Hour {
			s.Sweep(ctx)
			swept = now
		}
		s.SyncDue(ctx, checkEvery)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) Messages(ctx context.Context, f MailFilter) (MailMessageList, error) {
	cur, ok := page.Parse(f.Cursor)
	if !ok {
		return MailMessageList{}, ErrInvalid
	}
	if f.view.agent {
		if f.view.read == ReadNothing {
			return MailMessageList{}, ErrForbidden
		}
		if f.Account != "" && !f.view.sees(f.Account) {
			return MailMessageList{Items: []MailMessageSummary{}}, nil
		}
	}
	since := int64(0)
	if !f.Since.IsZero() {
		since = max(1, f.Since.Unix())
	}
	lim := page.Limit(f.Limit)
	rows, err := s.st.Q.MailMessageList(ctx, db.MailMessageListParams{
		Account: f.Account, Allowed: f.view.allowedArg(),
		Codes: b2i(f.Codes || f.view.agent && f.view.read != ReadAll), Q: strings.ToLower(textcap.Line(f.Q, 100)), Agent: b2i(f.view.agent), Since: since,
		BeforeAt: cur.At, BeforeID: cur.ID, Lim: int64(lim) + 1,
	})
	if err != nil {
		return MailMessageList{}, err
	}
	out := MailMessageList{Items: make([]MailMessageSummary, 0, min(len(rows), lim))}
	if len(rows) > lim {
		rows = rows[:lim]
		out.Next = page.Cursor{At: rows[lim-1].At, ID: rows[lim-1].ID}.String()
	}
	for _, r := range rows {
		m := MailMessageSummary{
			ID: r.ID, Account: r.AccountID, Junk: r.Junk == 1, From: MailAddress{Name: r.FromName, Address: r.FromAddr},
			Subject: r.Subject, Preview: r.Preview, Code: r.Code, Lure: lureOf(r.Lure == 1, r.Junk == 1),
			Attachments: int(r.Attachments), At: r.At,
		}
		if f.view.agent {
			m.hide()
		}
		out.Items = append(out.Items, m)
	}
	return out, nil
}

func (s *Service) MessageFor(ctx context.Context, id string, v view) (MailMessage, error) {
	m, err := s.Message(ctx, id)
	if err != nil {
		return MailMessage{}, err
	}
	if !v.mayRead(m.MailMessageSummary) {
		return MailMessage{}, ErrNotFound
	}
	if v.agent {
		m.hideAll()
	}
	return m, nil
}

func (s *Service) Message(ctx context.Context, id string) (MailMessage, error) {
	r, err := s.st.Q.MailMessageGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return MailMessage{}, ErrNotFound
	}
	if err != nil {
		return MailMessage{}, err
	}
	m := MailMessage{
		ID: r.ID, Account: r.AccountID, Junk: r.Junk == 1, From: MailAddress{Name: r.FromName, Address: r.FromAddr},
		Subject: r.Subject, Preview: r.Preview, Code: r.Code, Lure: lureOf(r.Lure == 1, r.Junk == 1),
		Attachments: int(r.Attachments), At: r.At,
		MessageID: r.MessageID, ReplyTo: r.ReplyTo, Body: r.Body, References: []string{}, To: []MailAddress{}, Cc: []MailAddress{},
		Received: r.CreatedAt, LinkSite: siteOf(r.Link),
	}
	_ = json.Unmarshal([]byte(r.Refs), &m.References)
	_ = json.Unmarshal([]byte(r.ToAddrs), &m.To)
	_ = json.Unmarshal([]byte(r.CcAddrs), &m.Cc)
	m.Alias = s.aliasOf(ctx, append(slices.Clone(m.To), m.Cc...))
	if strings.HasSuffix(m.MessageID, "@popcan.invalid") && strings.HasPrefix(m.MessageID, "sha256-") {
		m.MessageID = ""
	}
	return m, nil
}
