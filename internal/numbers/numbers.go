package numbers

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound    = errors.New("numbers: not found")
	ErrInvalid     = errors.New("numbers: invalid input")
	ErrFull        = errors.New("numbers: too many services")
	ErrNoSMS       = errors.New("numbers: this line cannot send SMS")
	ErrSend        = errors.New("numbers: the provider did not take the message")
	ErrProvider    = errors.New("numbers: the provider refused the credentials")
	ErrHookUnknown = errors.New("numbers: unknown hook")
	ErrHookAuth    = errors.New("numbers: hook signature rejected")
	ErrHookBad     = errors.New("numbers: malformed hook")
)

const (
	MaxAccounts    = 20
	MaxMessages    = 100000
	threadMessages = 200
	readerName     = "Numbers"
	HookPath       = "/api/v1/hooks/numbers/"
	pollBack       = 24 * time.Hour
	errAuth        = "auth"
	errConnect     = "connect"
	errProvider    = "provider"
	errSecret      = "secret"
)

var accents = []string{"primary", "ok", "warn", "danger", "agent", "brand"}

type NumbersAccountInput struct {
	Provider  string `json:"provider" enum:"zadarma,twilio,telnyx"`
	Name      string `json:"name" maxLength:"100"`
	Account   string `json:"account,omitempty" maxLength:"200"`
	Secret    string `json:"secret,omitempty" maxLength:"4096"`
	PublicKey string `json:"publicKey,omitempty" maxLength:"200"`
}

type NumbersAccount struct {
	ID        string `json:"id"`
	Provider  string `json:"provider" enum:"zadarma,twilio,telnyx"`
	Name      string `json:"name"`
	Account   string `json:"account,omitempty"`
	HasSecret bool   `json:"hasSecret"`
	PublicKey string `json:"publicKey,omitempty"`
	HookPath  string `json:"hookPath"`
	Polls     bool   `json:"polls"`
	Error     string `json:"error,omitempty" enum:"auth,connect,provider,secret"`
	CheckedAt int64  `json:"checkedAt"`
	Created   int64  `json:"created"`
}

type NumbersLine struct {
	ID       string   `json:"id"`
	Account  string   `json:"account"`
	Provider string   `json:"provider" enum:"zadarma,twilio,telnyx"`
	Number   string   `json:"number"`
	Label    string   `json:"label"`
	Accent   string   `json:"accent" enum:"primary,ok,warn,danger,agent,brand"`
	Caps     []string `json:"caps"`
	Enabled  bool     `json:"enabled"`
	PolledAt int64    `json:"polledAt"`
	Created  int64    `json:"created"`
}

type NumbersLineInput struct {
	Label   string `json:"label" maxLength:"60"`
	Accent  string `json:"accent,omitempty" enum:"primary,ok,warn,danger,agent,brand"`
	Enabled bool   `json:"enabled"`
}

type NumbersOverview struct {
	Accounts []NumbersAccount `json:"accounts"`
	Lines    []NumbersLine    `json:"lines"`
	Unread   int              `json:"unread"`
	Threads  int              `json:"threads"`
	Blocked  []string         `json:"blocked"`
}

type SmsThread struct {
	ID       string `json:"id"`
	Line     string `json:"line"`
	Peer     string `json:"peer"`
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
	Source    string `json:"source" enum:"hook,poll,sent"`
	At        int64  `json:"at"`
}

type SmsThreadDetail struct {
	SmsThread
	Messages []SmsMessage `json:"messages"`
}

type NumbersCall struct {
	ID        string `json:"id"`
	Line      string `json:"line"`
	Peer      string `json:"peer"`
	Direction string `json:"direction" enum:"in,out"`
	Status    string `json:"status" enum:"ringing,answered,completed,missed,busy,failed"`
	Duration  int    `json:"duration"`
	At        int64  `json:"at"`
}

type SmsSendInput struct {
	Line string `json:"line" maxLength:"40"`
	To   string `json:"to" maxLength:"64"`
	Text string `json:"text" maxLength:"1600"`
}

type Options struct {
	Store     *store.Store
	Secrets   secrets.Store
	Providers []telephony.Provider
	Now       func() time.Time
	Log       *slog.Logger
}

type Service struct {
	st        *store.Store
	secrets   secrets.Store
	providers map[string]telephony.Provider
	now       func() time.Time
	log       *slog.Logger
	onNew     func(ctx context.Context, line string, codes int)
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
	return &Service{st: o.Store, secrets: o.Secrets, providers: ps, now: o.Now, log: o.Log}
}

func (s *Service) OnNew(f func(ctx context.Context, line string, codes int)) { s.onNew = f }

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) toAccount(r db.TelAccount) NumbersAccount {
	_, polls := s.providers[r.Provider].(telephony.Poller)
	return NumbersAccount{
		ID: r.ID, Provider: r.Provider, Name: r.Name, Account: r.Account, HasSecret: r.SecretID != "", PublicKey: r.PublicKey,
		HookPath: HookPath + r.HookID, Polls: polls, Error: r.Error, CheckedAt: r.CheckedAt, Created: r.CreatedAt,
	}
}

func toLine(r db.TelLine, provider string) NumbersLine {
	l := NumbersLine{ID: r.ID, Account: r.AccountID, Provider: provider, Number: r.Number, Label: r.Label, Accent: r.Accent, Caps: []string{}, Enabled: r.Enabled == 1, PolledAt: r.PolledAt, Created: r.CreatedAt}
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
	out := NumbersOverview{Accounts: make([]NumbersAccount, 0, len(accs)), Lines: make([]NumbersLine, 0, len(lines)), Blocked: []string{}}
	prov := map[string]string{}
	for _, a := range accs {
		out.Accounts = append(out.Accounts, s.toAccount(a))
		prov[a.ID] = a.Provider
	}
	for _, l := range lines {
		out.Lines = append(out.Lines, toLine(l, prov[l.AccountID]))
	}
	un, _ := s.st.Q.TelUnread(ctx)
	out.Unread = int(un)
	n, _ := s.st.Q.TelThreadCount(ctx)
	out.Threads = int(n)
	if b, err := s.st.Q.TelBlockedList(ctx); err == nil {
		out.Blocked = b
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

func (s *Service) cleanAccount(in NumbersAccountInput) (NumbersAccountInput, error) {
	in.Name = textcap.Line(in.Name, 100)
	in.Account = textcap.Line(in.Account, 200)
	in.PublicKey = strings.TrimSpace(in.PublicKey)
	if _, ok := s.providers[in.Provider]; !ok || in.Name == "" {
		return in, ErrInvalid
	}
	switch in.Provider {
	case "zadarma", "twilio":
		if in.Account == "" {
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
	return telephony.Credentials{Account: r.Account, Secret: sec, Key: r.PublicKey}, nil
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
	in, err := s.cleanAccount(in)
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
	nums, err := p.Numbers(ctx, telephony.Credentials{Account: in.Account, Secret: in.Secret, Key: in.PublicKey})
	if err != nil {
		s.log.Warn("numbers connect failed", "provider", in.Provider, "error", errCode(err))
		return NumbersAccount{}, ErrProvider
	}
	secID, err := s.secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "Numbers · " + in.Name, Username: in.Account, Value: in.Secret, Note: "Used by Popcan Numbers (" + in.Provider + ")"})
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
	if in, err = s.cleanAccount(in); err != nil {
		return NumbersAccount{}, err
	}
	secID := r.SecretID
	if _, err := s.secrets.Put(ctx, secID, secrets.Secret{Kind: secrets.KindKey, Name: "Numbers · " + in.Name, Username: in.Account, Value: in.Secret, Note: "Used by Popcan Numbers (" + in.Provider + ")"}); err != nil {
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
	now := s.now().Unix()
	cred, err := s.creds(ctx, r)
	var nums []telephony.Number
	if err == nil {
		nums, err = s.providers[r.Provider].Numbers(ctx, cred)
	}
	if err != nil {
		_ = s.st.Q.TelAccountSetError(ctx, db.TelAccountSetErrorParams{Error: errCode(err), CheckedAt: now, ID: id})
		return s.Account(ctx, id)
	}
	if err := s.storeNumbers(ctx, id, nums); err != nil {
		return NumbersAccount{}, err
	}
	_ = s.st.Q.TelAccountSetError(ctx, db.TelAccountSetErrorParams{Error: "", CheckedAt: now, ID: id})
	return s.Account(ctx, id)
}

func (s *Service) Disconnect(ctx context.Context, id string) error {
	r, err := s.st.Q.TelAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := s.st.Q.TelAccountDelete(ctx, id); err != nil {
		return err
	}
	if r.SecretID != "" {
		_ = s.secrets.Delete(ctx, r.SecretID)
	}
	s.log.Info("numbers service removed", "account", id)
	return nil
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
	peer := m.From
	if m.Direction == telephony.Out {
		peer = m.To
	}
	peer = telephony.Normalize(peer)
	if peer == "" {
		return false, ErrInvalid
	}
	text := textcap.Clean(m.Text, telephony.MaxText)
	if m.Direction == telephony.In {
		if n, _ := s.st.Q.TelIsBlocked(ctx, peer); n > 0 {
			s.log.Info("sms from a blocked number dropped", "line", line.ID)
			return false, nil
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
	dir := string(m.Direction)
	unread := b2i(m.Direction == telephony.In)
	added := false
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		tid, err := q.TelThreadUpsert(ctx, db.TelThreadUpsertParams{
			ID: ids.New("tt_"), LineID: line.ID, Peer: peer, LastText: textcap.Line(text, 200), LastDir: dir, LastAt: at.Unix(),
			Unread: unread, HasCode: b2i(code != ""), Lure: b2i(lure),
		})
		if err != nil {
			return err
		}
		n, err := q.TelMessageInsert(ctx, db.TelMessageInsertParams{
			ID: ids.New("ts_"), ThreadID: tid, Direction: dir, Text: text, Code: code, Lure: b2i(lure),
			RemoteID: textcap.Line(m.RemoteID, 64), Source: source, At: at.Unix(), CreatedAt: s.now().Unix(),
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
		return nil
	})
	if err != nil || !added {
		return false, err
	}
	if m.Direction == telephony.In && s.onNew != nil {
		codes := 0
		if code != "" {
			codes = 1
		}
		s.onNew(ctx, line.ID, codes)
	}
	return true, nil
}

func (s *Service) prune(ctx context.Context) {
	n, err := s.st.Q.TelMessageCount(ctx)
	if err == nil && n > MaxMessages {
		_ = s.st.Q.TelMessagePrune(ctx, n-MaxMessages)
	}
}

func (s *Service) lineFor(ctx context.Context, account, number string) (db.TelLine, bool) {
	rows, err := s.st.Q.TelLineByNumber(ctx, db.TelLineByNumberParams{AccountID: account, Number: number})
	if err != nil || len(rows) == 0 {
		return db.TelLine{}, false
	}
	return rows[0], true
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
	added := 0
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
			line, ok := s.lineFor(ctx, r.ID, telephony.Normalize(own))
			if !ok || line.Enabled != 1 {
				continue
			}
			if ok, err := s.ingest(ctx, line, *ev.Message, "hook"); err == nil && ok {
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
	return reply, nil
}

func (s *Service) recordCall(ctx context.Context, account string, c telephony.Call) {
	own, peer := c.To, c.From
	if c.Direction == telephony.Out {
		own, peer = c.From, c.To
	}
	line, ok := s.lineFor(ctx, account, telephony.Normalize(own))
	peer = telephony.Normalize(peer)
	if !ok || peer == "" {
		return
	}
	at := c.At
	if at.IsZero() {
		at = s.now()
	}
	_, _ = s.st.Q.TelCallInsert(ctx, db.TelCallInsertParams{
		ID: ids.New("tc_"), LineID: line.ID, Peer: peer, Direction: string(c.Direction), Status: string(c.Status),
		Duration: int64(c.Duration / time.Second), RemoteID: textcap.Line(c.RemoteID, 64), At: at.Unix(),
	})
}

func (s *Service) PollAll(ctx context.Context) {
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
		if !ok || ctx.Err() != nil {
			continue
		}
		cred, err := s.creds(ctx, a)
		if err != nil {
			_ = s.st.Q.TelAccountSetError(ctx, db.TelAccountSetErrorParams{Error: errSecret, CheckedAt: s.now().Unix(), ID: a.ID})
			continue
		}
		failed := ""
		for _, l := range lines {
			if l.AccountID != a.ID || l.Enabled != 1 || !strings.Contains(l.Caps, `"sms"`) {
				continue
			}
			since := time.Unix(max(l.PolledAt, l.CreatedAt), 0).Add(-pollBack)
			started := s.now()
			msgs, err := p.Poll(ctx, cred, l.Number, since)
			if err != nil {
				failed = errCode(err)
				continue
			}
			added := 0
			for _, m := range msgs {
				if m.Direction != telephony.In || telephony.Normalize(m.To) != l.Number {
					continue
				}
				if ok, err := s.ingest(ctx, l, m, "poll"); err == nil && ok {
					added++
				}
			}
			_ = s.st.Q.TelLineSetPolled(ctx, db.TelLineSetPolledParams{PolledAt: started.Unix(), ID: l.ID})
			if added > 0 {
				s.log.Info("sms polled", "line", l.ID, "added", added)
			}
		}
		_ = s.st.Q.TelAccountSetError(ctx, db.TelAccountSetErrorParams{Error: failed, CheckedAt: s.now().Unix(), ID: a.ID})
	}
	s.prune(ctx)
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.PollAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) Threads(ctx context.Context, line, cursor string, limit int) (SmsThreadList, error) {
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
	out := SmsThreadList{Items: make([]SmsThread, 0, min(lim, len(rows)))}
	if len(rows) > lim {
		rows = rows[:lim]
		out.Next = page.Cursor{At: rows[lim-1].LastAt, ID: rows[lim-1].ID}.String()
	}
	for _, r := range rows {
		out.Items = append(out.Items, toThread(r, blocked))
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

func toThread(r db.TelThread, blocked map[string]bool) SmsThread {
	return SmsThread{ID: r.ID, Line: r.LineID, Peer: r.Peer, LastText: r.LastText, LastDir: r.LastDir, LastAt: r.LastAt, Unread: int(r.Unread), HasCode: r.HasCode == 1, Lure: r.Lure == 1, Blocked: blocked[r.Peer]}
}

func (s *Service) Thread(ctx context.Context, id string) (SmsThreadDetail, error) {
	r, err := s.st.Q.TelThreadGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return SmsThreadDetail{}, ErrNotFound
	}
	if err != nil {
		return SmsThreadDetail{}, err
	}
	msgs, err := s.st.Q.TelMessages(ctx, db.TelMessagesParams{ThreadID: id, Limit: threadMessages})
	if err != nil {
		return SmsThreadDetail{}, err
	}
	d := SmsThreadDetail{SmsThread: toThread(r, s.blockedSet(ctx)), Messages: make([]SmsMessage, 0, len(msgs))}
	for _, m := range msgs {
		d.Messages = append(d.Messages, SmsMessage{ID: m.ID, Direction: m.Direction, Text: m.Text, Code: m.Code, Lure: m.Lure == 1, Source: m.Source, At: m.At})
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
	return nil
}

func (s *Service) DeleteThread(ctx context.Context, id string) error {
	n, err := s.st.Q.TelThreadDelete(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) Block(ctx context.Context, number string, on bool) error {
	n := telephony.Normalize(number)
	if n == "" {
		return ErrInvalid
	}
	if on {
		return s.st.Q.TelBlock(ctx, db.TelBlockParams{Number: n, CreatedAt: s.now().Unix()})
	}
	return s.st.Q.TelUnblock(ctx, n)
}

func (s *Service) Send(ctx context.Context, in SmsSendInput) (SmsThreadDetail, error) {
	l, err := s.st.Q.TelLineGet(ctx, in.Line)
	if errors.Is(err, sql.ErrNoRows) {
		return SmsThreadDetail{}, ErrNotFound
	}
	if err != nil {
		return SmsThreadDetail{}, err
	}
	if l.Enabled != 1 || !strings.Contains(l.Caps, `"sms"`) {
		return SmsThreadDetail{}, ErrNoSMS
	}
	to := telephony.Normalize(in.To)
	text := textcap.Clean(in.Text, telephony.MaxText)
	if !strings.HasPrefix(to, "+") || text == "" {
		return SmsThreadDetail{}, ErrInvalid
	}
	a, err := s.st.Q.TelAccountGet(ctx, l.AccountID)
	if err != nil {
		return SmsThreadDetail{}, err
	}
	cred, err := s.creds(ctx, a)
	if err != nil {
		return SmsThreadDetail{}, ErrSend
	}
	m, err := s.providers[a.Provider].Send(ctx, cred, l.Number, to, text)
	if err != nil {
		s.log.Warn("sms send failed", "line", l.ID, "error", errCode(err))
		return SmsThreadDetail{}, ErrSend
	}
	m.Direction, m.From, m.To, m.At = telephony.Out, l.Number, to, s.now()
	if _, err := s.ingest(ctx, l, m, "sent"); err != nil {
		return SmsThreadDetail{}, err
	}
	s.log.Info("sms sent", "line", l.ID)
	t, err := s.st.Q.TelThreadByPeer(ctx, db.TelThreadByPeerParams{LineID: l.ID, Peer: to})
	if err != nil {
		return SmsThreadDetail{}, err
	}
	return s.Thread(ctx, t.ID)
}

func (s *Service) Calls(ctx context.Context, limit int) ([]NumbersCall, error) {
	rows, err := s.st.Q.TelCallList(ctx, int64(page.Limit(limit)))
	if err != nil {
		return nil, err
	}
	out := make([]NumbersCall, 0, len(rows))
	for _, r := range rows {
		out = append(out, NumbersCall{ID: r.ID, Line: r.LineID, Peer: r.Peer, Direction: r.Direction, Status: r.Status, Duration: int(r.Duration), At: r.At})
	}
	return out, nil
}

func (s *Service) Unread(ctx context.Context) int {
	n, _ := s.st.Q.TelUnread(ctx)
	return int(n)
}
