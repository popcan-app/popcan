package mail

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound    = errors.New("mail: not found")
	ErrInvalid     = errors.New("mail: invalid input")
	ErrFull        = errors.New("mail: too many mailboxes")
	ErrNoSMTP      = errors.New("mail: this mailbox cannot send")
	ErrNoOriginal  = errors.New("mail: the original was not kept")
	ErrSend        = errors.New("mail: the server did not take the message")
	ErrUnavailable = errors.New("mail: mail sync is not connected")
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
)

var (
	accents   = []string{"primary", "ok", "warn", "danger", "agent", "brand"}
	providers = []string{"raw", "mailgun", "sendgrid", "postmark"}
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
	HookProvider string            `json:"hookProvider,omitempty" enum:"raw,mailgun,sendgrid,postmark"`
	SigningKey   string            `json:"signingKey,omitempty" maxLength:"4096"`
	DisplayName  string            `json:"displayName,omitempty" maxLength:"200"`
	Signature    string            `json:"signature,omitempty" maxLength:"2000"`
	Enabled      *bool             `json:"enabled,omitempty"`
}

type MailHook struct {
	Provider string `json:"provider" enum:"raw,mailgun,sendgrid,postmark"`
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
	Enabled     bool              `json:"enabled"`
	Error       string            `json:"error,omitempty" enum:"auth,connect,server,secret,invalid"`
	SyncedAt    int64             `json:"syncedAt"`
	Unread      int               `json:"unread"`
	Created     int64             `json:"created"`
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
}

type MailMessage struct {
	MailMessageSummary
	MessageID   string        `json:"messageId,omitempty"`
	InReplyTo   string        `json:"inReplyTo,omitempty"`
	References  []string      `json:"references"`
	ReplyTo     string        `json:"replyTo,omitempty"`
	To          []MailAddress `json:"to"`
	Cc          []MailAddress `json:"cc"`
	Body        string        `json:"body"`
	HTML        bool          `json:"html"`
	Source      string        `json:"source" enum:"imap,hook,sent"`
	HasOriginal bool          `json:"hasOriginal"`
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
	Codes   bool
	Q       string
	Cursor  string
	Limit   int
}

type Options struct {
	Store   *store.Store
	Secrets secrets.Store
	Fetcher mailbox.Fetcher
	Sender  mailbox.Sender
	Now     func() time.Time
	Log     *slog.Logger
}

type Service struct {
	st      *store.Store
	secrets secrets.Store
	fetcher mailbox.Fetcher
	sender  mailbox.Sender
	now     func() time.Time
	log     *slog.Logger
	syncMu  sync.Mutex
	pruneMu sync.Mutex
	onNew   func(ctx context.Context, n int)
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = store.NopLogger()
	}
	return &Service{st: o.Store, secrets: o.Secrets, fetcher: o.Fetcher, sender: o.Sender, now: o.Now, log: o.Log}
}

func (s *Service) OnNew(f func(ctx context.Context, n int)) { s.onNew = f }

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
		SyncedAt: r.SyncedAt, Unread: unread[r.ID], Created: r.CreatedAt,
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
		a := s.toAccount(r, un)
		out.Items = append(out.Items, a)
		out.Unread += a.Unread
	}
	codes, _ := s.st.Q.MailCodeCount(ctx)
	out.Codes = int(codes)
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
	return s.toAccount(r, s.unread(ctx)), nil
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
		if c.imap == nil || c.imap.Username == "" {
			return c, ErrInvalid
		}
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
	if err := s.st.Q.MailAccountUpdate(ctx, db.MailAccountUpdateParams{
		Name: c.name, Address: c.address, Accent: c.accent, Imap: encodeServer(c.imap), Smtp: encodeServer(c.smtp),
		SecretID: sec, SmtpSecretID: smtpSec, HookProvider: c.provider, HookSecretID: hookSec,
		DisplayName: c.displayName, Signature: c.signature, Enabled: b2i(c.enabled), UpdatedAt: s.now().Unix(), ID: id,
	}); err != nil {
		return MailAccount{}, err
	}
	old := decodeServer(prev.Imap)
	if old != nil && c.imap != nil && (old.Host != c.imap.Host || old.Username != c.imap.Username || old.Folder != c.imap.Folder) {
		_ = s.st.Q.MailAccountResetSync(ctx, id)
	}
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
	p, err := mailparse.Parse(raw)
	if err != nil {
		return "", err
	}
	if p.MessageID == "" {
		p.MessageID = syntheticID(raw)
	}
	now := s.now()
	at := now
	if !p.Date.IsZero() && p.Date.Before(now.Add(maxClockSkew)) && p.Date.After(time.Unix(0, 0)) {
		at = p.Date
	}
	head := textcap.Clean(p.Text, 2000)
	scan := p.Subject + "\n" + head
	var keep []byte
	if len(raw) <= MaxOriginal {
		keep = raw
	}
	replyTo := ""
	if len(p.ReplyTo) > 0 {
		replyTo = p.ReplyTo[0].Addr
	}
	id := ids.New(messagePrefix)
	n, err := s.st.Q.MailMessageInsert(ctx, db.MailMessageInsertParams{
		ID: id, AccountID: acc.ID, Folder: folder, MessageID: p.MessageID, InReplyTo: p.InReplyTo,
		Refs: jsonOf(nonNil(p.References)), FromName: p.From.Name, FromAddr: p.From.Addr, ReplyTo: replyTo,
		ToAddrs: jsonOf(addrList(p.To)), CcAddrs: jsonOf(addrList(p.Cc)), Subject: p.Subject,
		Preview: textcap.Line(p.Text, previewRunes), Body: p.Text, Html: b2i(p.HTML), Attachments: int64(p.Attachments),
		Code: msgscan.Code(scan), Lure: b2i(msgscan.Lure(scan)), Search: searchText(p.From.Name, p.From.Addr, p.Subject, head),
		Unread: b2i(!seen), Source: source, Raw: keep, At: at.Unix(), CreatedAt: now.Unix(),
	})
	if err != nil || n == 0 {
		return "", err
	}
	return id, nil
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
	cur := mailbox.Cursor{UIDValidity: uint32(r.UidValidity), LastUID: uint32(r.LastUid)}
	added := 0
	for range fetchRounds {
		msgs, next, err := s.fetcher.Fetch(ctx, srv, cfg.Folder, cur, fetchBatch)
		if err != nil {
			if added > 0 {
				s.notify(ctx, added)
			}
			return fail(classify(err))
		}
		for _, m := range msgs {
			if id, err := s.ingest(ctx, r, m.Raw, "imap", FolderInbox, m.Seen); err == nil && id != "" {
				added++
			}
		}
		cur = next
		if err := s.st.Q.MailAccountSyncState(ctx, db.MailAccountSyncStateParams{Error: "", SyncedAt: s.now().Unix(), UidValidity: int64(cur.UIDValidity), LastUid: int64(cur.LastUID), ID: r.ID}); err != nil {
			return added, err
		}
		if len(msgs) < fetchBatch {
			break
		}
	}
	if added > 0 {
		s.prune(ctx)
		s.notify(ctx, added)
	}
	s.log.Info("mail synced", "account", r.ID, "added", added)
	return added, nil
}

func (s *Service) notify(ctx context.Context, n int) {
	if s.onNew != nil {
		s.onNew(ctx, n)
	}
}

func (s *Service) SyncDue(ctx context.Context, every time.Duration) {
	rows, err := s.st.Q.MailAccountList(ctx)
	if err != nil {
		return
	}
	now := s.now()
	for _, r := range rows {
		if ctx.Err() != nil {
			return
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
	for {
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
	lim := page.Limit(f.Limit)
	rows, err := s.st.Q.MailMessageList(ctx, db.MailMessageListParams{
		Account: f.Account, Folder: f.Folder, Codes: b2i(f.Codes), Q: strings.ToLower(textcap.Line(f.Q, 100)),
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
		out.Items = append(out.Items, MailMessageSummary{
			ID: r.ID, Account: r.AccountID, Folder: r.Folder, From: MailAddress{Name: r.FromName, Address: r.FromAddr},
			Subject: r.Subject, Preview: r.Preview, Code: r.Code, Lure: r.Lure == 1, Unread: r.Unread == 1,
			Attachments: int(r.Attachments), At: r.At,
		})
	}
	return out, nil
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
		ID: r.ID, Account: r.AccountID, Folder: r.Folder, From: MailAddress{Name: r.FromName, Address: r.FromAddr},
		Subject: r.Subject, Preview: r.Preview, Code: r.Code, Lure: r.Lure == 1, Unread: r.Unread == 1,
		Attachments: int(r.Attachments), At: r.At,
		MessageID: r.MessageID, InReplyTo: r.InReplyTo, ReplyTo: r.ReplyTo, Body: r.Body, HTML: r.Html == 1,
		Source: r.Source, HasOriginal: r.HasRaw, References: []string{}, To: []MailAddress{}, Cc: []MailAddress{},
	}
	_ = json.Unmarshal([]byte(r.Refs), &m.References)
	_ = json.Unmarshal([]byte(r.ToAddrs), &m.To)
	_ = json.Unmarshal([]byte(r.CcAddrs), &m.Cc)
	if strings.HasSuffix(m.MessageID, "@popcan.invalid") && strings.HasPrefix(m.MessageID, "sha256-") {
		m.MessageID = ""
	}
	return m, nil
}

func (s *Service) Patch(ctx context.Context, id string, p MailMessagePatch) (MailMessage, error) {
	if p.Folder != nil && (!slices.Contains(folders, *p.Folder) || *p.Folder == FolderSent) {
		return MailMessage{}, ErrInvalid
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
	return s.Message(ctx, id)
}

func (s *Service) Remove(ctx context.Context, id string) (bool, error) {
	m, err := s.Message(ctx, id)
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
