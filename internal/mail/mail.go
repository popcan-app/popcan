package mail

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/ids"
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
	ErrNotFound   = errors.New("mail: not found")
	ErrInvalid    = errors.New("mail: invalid input")
	ErrFull       = errors.New("mail: too many mailboxes")
	ErrNoSMTP     = errors.New("mail: this mailbox cannot send")
	ErrNoOriginal = errors.New("mail: the original was not kept")
	ErrSend       = errors.New("mail: the server did not take the message")
	// ErrUnsure: nobody knows whether the message left.
	ErrUnsure      = errors.New("mail: the message may have been sent")
	ErrUnavailable = errors.New("mail: mail sync is not connected")
	ErrForbidden   = errors.New("mail: agents may not do this")
	ErrNoDomain    = errors.New("mail: no alias domain is set")
	ErrExists      = errors.New("mail: already exists")
)

const (
	MaxAccounts    = 20
	MaxMessages    = 50000
	MaxOriginal    = 2 << 20
	fetchBatch     = 50
	fetchRounds    = 4
	readerName     = "Mail"
	accountPrefix  = "ma_"
	messagePrefix  = "mm_"
	previewRunes   = 200
	searchRunes    = 4000
	syncTimeout    = 2 * time.Minute
	maxClockSkew   = 24 * time.Hour
	KindIMAP       = "imap"
	KindWebhook    = "webhook"
	FolderInbox    = "inbox"
	FolderArchive  = "archive"
	FolderTrash    = "trash"
	FolderSent     = "sent"
	errAuth        = "auth"
	errConnect     = "connect"
	errServer      = "server"
	errSecret      = "secret"
	errInvalidConf = "invalid"
	errStorage     = "storage"
)

var errNotStored = errors.New("mail: a message could not be stored")

var (
	accents   = []string{"primary", "ok", "warn", "danger", "agent", "brand"}
	providers = []string{"raw", "mailgun", "sendgrid", "postmark", "mailjet", "brevo"}
	folders   = []string{FolderInbox, FolderArchive, FolderTrash, FolderSent}
)

type MailServerConfig struct {
	Host     string `json:"host" maxLength:"253"`
	Port     int    `json:"port" minimum:"1" maximum:"65535"`
	Security string `json:"security" enum:"tls,starttls,none"`
	Username string `json:"username,omitempty" maxLength:"320"`
	Folder   string `json:"folder,omitempty" maxLength:"200"`
}

type MailAccountInput struct {
	Name         string            `json:"name" maxLength:"100"`
	Address      string            `json:"address" maxLength:"320"`
	Kind         string            `json:"kind" enum:"imap,webhook"`
	Accent       string            `json:"accent,omitempty" enum:"primary,ok,warn,danger,agent,brand"`
	IMAP         *MailServerConfig `json:"imap,omitempty"`
	SMTP         *MailServerConfig `json:"smtp,omitempty"`
	Password     string            `json:"password,omitempty" maxLength:"4096"`
	SMTPPassword string            `json:"smtpPassword,omitempty" maxLength:"4096"`
	HookProvider string            `json:"hookProvider,omitempty" enum:"raw,mailgun,sendgrid,postmark,mailjet,brevo"`
	SigningKey   string            `json:"signingKey,omitempty" maxLength:"4096"`
	DisplayName  string            `json:"displayName,omitempty" maxLength:"200"`
	Signature    string            `json:"signature,omitempty" maxLength:"2000"`
	Enabled      *bool             `json:"enabled,omitempty"`
}

type MailHook struct {
	Provider string `json:"provider" enum:"raw,mailgun,sendgrid,postmark,mailjet,brevo"`
	Path     string `json:"path"`
	HasKey   bool   `json:"hasKey"`
}

type MailAccount struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Address     string            `json:"address"`
	Kind        string            `json:"kind" enum:"imap,webhook"`
	Accent      string            `json:"accent" enum:"primary,ok,warn,danger,agent,brand"`
	IMAP        *MailServerConfig `json:"imap,omitempty"`
	SMTP        *MailServerConfig `json:"smtp,omitempty"`
	HasPassword bool              `json:"hasPassword"`
	CanSend     bool              `json:"canSend"`
	Hook        *MailHook         `json:"hook,omitempty"`
	DisplayName string            `json:"displayName"`
	Signature   string            `json:"signature"`
	SendAs      []string          `json:"sendAs"`
	Folders     []string          `json:"folders"`
	Enabled     bool              `json:"enabled"`
	Error       string            `json:"error,omitempty" enum:"auth,connect,server,secret,invalid,storage"`
	// MissingFolders are chosen folders the server no longer has.
	MissingFolders []string `json:"missingFolders,omitempty"`
	SyncedAt       int64    `json:"syncedAt"`
	Unread         int      `json:"unread"`
	Created        int64    `json:"created"`
}

type MailAccountList struct {
	Items  []MailAccount `json:"items"`
	Unread int           `json:"unread"`
	Codes  int           `json:"codes"`
}

type MailAddress struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
}

type MailMessageSummary struct {
	ID          string      `json:"id"`
	Account     string      `json:"account"`
	Folder      string      `json:"folder" enum:"inbox,archive,trash,sent"`
	From        MailAddress `json:"from"`
	Subject     string      `json:"subject"`
	Preview     string      `json:"preview"`
	Code        string      `json:"code,omitempty"`
	Lure        bool        `json:"lure"`
	Unread      bool        `json:"unread"`
	Attachments int         `json:"attachments"`
	At          int64       `json:"at"`
	Alias       string      `json:"alias,omitempty"`
	Leak        bool        `json:"leak"`
	Receipt     bool        `json:"receipt"`
}

type MailMessage struct {
	MailMessageSummary
	MessageID     string        `json:"messageId,omitempty"`
	InReplyTo     string        `json:"inReplyTo,omitempty"`
	References    []string      `json:"references"`
	ReplyTo       string        `json:"replyTo,omitempty"`
	To            []MailAddress `json:"to"`
	Cc            []MailAddress `json:"cc"`
	Body          string        `json:"body"`
	HTML          bool          `json:"html"`
	Source        string        `json:"source" enum:"imap,hook,smtp,sent"`
	HasOriginal   bool          `json:"hasOriginal"`
	Received      int64         `json:"received"`
	Images        int           `json:"images"`
	ImagesAllowed bool          `json:"imagesAllowed"`
	AliasInfo     *MailAliasRef `json:"aliasInfo,omitempty"`
}

type MailMessageList struct {
	Items []MailMessageSummary `json:"items"`
	Next  string               `json:"next,omitempty"`
}

type MailMessagePatch struct {
	Unread *bool   `json:"unread,omitempty"`
	Folder *string `json:"folder,omitempty" enum:"inbox,archive,trash"`
}

type MailFilter struct {
	Account string
	Folder  string
	Alias   string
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

type ImageFetcher interface {
	Image(ctx context.Context, url string) ([]byte, error)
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
}

type Options struct {
	Store   *store.Store
	Secrets secrets.Store
	Fetcher mailbox.Fetcher
	Sender  mailbox.Sender
	Lister  mailbox.Lister
	Watcher mailbox.Watcher
	Images  ImageFetcher
	Config  Config
	Approve func(ctx context.Context, a Approval) (string, error)
	// Auto says whether mail.agentSend auto lets a message go without asking, within the limits of Gate.
	Auto func(ctx context.Context) bool
	// Gate counts what goes out without asking. Without one there are no limits.
	Gate sendlimits.Gate
	Rand io.Reader
	Now  func() time.Time
	Log  *slog.Logger
}

type Service struct {
	st        *store.Store
	secrets   secrets.Store
	fetcher   mailbox.Fetcher
	sender    mailbox.Sender
	lister    mailbox.Lister
	watcher   mailbox.Watcher
	images    ImageFetcher
	cfg       Config
	approve   func(ctx context.Context, a Approval) (string, error)
	auto      func(ctx context.Context) bool
	gate      sendlimits.Gate
	rand      io.Reader
	now       func() time.Time
	log       *slog.Logger
	syncMu    sync.Mutex
	pruneMu   sync.Mutex
	aliasMu   sync.Mutex
	dropMu    sync.Mutex
	drops     map[string]struct{}
	dropOrder []string
	wakeMu    sync.Mutex
	wake      chan struct{}
	pushMu    sync.Mutex
	pushers   map[string]pusher
	onNew     func(ctx context.Context, m NewMail)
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
	if o.Rand == nil {
		o.Rand = rand.Reader
	}
	return &Service{
		st: o.Store, secrets: o.Secrets, fetcher: o.Fetcher, sender: o.Sender, lister: o.Lister, watcher: o.Watcher,
		images: o.Images, cfg: o.Config, approve: o.Approve, auto: o.Auto, gate: cmp.Or[sendlimits.Gate](o.Gate, sendlimits.Open{}), rand: o.Rand, now: o.Now, log: o.Log, pushers: map[string]pusher{}, wake: make(chan struct{}),
	}
}

func (s *Service) OnNew(f func(ctx context.Context, m NewMail)) { s.onNew = f }

type imapJSON struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
	Folder   string `json:"folder,omitempty"`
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

func cleanServer(c *MailServerConfig, withFolder bool) (*MailServerConfig, error) {
	if c == nil {
		return nil, nil
	}
	out := MailServerConfig{
		Host:     strings.ToLower(textcap.Line(c.Host, 253)),
		Port:     c.Port,
		Security: c.Security,
		Username: textcap.Line(c.Username, 320),
	}
	if withFolder {
		out.Folder = textcap.Line(c.Folder, 200)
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

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) toAccount(r db.MailAccount, unread map[string]int) MailAccount {
	a := MailAccount{
		ID: r.ID, Name: r.Name, Address: r.Address, Kind: r.Kind, Accent: r.Accent,
		IMAP: decodeServer(r.Imap), SMTP: decodeServer(r.Smtp), HasPassword: r.SecretID != "",
		DisplayName: r.DisplayName, Signature: r.Signature, Enabled: r.Enabled == 1, Error: r.Error,
		SyncedAt: r.SyncedAt, Unread: unread[r.ID], Created: r.CreatedAt, SendAs: decodeList(r.SendAs), Folders: []string{},
	}
	if a.IMAP != nil {
		a.IMAP.Folder = ""
	}
	if a.SMTP != nil {
		a.SMTP.Folder = ""
		a.CanSend = r.SmtpSecretID != "" || r.SecretID != "" || a.SMTP.Username == ""
	}
	if r.HookID != "" {
		a.Hook = &MailHook{Provider: r.HookProvider, Path: HookPath + r.HookID, HasKey: r.HookSecretID != ""}
	}
	return a
}

const HookPath = "/api/v1/hooks/mail/"

func (s *Service) unread(ctx context.Context) map[string]int {
	rows, _ := s.st.Q.MailUnreadByAccount(ctx)
	m := make(map[string]int, len(rows))
	for _, r := range rows {
		m[r.AccountID] = int(r.Unread)
	}
	return m
}

func (s *Service) Accounts(ctx context.Context) (MailAccountList, error) {
	rows, err := s.st.Q.MailAccountList(ctx)
	if err != nil {
		return MailAccountList{}, err
	}
	un := s.unread(ctx)
	out := MailAccountList{Items: make([]MailAccount, 0, len(rows))}
	for _, r := range rows {
		a := s.withFolders(ctx, s.toAccount(r, un))
		out.Items = append(out.Items, a)
		out.Unread += a.Unread
	}
	codes, _ := s.st.Q.MailCodeCount(ctx)
	out.Codes = int(codes)
	return out, nil
}

func (s *Service) withFolders(ctx context.Context, a MailAccount) MailAccount {
	if a.Kind != KindIMAP {
		return a
	}
	rows, _ := s.st.Q.MailFolderList(ctx, a.ID)
	for _, f := range rows {
		a.Folders = append(a.Folders, f.Folder)
		if f.Missing == 1 {
			a.MissingFolders = append(a.MissingFolders, f.Folder)
		}
	}
	return a
}

func decodeList(s string) []string {
	out := []string{}
	_ = json.Unmarshal([]byte(s), &out)
	if out == nil {
		out = []string{}
	}
	return out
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
			a.Hook = nil
			out.Items = append(out.Items, a)
			out.Unread += a.Unread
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
	return s.withFolders(ctx, s.toAccount(r, s.unread(ctx))), nil
}

type cleaned struct {
	name, address, kind, accent, provider, displayName, signature string
	imap, smtp                                                    *MailServerConfig
	enabled                                                       bool
}

func clean(in MailAccountInput, prev *db.MailAccount) (cleaned, error) {
	c := cleaned{
		name:        textcap.Line(in.Name, 100),
		address:     strings.ToLower(textcap.Line(in.Address, 320)),
		kind:        in.Kind,
		accent:      in.Accent,
		provider:    in.HookProvider,
		displayName: textcap.Line(in.DisplayName, 200),
		signature:   textcap.Clean(in.Signature, 2000),
		enabled:     in.Enabled == nil || *in.Enabled,
	}
	if prev != nil {
		c.kind = prev.Kind
		if in.Enabled == nil {
			c.enabled = prev.Enabled == 1
		}
	}
	if c.accent == "" {
		c.accent = "primary"
	}
	if c.name == "" || !validAddress(c.address) || !slices.Contains(accents, c.accent) {
		return c, ErrInvalid
	}
	var err error
	if c.imap, err = cleanServer(in.IMAP, true); err != nil {
		return c, err
	}
	if c.smtp, err = cleanServer(in.SMTP, false); err != nil {
		return c, err
	}
	switch c.kind {
	case KindIMAP:
		if c.imap == nil || c.imap.Username == "" || c.imap.Folder != "" && !strings.EqualFold(c.imap.Folder, inboxName) {
			return c, ErrInvalid
		}
		c.imap.Folder = ""
		c.provider = ""
	case KindWebhook:
		c.imap = nil
		if !slices.Contains(providers, c.provider) {
			return c, ErrInvalid
		}
	default:
		return c, ErrInvalid
	}
	return c, nil
}

func (s *Service) putSecret(ctx context.Context, id string, kind secrets.Kind, name, user, value string) (string, error) {
	if value == "" && id == "" {
		return "", nil
	}
	if value == "" {
		if _, err := s.secrets.Put(ctx, id, secrets.Secret{Kind: kind, Name: name, Username: user, Note: "Used by Popcan Mail"}); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			return "", err
		}
		return id, nil
	}
	return s.secrets.Put(ctx, id, secrets.Secret{Kind: kind, Name: name, Username: user, Value: value, Note: "Used by Popcan Mail"})
}

func (s *Service) Create(ctx context.Context, in MailAccountInput) (MailAccount, error) {
	c, err := clean(in, nil)
	if err != nil {
		return MailAccount{}, err
	}
	if n, _ := s.st.Q.MailAccountCount(ctx); n >= MaxAccounts {
		return MailAccount{}, ErrFull
	}
	if c.kind == KindIMAP && in.Password == "" {
		return MailAccount{}, ErrInvalid
	}
	if c.kind == KindWebhook && c.provider == "mailgun" && in.SigningKey == "" {
		return MailAccount{}, ErrInvalid
	}
	id := ids.New(accountPrefix)
	var made []string
	undo := func() {
		for _, m := range made {
			_ = s.secrets.Delete(ctx, m)
		}
	}
	user := ""
	if c.imap != nil {
		user = c.imap.Username
	}
	sec, err := s.putSecret(ctx, "", secrets.KindPassword, "Mail · "+c.name, user, in.Password)
	if err != nil {
		return MailAccount{}, err
	}
	if sec != "" {
		made = append(made, sec)
	}
	smtpUser := ""
	if c.smtp != nil {
		smtpUser = c.smtp.Username
	}
	smtpSec, err := s.putSecret(ctx, "", secrets.KindPassword, "Mail · "+c.name+" · SMTP", smtpUser, in.SMTPPassword)
	if err != nil {
		undo()
		return MailAccount{}, err
	}
	if smtpSec != "" {
		made = append(made, smtpSec)
	}
	if c.smtp != nil && c.smtp.Username != "" && sec == "" && smtpSec == "" {
		undo()
		return MailAccount{}, ErrInvalid
	}
	hookID, hookSec := "", ""
	if c.kind == KindWebhook {
		hookID = randomToken()
		if hookSec, err = s.putSecret(ctx, "", secrets.KindKey, "Mail · "+c.name+" · webhook key", "", in.SigningKey); err != nil {
			undo()
			return MailAccount{}, err
		}
		if hookSec != "" {
			made = append(made, hookSec)
		}
	}
	now := s.now().Unix()
	if err := s.st.Q.MailAccountInsert(ctx, db.MailAccountInsertParams{
		ID: id, Name: c.name, Address: c.address, Kind: c.kind, Accent: c.accent, Imap: encodeServer(c.imap), Smtp: encodeServer(c.smtp),
		SecretID: sec, SmtpSecretID: smtpSec, HookProvider: c.provider, HookID: hookID, HookSecretID: hookSec,
		DisplayName: c.displayName, Signature: c.signature, Enabled: b2i(c.enabled), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		undo()
		return MailAccount{}, err
	}
	if c.kind == KindIMAP {
		if err := s.st.Q.MailFolderInsert(ctx, db.MailFolderInsertParams{AccountID: id, Folder: inboxName, Target: FolderInbox}); err != nil {
			return MailAccount{}, err
		}
	}
	s.log.Info("mail account added", "account", id, "kind", c.kind)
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
	if c.kind == KindWebhook && c.provider == "mailgun" && in.SigningKey == "" && prev.HookSecretID == "" {
		return MailAccount{}, ErrInvalid
	}
	user, smtpUser := "", ""
	if c.imap != nil {
		user = c.imap.Username
	}
	if c.smtp != nil {
		smtpUser = c.smtp.Username
	}
	sec, err := s.putSecret(ctx, prev.SecretID, secrets.KindPassword, "Mail · "+c.name, user, in.Password)
	if err != nil {
		return MailAccount{}, err
	}
	smtpSec, err := s.putSecret(ctx, prev.SmtpSecretID, secrets.KindPassword, "Mail · "+c.name+" · SMTP", smtpUser, in.SMTPPassword)
	if err != nil {
		return MailAccount{}, err
	}
	hookSec := prev.HookSecretID
	if c.kind == KindWebhook {
		if hookSec, err = s.putSecret(ctx, prev.HookSecretID, secrets.KindKey, "Mail · "+c.name+" · webhook key", "", in.SigningKey); err != nil {
			return MailAccount{}, err
		}
	}
	if c.imap != nil {
		if old := decodeServer(prev.Imap); old != nil {
			c.imap.Folder = old.Folder
		}
	}
	if err := s.st.Q.MailAccountUpdate(ctx, db.MailAccountUpdateParams{
		Name: c.name, Address: c.address, Accent: c.accent, Imap: encodeServer(c.imap), Smtp: encodeServer(c.smtp),
		SecretID: sec, SmtpSecretID: smtpSec, HookProvider: c.provider, HookSecretID: hookSec,
		DisplayName: c.displayName, Signature: c.signature, Enabled: b2i(c.enabled), UpdatedAt: s.now().Unix(), ID: id,
	}); err != nil {
		return MailAccount{}, err
	}
	old := decodeServer(prev.Imap)
	if old != nil && c.imap != nil && (old.Host != c.imap.Host || old.Username != c.imap.Username) {
		_ = s.st.Q.MailAccountResetSync(ctx, id)
		_ = s.st.Q.MailFolderReset(ctx, id)
	}
	s.stopPush(id)
	return s.Account(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	prev, err := s.st.Q.MailAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := s.st.Q.MailAccountDelete(ctx, id); err != nil {
		return err
	}
	s.stopPush(id)
	for _, sec := range []string{prev.SecretID, prev.SmtpSecretID, prev.HookSecretID} {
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

func (s *Service) ingest(ctx context.Context, acc db.MailAccount, raw []byte, source, folder string, seen bool) (string, error) {
	return s.deliver(ctx, delivery{acc: acc, raw: raw, source: source, folder: folder, seen: seen})
}

type delivery struct {
	acc    db.MailAccount
	raw    []byte
	source string
	folder string
	seen   bool
	rcpts  []string
}

func (s *Service) deliver(ctx context.Context, d delivery) (string, error) {
	p, err := mailparse.Parse(d.raw)
	if err != nil {
		return "", err
	}
	if p.MessageID == "" {
		p.MessageID = syntheticID(d.raw)
	}
	now := s.now()
	at := now
	if !p.Date.IsZero() && p.Date.Before(now.Add(maxClockSkew)) && p.Date.After(time.Unix(0, 0)) {
		at = p.Date
	}
	head := textcap.Clean(p.Text, 2000)
	scan := p.Subject + "\n" + head
	var keep []byte
	if len(d.raw) <= MaxOriginal {
		keep = d.raw
	}
	replyTo := ""
	if len(p.ReplyTo) > 0 {
		replyTo = p.ReplyTo[0].Addr
	}
	accountID, folder := d.acc.ID, d.folder
	var r route
	if d.source != "sent" {
		r = s.route(ctx, p, d.rcpts)
		if r.drop {
			if s.firstDrop(r.alias + "\x00" + p.MessageID) {
				r.apply(ctx)
			}
			return "", nil
		}
		if r.trash {
			folder = FolderTrash
		}
		if r.account != "" {
			accountID = r.account
		}
	}
	id := ids.New(messagePrefix)
	code, lure := msgscan.Code(scan), msgscan.Lure(scan)
	subject, shown, wide := p.Subject, head, code != "" || !Receipt(scan)
	subject, shown = hideBoth(subject, shown, code, wide)
	n, err := s.st.Q.MailMessageInsert(ctx, db.MailMessageInsertParams{
		ID: id, AccountID: accountID, Folder: folder, MessageID: p.MessageID, InReplyTo: p.InReplyTo,
		Refs: jsonOf(nonNil(p.References)), FromName: p.From.Name, FromAddr: p.From.Addr, ReplyTo: replyTo,
		ToAddrs: jsonOf(addrList(p.To)), CcAddrs: jsonOf(addrList(p.Cc)), Subject: p.Subject,
		Preview: textcap.Line(p.Text, previewRunes), Body: p.Text, Html: b2i(p.HTML), Attachments: int64(p.Attachments),
		Code: code, Lure: b2i(lure), Search: searchText(p.From.Name, p.From.Addr, p.Subject, head),
		Unread: b2i(!d.seen), Source: d.source, Raw: keep, At: at.Unix(), CreatedAt: now.Unix(),
		AliasID: r.alias, Leak: b2i(r.leak), Receipt: b2i(Receipt(scan)), Images: jsonOf(nonNil(p.Images)),
		AgentSearch: searchText(p.From.Name, p.From.Addr, subject, shown),
	})
	if err != nil || n == 0 {
		return "", err
	}
	r.apply(ctx)
	s.arrived()
	if d.source != "sent" && folder != FolderSent && s.onNew != nil {
		s.onNew(ctx, NewMail{
			ID: id, Account: accountID, From: p.From.Addr, FromName: p.From.Name, To: recipients(p, d.rcpts),
			Subject: p.Subject, Text: head, Code: code, Lure: lure, Links: p.Links, At: at, Trash: folder == FolderTrash,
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
	// Trash says that a rule put the mail away at once.
	Trash bool
}

func recipients(p mailparse.Message, rcpts []string) []string {
	out := slices.Clone(rcpts)
	for _, list := range [][]mailparse.Address{p.DeliveredTo, p.To, p.Cc} {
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
	if r.Kind != KindIMAP {
		return 0, ErrInvalid
	}
	return s.syncAccount(ctx, r)
}

func (s *Service) syncAccount(ctx context.Context, r db.MailAccount) (int, error) {
	if s.fetcher == nil || s.secrets == nil {
		return 0, ErrUnavailable
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	cfg := decodeServer(r.Imap)
	fail := func(code string) (int, error) {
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
	added, failed, missing := 0, "", 0
	for _, f := range folders {
		n, err := s.syncFolder(ctx, r, srv, f)
		added += n
		gone := errors.Is(err, mailbox.ErrNoFolder)
		if err == nil || gone {
			_ = s.st.Q.MailFolderMissing(ctx, db.MailFolderMissingParams{Missing: b2i(gone), AccountID: r.ID, Folder: f.Folder})
		}
		if gone {
			missing++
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
	s.log.Info("mail synced", "account", r.ID, "added", added, "folders", len(folders), "missing", missing)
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
			seen := m.Seen || f.Target == FolderSent
			id, err := s.ingest(ctx, r, m.Raw, "imap", f.Target, seen)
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

// SyncMailboxes syncs the enabled IMAP mailboxes among ids (every one when ids is empty)
// last synced at least every ago.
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
		if r.Kind != KindIMAP || r.Enabled != 1 || now.Sub(time.Unix(r.SyncedAt, 0)) < every {
			continue
		}
		_, _ = s.syncAccount(ctx, r)
	}
}

func (s *Service) Run(ctx context.Context, tick time.Duration, every func(context.Context) time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	var swept time.Time
	for {
		if now := s.now(); now.Sub(swept) >= time.Hour {
			s.Sweep(ctx)
			swept = now
		}
		s.SyncDue(ctx, every(ctx))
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
	if f.Folder != "" && !slices.Contains(folders, f.Folder) {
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
		Account: f.Account, Allowed: f.view.allowedArg(), Folder: f.Folder, Alias: f.Alias, Codes: b2i(f.Codes),
		Limited: b2i(f.view.agent && f.view.read != ReadAll), Q: strings.ToLower(textcap.Line(f.Q, 100)), Agent: b2i(f.view.agent), Since: since,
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
			ID: r.ID, Account: r.AccountID, Folder: r.Folder, From: MailAddress{Name: r.FromName, Address: r.FromAddr},
			Subject: r.Subject, Preview: r.Preview, Code: r.Code, Lure: r.Lure == 1, Unread: r.Unread == 1,
			Attachments: int(r.Attachments), At: r.At, Alias: r.AliasID, Leak: r.Leak == 1, Receipt: r.Receipt == 1,
		}
		if f.view.agent {
			m.hide()
		}
		out.Items = append(out.Items, m)
	}
	return out, nil
}

func (s *Service) Message(ctx context.Context, id string) (MailMessage, error) {
	m, _, err := s.message(ctx, id)
	return m, err
}

func (s *Service) MessageFor(ctx context.Context, id string, v view) (MailMessage, error) {
	m, _, err := s.message(ctx, id)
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

func (s *Service) message(ctx context.Context, id string) (MailMessage, []string, error) {
	r, err := s.st.Q.MailMessageGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return MailMessage{}, nil, ErrNotFound
	}
	if err != nil {
		return MailMessage{}, nil, err
	}
	m := MailMessage{
		ID: r.ID, Account: r.AccountID, Folder: r.Folder, From: MailAddress{Name: r.FromName, Address: r.FromAddr},
		Subject: r.Subject, Preview: r.Preview, Code: r.Code, Lure: r.Lure == 1, Unread: r.Unread == 1,
		Attachments: int(r.Attachments), At: r.At, Alias: r.AliasID, Leak: r.Leak == 1, Receipt: r.Receipt == 1,
		MessageID: r.MessageID, InReplyTo: r.InReplyTo, ReplyTo: r.ReplyTo, Body: r.Body, HTML: r.Html == 1,
		Source: r.Source, HasOriginal: r.HasRaw, References: []string{}, To: []MailAddress{}, Cc: []MailAddress{},
		Received: r.CreatedAt,
	}
	_ = json.Unmarshal([]byte(r.Refs), &m.References)
	_ = json.Unmarshal([]byte(r.ToAddrs), &m.To)
	_ = json.Unmarshal([]byte(r.CcAddrs), &m.Cc)
	images := decodeList(r.Images)
	m.Images = len(images)
	if strings.HasSuffix(m.MessageID, "@popcan.invalid") && strings.HasPrefix(m.MessageID, "sha256-") {
		m.MessageID = ""
	}
	if r.AliasID != "" {
		if a, err := s.st.Q.MailAliasGet(ctx, r.AliasID); err == nil {
			ref := aliasRef(a)
			ref.Leaks = s.leakCount(ctx, a.ID)
			m.AliasInfo = &ref
		}
	}
	if m.Images > 0 {
		m.ImagesAllowed = s.imagesAllowed(ctx, m.From.Address)
	}
	return m, images, nil
}

func (s *Service) Patch(ctx context.Context, id string, p MailMessagePatch) (MailMessage, error) {
	return s.PatchFor(ctx, id, p, view{})
}

func (s *Service) PatchFor(ctx context.Context, id string, p MailMessagePatch, v view) (MailMessage, error) {
	if p.Folder != nil && (!slices.Contains(folders, *p.Folder) || *p.Folder == FolderSent) {
		return MailMessage{}, ErrInvalid
	}
	if _, err := s.MessageFor(ctx, id, v); err != nil {
		return MailMessage{}, err
	}
	if p.Unread != nil {
		n, err := s.st.Q.MailMessageSetUnread(ctx, db.MailMessageSetUnreadParams{Unread: b2i(*p.Unread), ID: id})
		if err != nil {
			return MailMessage{}, err
		}
		if n == 0 {
			return MailMessage{}, ErrNotFound
		}
	}
	if p.Folder != nil {
		n, err := s.st.Q.MailMessageSetFolder(ctx, db.MailMessageSetFolderParams{Folder: *p.Folder, ID: id})
		if err != nil {
			return MailMessage{}, err
		}
		if n == 0 {
			return MailMessage{}, ErrNotFound
		}
	}
	return s.MessageFor(ctx, id, v)
}

func (s *Service) Remove(ctx context.Context, id string) (bool, error) {
	return s.RemoveFor(ctx, id, view{})
}

func (s *Service) RemoveFor(ctx context.Context, id string, v view) (bool, error) {
	m, err := s.MessageFor(ctx, id, v)
	if err != nil {
		return false, err
	}
	if m.Folder != FolderTrash {
		_, err := s.st.Q.MailMessageSetFolder(ctx, db.MailMessageSetFolderParams{Folder: FolderTrash, ID: id})
		return false, err
	}
	_, err = s.st.Q.MailMessageDelete(ctx, id)
	return true, err
}

func (s *Service) Original(ctx context.Context, id string) ([]byte, error) {
	return s.OriginalFor(ctx, id, view{})
}

func (s *Service) OriginalFor(ctx context.Context, id string, v view) ([]byte, error) {
	if v.agent {
		return nil, ErrForbidden
	}
	if _, err := s.MessageFor(ctx, id, v); err != nil {
		return nil, err
	}
	raw, err := s.st.Q.MailMessageRaw(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, ErrNoOriginal
	}
	return raw, nil
}

func (s *Service) UnreadCount(ctx context.Context) int {
	n := 0
	for _, v := range s.unread(ctx) {
		n += v
	}
	return n
}
