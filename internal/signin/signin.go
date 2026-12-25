package signin

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/idna"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/vault"
)

var (
	ErrInvalid   = errors.New("signin: invalid request")
	ErrNotFound  = errors.New("signin: no such sign-in request of yours")
	ErrClosed    = errors.New("signin: this request is already answered or expired")
	ErrPlain     = errors.New("signin: the answer is not encrypted for this request")
	ErrFull      = errors.New("signin: too many sign-in requests are waiting for the owner")
	ErrReference = errors.New("signin: this reference does not give you that field; call credentials_request first")
	ErrUsed      = errors.New("signin: this value was good for one time and is used or too old; ask again")
	ErrRefused   = errors.New("signin: nothing was typed")
	ErrByOwner   = errors.New("signin: the owner signed in on the phone themselves")
	ErrStorage   = errors.New("signin: storage failure")
)

const (
	Asker = "signin"

	StatusPending  = "pending"
	StatusAnswered = "answered"
	StatusDenied   = "denied"
	StatusExpired  = "expired"

	KindLogin    = "login"
	KindPassword = "password"
	KindCode     = "code"
	KindSecret   = "secret"

	LiveTTL       = 10 * time.Minute
	UnattendedTTL = 24 * time.Hour
	CodeTTL       = 10 * time.Minute
	GrantTTL      = 24 * time.Hour
	MaskTTL       = 30 * 24 * time.Hour
	MaxFields     = 8
	MaxValue      = 4096
	MaxReason     = 500
	maxFieldName  = 60
	maxOpen       = 5
	codeEvery     = 3 * time.Second
	// ApprovedTTL is how long an answer of the owner lets the same caller wait for a call with the code.
	ApprovedTTL = 30 * time.Minute
	// OnceTTL is how long a sign-in the owner typed for one time waits to be typed, in memory alone.
	OnceTTL = 30 * time.Minute
	// OwnTTL is how long the owner has at least to sign in on the phone themselves.
	OwnTTL = 30 * time.Minute
)

// Caller is who asks, and the only one whose grants a reference opens.
type Caller struct {
	Key   string
	Label string
	Chat  string
	Run   string
	// After is the run whose answered request this caller may take over, once, as the run Adopt.
	After string
	Adopt string
	// Reader is agents, mcp or skills, for whom Stash entries say whether they may be used; empty for the owner.
	Reader string
	// Unattended callers have nobody at the other end: the request waits in the Inbox and the caller goes on.
	Unattended bool
	// Code answers a one-time code that already arrived for the caller's work, or nothing.
	Code func(ctx context.Context, app, site string) string
}

type Request struct {
	App    string
	Site   string
	Fields []string
	Reason string
	// Again asks the owner even when Stash has the values, because the saved ones were refused.
	Again bool
	// Slot is the declared Stash slot the values come from. Nothing else in Stash is tried for them.
	Slot *Slot
}

type Slot struct {
	Key     string
	Profile int
	Title   string
	Card    bool
}

func (s Slot) ref() string { return s.Key + ":" + strconv.Itoa(s.Profile) }

func slotRef(s string) (key string, profile int64, ok bool) {
	key, n, ok := strings.Cut(s, ":")
	if !ok || key == "" {
		return "", 0, false
	}
	profile, err := strconv.ParseInt(n, 10, 32)
	return key, profile, err == nil
}

// plain fields are typed like the others but stay readable afterwards: they are names and dates, not secrets.
func plain(field string) bool {
	return fieldOf(field).Kind == KindLogin || field == "card holder" || field == "card expiry"
}

type SignInField struct {
	Name string `json:"name"`
	Kind string `json:"kind" enum:"login,password,code,secret"`
}

func fieldOf(name string) SignInField {
	switch name {
	case KindLogin, KindPassword, KindCode:
		return SignInField{Name: name, Kind: name}
	}
	return SignInField{Name: name, Kind: KindSecret}
}

type source struct {
	Entry string `json:"entry,omitempty"`
	Part  string `json:"part"`
}

type Ticket struct {
	ID        string
	Status    string
	Reference string
	Fields    []string
	Asked     []string
	ExpiresAt int64
	App       string
	Site      string
	Label     string
	Who       string
	Reason    string
	PublicKey string
	Changed   bool
	Chat      string
	Run       string
	Caller    string

	Unattended bool
	nonce      string
	signers    []string
	sources    map[string]source
	reader     string
	item       string
	closedAt   int64
	told       bool
	client     bool
	slot       string
	// ByOwner says that the owner signs in on the phone themselves, or did once the request is answered.
	ByOwner bool
}

// Told is true once the outcome was handed to whoever asked.
func (t Ticket) Told() bool { return t.told }

// Item is the copy of the request in the Inbox.
func (t Ticket) Item() string { return t.item }

type SavedSignIn struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username,omitempty"`
}

type Answer struct {
	Sealed
	// Saved is an entry the owner picked instead of typing, only in the panel.
	Saved string
	Deny  bool
	// Values come only from the owner's own session in the panel. They and what a card sealed are good for one time unless Save keeps them in Stash.
	Values map[string]string
	Save   bool
	// OnPhone says that the owner is going to sign in on the phone themselves, and SignedIn that they did.
	OnPhone  bool
	SignedIn bool
}

// Place is where a value may be typed.
type Place struct {
	App     string
	Site    string
	Signers []string
}

type Element struct {
	Text     string `json:"text,omitempty"`
	Desc     string `json:"desc,omitempty"`
	Resource string `json:"id,omitempty"`
	Class    string `json:"class,omitempty"`
	Index    *int   `json:"index,omitempty"`
}

type Typing struct {
	Display *int
	Place   Place
	Kind    string
	// Element names the field; nil is the focused one.
	Element *Element
	// Address is the mail address of the saved login when its user name is none: codes for the account come there.
	Address string
	// Value opens the secret. It is called once, after every check passed.
	Value func() (string, error)
}

// Phone reaches the device. Type checks the place right before it types and answers a *Refusal when it did not type.
type Phone interface {
	App(ctx context.Context, target string) (label string, signers []string, err error)
	Type(ctx context.Context, t Typing) (moved bool, err error)
}

// Refusal says why nothing was typed, without the value.
type Refusal struct{ Why string }

func (r *Refusal) Error() string { return ErrRefused.Error() + ": " + r.Why }

func (r *Refusal) Unwrap() error { return ErrRefused }

func Refuse(format string, a ...any) error { return &Refusal{Why: fmt.Sprintf(format, a...)} }

type Stash interface {
	Bound(ctx context.Context, app, site string) ([]vault.BoundLogin, error)
	SlotEntry(ctx context.Context, key string, profile int) (b vault.BoundLogin, ok bool, err error)
	BoundEntry(ctx context.Context, id string) (vault.BoundLogin, error)
	Part(ctx context.Context, id, part string) (string, error)
	PartToHide(ctx context.Context, id, part string) (string, error)
	Typed(ctx context.Context, id, part string, at vault.Place, by vault.StashActor)
	SaveSignIn(ctx context.Context, in vault.SignIn, by vault.StashActor, claim func(q *db.Queries) error, done func(q *db.Queries, id, slug string) error) error
	SlugOf(ctx context.Context, id string) string
	SealFor(id string, b []byte) ([]byte, error)
	OpenFor(id string, sealed []byte) ([]byte, error)
	Tx(ctx context.Context, f func(q *db.Queries) error) error
}

type Inbox interface {
	SignIn(ctx context.Context, r inbox.SignInItem) (string, error)
	Report(ctx context.Context, id string, res inbox.InboxResult)
}

type Deps struct {
	Q     *db.Queries
	Stash Stash
	Inbox Inbox
	Phone Phone
	Mask  *Mask
	Now   func() time.Time
	Log   *slog.Logger
	Audit func(ctx context.Context, actor, action, target string)
	// Policy is the owner's answers about agents. Without it every sign-in is asked for.
	Policy agentpolicy.Source
	// Ended is why an answer cannot reach whoever asked, or nothing while it can. EndedNow is asked at the moment of a
	// yes and may look closer. Either may be nil.
	Ended    Ended
	EndedNow Ended
}

type Ended func(ctx context.Context, run, chat, caller string) string

// EndedError says why an answer changed nothing.
type EndedError struct{ Why string }

func (e *EndedError) Error() string { return "signin: " + e.Why }

func (e *EndedError) Unwrap() error { return ErrClosed }

type heldCode struct {
	value string
	until time.Time
}

type Service struct {
	d      Deps
	mu     sync.Mutex
	codes  map[string]heldCode
	wake   chan struct{}
	closed []func(ctx context.Context, t Ticket)

	codeTries int
	codePause time.Duration
}

func New(d Deps) *Service {
	return &Service{d: d, codes: map[string]heldCode{}, wake: make(chan struct{}), codeTries: 10, codePause: codeEvery}
}

func (s *Service) Mask() *Mask { return s.d.Mask }

// SetPhone connects the device, which is wired after the Inbox and Stash.
func (s *Service) SetPhone(p Phone) {
	s.mu.Lock()
	s.d.Phone = p
	s.mu.Unlock()
}

func (s *Service) phone() Phone {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.Phone
}

// OnClosed runs after a request was answered, refused or ran out, outside its transaction.
func (s *Service) OnClosed(f func(ctx context.Context, t Ticket)) {
	s.mu.Lock()
	s.closed = append(s.closed, f)
	s.mu.Unlock()
}

// Start learns again which values were typed lately, so that a restart does not unmask them.
func (s *Service) Start(ctx context.Context) {
	rows, err := s.d.Q.SignInAnswered(ctx, s.d.Now().Add(-MaskTTL).Unix())
	if err != nil {
		s.d.Log.Warn("sign-in values could not be hidden again after the restart")
		return
	}
	for _, r := range rows {
		t := ticketOf(r)
		for name, src := range t.sources {
			if src.Entry == "" || plain(name) || src.Part == vault.PartCode {
				continue
			}
			if v, err := s.d.Stash.PartToHide(ctx, src.Entry, src.Part); err == nil {
				s.d.Mask.Add(v, time.Unix(r.ClosedAt, 0).Add(MaskTTL))
			}
		}
	}
}

// CleanSite is the origin a page must have, written as its host when that is https on the usual port.
func CleanSite(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return "", ErrInvalid
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Host == "" {
		return "", ErrInvalid
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		host = ip.String()
	} else if host, err = idna.Lookup.ToASCII(host); err != nil || host == "" || len(host) > 253 {
		return "", ErrInvalid
	}
	if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") || strings.ContainsAny(host, "@/?#\\%[] \t\r\n") {
		return "", ErrInvalid
	}
	port := u.Port()
	if u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80" {
		port = ""
	}
	full := host
	switch {
	case port != "":
		full = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		full = "[" + host + "]"
	}
	if u.Scheme == "http" {
		return "http://" + full, nil
	}
	return full, nil
}

func cleanFields(in []string) ([]string, error) {
	if len(in) == 0 || len(in) > MaxFields {
		return nil, ErrInvalid
	}
	out := make([]string, 0, len(in))
	for _, f := range in {
		name := textcap.Line(f, maxFieldName)
		switch l := strings.ToLower(name); l {
		case "login", "username", "user", "email":
			name = KindLogin
		case "password":
			name = KindPassword
		case "code", "otp", "one-time code", "2fa":
			name = KindCode
		}
		if name == "" || slices.Contains(out, name) {
			return nil, ErrInvalid
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out, nil
}

func ticketOf(r db.SigninRequest) Ticket {
	t := Ticket{
		ID: r.ID, Status: r.Status, Reference: r.Reference, ExpiresAt: r.ExpiresAt, App: r.App, Site: r.Site, Label: r.Label, Who: r.Who, Reason: r.Reason,
		PublicKey: base64.RawURLEncoding.EncodeToString(r.PublicKey), Changed: r.Changed == 1, Chat: r.Chat, Run: r.Run, Caller: r.Caller,
		Unattended: r.Unattended == 1, nonce: r.Nonce, sources: map[string]source{}, reader: r.Reader, item: r.Item, closedAt: r.ClosedAt, told: r.Told == 1, slot: r.Slot, ByOwner: r.ByOwner == 1,
	}
	_ = json.Unmarshal([]byte(r.Fields), &t.Fields)
	_ = json.Unmarshal([]byte(r.Asked), &t.Asked)
	_ = json.Unmarshal([]byte(r.Sources), &t.sources)
	_ = json.Unmarshal([]byte(r.Signers), &t.signers)
	return t
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func packageOf(app string) string {
	pkg, _, _ := deviceapi.ParseAppTarget(app)
	return pkg
}

// silent says whether an entry may be used without asking the owner now. Whoever uses a card asked already.
func silent(b vault.BoundLogin, reader string) bool {
	return reader == "" || b.Access == vault.AccessAll && (!b.NoClients || reader != "mcp") || b.Kind == vault.KindCard && b.Access == vault.AccessAsk
}

// pinned compares the app's certificates with those seen when the entry was last used for it.
func (s *Service) pinned(ctx context.Context, entry, app string, signers []string) bool {
	if app == "" {
		return true
	}
	old, err := s.d.Q.SignInPin(ctx, db.SignInPinParams{EntryID: entry, Package: packageOf(app)})
	if errors.Is(err, sql.ErrNoRows) {
		return true
	}
	return err == nil && old == jsonOf(signers)
}

// pin keeps who signed the app. An answer through a client cannot change it: only the owner's own session vouches for another signer.
func pin(ctx context.Context, q *db.Queries, entry, app string, signers []string, client bool) error {
	if app == "" || entry == "" {
		return nil
	}
	if client {
		if _, err := q.SignInPin(ctx, db.SignInPinParams{EntryID: entry, Package: packageOf(app)}); !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return q.SignInSetPin(ctx, db.SignInSetPinParams{EntryID: entry, Package: packageOf(app), Signers: jsonOf(signers)})
}

func covers(b vault.BoundLogin, fields []string) bool {
	if b.Kind != vault.KindLogin {
		return false
	}
	for _, f := range fields {
		switch fieldOf(f).Kind {
		case KindLogin:
			if b.Username == "" {
				return false
			}
		case KindPassword:
			if !b.HasPassword {
				return false
			}
		case KindSecret:
			if !slices.Contains(b.Fields, f) {
				return false
			}
		}
	}
	return true
}

func sourcesOf(entry string, fields []string) map[string]source {
	out := map[string]source{}
	for _, f := range fields {
		part := f
		if fieldOf(f).Kind == KindSecret {
			part = vault.PartField + f
		}
		out[f] = source{Entry: entry, Part: part}
	}
	return out
}

func split(fields []string) (stored []string, code bool) {
	for _, f := range fields {
		if f == KindCode {
			code = true
		} else {
			stored = append(stored, f)
		}
	}
	return stored, code
}

// Request answers from Stash or a code that arrived when it can, and otherwise puts one request to the owner.
func (s *Service) Request(ctx context.Context, c Caller, r Request) (Ticket, error) {
	fields, err := cleanFields(r.Fields)
	if err != nil {
		return Ticket{}, fmt.Errorf("%w: name 1 to %d different fields", ErrInvalid, MaxFields)
	}
	if (r.App == "") == (r.Site == "") || c.Key == "" {
		return Ticket{}, fmt.Errorf("%w: name either an app or a site", ErrInvalid)
	}
	reason := textcap.Line(s.d.Mask.Text(r.Reason), MaxReason)
	if reason == "" {
		return Ticket{}, fmt.Errorf("%w: say why in reason", ErrInvalid)
	}
	now := s.d.Now()
	t := Ticket{
		ID: ids.New("signin_"), Fields: fields, Who: textcap.Line(c.Label, 80), Reason: reason, Chat: c.Chat, Run: c.Run, Caller: c.Key,
		Unattended: c.Unattended, sources: map[string]source{}, reader: c.Reader,
	}
	if r.Slot != nil {
		t.slot = r.Slot.ref()
	}
	if t.App, t.Site, t.Label, t.signers, err = s.place(ctx, r); err != nil {
		return Ticket{}, err
	}
	if r.Slot != nil && !r.Slot.Card {
		from, err := s.slotEntry(ctx, *r.Slot)
		if err != nil {
			return Ticket{}, err
		}
		if len(from) > 0 && !from[0].For(t.App) {
			// What fills the slot is for another profile. It stays there, and this sign-in goes on without the slot.
			r.Slot, t.slot = nil, ""
		}
	}
	if s.level(ctx, c) == agentpolicy.Refuse {
		return Ticket{}, Refuse("the owner does not let agents sign in")
	}
	if old, ok := s.after(ctx, c, t, now); ok {
		return old, nil
	}
	level := s.level(ctx, c)
	if level == agentpolicy.AskOwner && s.agreed(ctx, t, now) {
		level = agentpolicy.Go
	}
	stored, code := split(fields)
	if code && len(stored) > 0 && level != agentpolicy.Go {
		// The code comes by itself once the owner agreed to the sign-in, and is asked for then.
		code, t.Fields = false, stored
	}
	bound, err := s.d.Stash.Bound(ctx, t.App, t.Site)
	if err != nil {
		return Ticket{}, ErrStorage
	}
	if len(stored) > 0 {
		from, fits := bound, func(b vault.BoundLogin) bool { return covers(b, stored) }
		if r.Slot != nil {
			if from, err = s.slotEntry(ctx, *r.Slot); err != nil {
				return Ticket{}, err
			}
			if len(from) > 0 && from[0].Access == vault.AccessMe {
				return Ticket{}, Refuse("the owner keeps what is in the slot %s to themselves", r.Slot.Title)
			}
			fits = func(b vault.BoundLogin) bool { return b.Covers(stored) && b.For(t.App) }
		}
		e, changed := s.pick(ctx, t, from, fits)
		t.Changed = changed
		if r.Slot != nil && r.Slot.Card && (e == "" || r.Again) {
			return Ticket{}, Refuse("the owner has not chosen a card for %s that fits; ask them to choose one in Stash, under slots", r.Slot.Title)
		}
		if e != "" && !r.Again && (level == agentpolicy.Go || r.Slot != nil && r.Slot.Card) {
			t.sources = sourcesOf(e, stored)
			for _, b := range from {
				if b.Kind == vault.KindLogin && !slices.ContainsFunc(bound, func(o vault.BoundLogin) bool { return o.ID == b.ID }) {
					bound = append(bound, b)
				}
			}
		} else {
			t.Asked = append(t.Asked, stored...)
		}
	}
	if code && (level != agentpolicy.Go || !s.codeArrives(ctx, c, &t, bound)) {
		t.Asked = append(t.Asked, KindCode)
	}
	if len(t.Asked) == 0 {
		return s.grant(ctx, t, now)
	}
	slices.Sort(t.Asked)
	return s.ask(ctx, c, t, now)
}

func (s *Service) level(ctx context.Context, c Caller) agentpolicy.Level {
	switch {
	case c.Reader == "":
		return agentpolicy.Go
	case s.d.Policy == nil:
		return agentpolicy.AskOwner
	}
	return s.d.Policy(ctx).Decide(agentpolicy.SignIn)
}

// agreed says whether the owner let this caller use a saved sign-in at this place a short time ago. That covers what
// belongs to the same sign-in, such as the code that follows the password. What was typed for one time covers nothing more.
func (s *Service) agreed(ctx context.Context, t Ticket, now time.Time) bool {
	n, err := s.d.Q.SignInAgreed(ctx, db.SignInAgreedParams{Caller: t.Caller, Chat: t.Chat, App: t.App, Site: t.Site, Since: now.Add(-ApprovedTTL).Unix()})
	return err == nil && n > 0
}

func (s *Service) slotEntry(ctx context.Context, sl Slot) ([]vault.BoundLogin, error) {
	b, ok, err := s.d.Stash.SlotEntry(ctx, sl.Key, sl.Profile)
	if err != nil {
		return nil, ErrStorage
	}
	if !ok {
		return nil, nil
	}
	return []vault.BoundLogin{b}, nil
}

// after is the answer the owner gave to the run this one continues, so it is not asked for twice.
func (s *Service) after(ctx context.Context, c Caller, t Ticket, now time.Time) (Ticket, bool) {
	if c.After == "" {
		return Ticket{}, false
	}
	r, err := s.d.Q.SignInAfter(ctx, db.SignInAfterParams{Caller: c.Key, Run: c.After, App: t.App, Site: t.Site, Fields: jsonOf(t.Fields), Slot: t.slot, Since: now.Add(-GrantTTL).Unix()})
	if err != nil {
		return Ticket{}, false
	}
	old := ticketOf(r)
	if old.Status == StatusAnswered && !old.ByOwner && slices.ContainsFunc(old.Fields, func(f string) bool { return old.sources[f].Entry == "" && !s.holds(old.ID, f) }) {
		return Ticket{}, false
	}
	if s.d.Q.SignInAdopt(ctx, db.SignInAdoptParams{Run: c.Adopt, ID: old.ID}) != nil {
		return Ticket{}, false
	}
	old.Run = c.Adopt
	return old, true
}

// OfRun are the requests of one skill run, newest first.
func (s *Service) OfRun(ctx context.Context, run string) []Ticket {
	rows, err := s.d.Q.SignInOfRun(ctx, run)
	if err != nil || run == "" {
		return nil
	}
	out := make([]Ticket, 0, len(rows))
	for _, r := range rows {
		out = append(out, ticketOf(r))
	}
	return out
}

func heldKey(id, field string) string { return id + "\n" + field }

func (s *Service) holds(id, field string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.codes[heldKey(id, field)]
	return ok && h.until.After(s.d.Now())
}

func (s *Service) place(ctx context.Context, r Request) (app, site, label string, signers []string, err error) {
	if r.Site != "" {
		if site, err = CleanSite(r.Site); err != nil {
			return "", "", "", nil, fmt.Errorf("%w: site is a host such as shop.example", ErrInvalid)
		}
		return "", site, site, nil, nil
	}
	pkg, user, ok := deviceapi.ParseAppTarget(r.App)
	if !ok {
		return "", "", "", nil, fmt.Errorf("%w: app is an Android package", ErrInvalid)
	}
	p := s.phone()
	if p == nil {
		return "", "", "", nil, Refuse("the phone is not connected")
	}
	app = deviceapi.FormatAppTarget(pkg, user)
	if label, signers, err = p.App(ctx, app); err != nil {
		return "", "", "", nil, err
	}
	if label = textcap.Line(label, 80); label == "" {
		label = pkg
	}
	return app, "", label, signers, nil
}

// pick finds the one entry that fits. Two that fit need the owner's choice, and so does an app signed by someone else since.
func (s *Service) pick(ctx context.Context, t Ticket, bound []vault.BoundLogin, fits func(vault.BoundLogin) bool) (entry string, changed bool) {
	n := 0
	for _, b := range bound {
		if !fits(b) || !silent(b, t.reader) {
			continue
		}
		if !s.pinned(ctx, b.ID, t.App, t.signers) {
			changed = true
			continue
		}
		n++
		entry = b.ID
	}
	if n != 1 || changed {
		return "", changed
	}
	return entry, false
}

// codeArrives looks for a code. Nobody looks again for an unattended caller once it let go of the phone, so a code
// that was just sent gets a moment to come.
func (s *Service) codeArrives(ctx context.Context, c Caller, t *Ticket, bound []vault.BoundLogin) bool {
	tries := 1
	if c.Unattended && c.Code != nil && len(t.Asked) == 0 {
		tries = s.codeTries
	}
	for i := range tries {
		if i > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(s.codePause):
			}
		}
		if s.findCode(ctx, c, t, bound) {
			return true
		}
	}
	return false
}

// sameAccount keeps the code of one account from a sign-in that already uses the password of another.
func sameAccount(b vault.BoundLogin, t Ticket, bound []vault.BoundLogin) bool {
	for _, src := range t.sources {
		if src.Entry == "" || src.Entry == b.ID {
			continue
		}
		i := slices.IndexFunc(bound, func(o vault.BoundLogin) bool { return o.ID == src.Entry })
		if i >= 0 && (bound[i].HasCode || b.Username != "" && !strings.EqualFold(b.Username, bound[i].Username)) {
			return false
		}
	}
	return true
}

func (s *Service) findCode(ctx context.Context, c Caller, t *Ticket, bound []vault.BoundLogin) bool {
	if e, _ := s.pick(ctx, *t, bound, func(b vault.BoundLogin) bool { return b.HasCode && sameAccount(b, *t, bound) }); e != "" {
		t.sources[KindCode] = source{Entry: e, Part: vault.PartCode}
		return true
	}
	if c.Code == nil {
		return false
	}
	v := textcap.Line(c.Code(ctx, t.App, t.Site), 64)
	if v == "" {
		return false
	}
	s.hold(t.ID, KindCode, v)
	t.sources[KindCode] = source{Part: vault.PartCode}
	return true
}

func (s *Service) hold(id, field, value string) {
	now, ttl := s.d.Now(), OnceTTL
	if field == KindCode {
		ttl = CodeTTL
		s.d.Mask.Add(value, now.Add(2*CodeTTL))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, h := range s.codes {
		if !h.until.After(now) {
			delete(s.codes, k)
		}
	}
	s.codes[heldKey(id, field)] = heldCode{value: value, until: now.Add(ttl)}
}

// take hands a value out that is good for one time.
func (s *Service) take(id, field string) (heldCode, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.codes[heldKey(id, field)]
	delete(s.codes, heldKey(id, field))
	return h, ok && h.until.After(s.d.Now())
}

func (s *Service) giveBack(id, field string, h heldCode) {
	s.mu.Lock()
	s.codes[heldKey(id, field)] = h
	s.mu.Unlock()
}

func (s *Service) referenceOf(ctx context.Context, t Ticket) string {
	for _, f := range t.Fields {
		if src := t.sources[f]; src.Entry != "" && f != KindCode {
			if slug := s.d.Stash.SlugOf(ctx, src.Entry); slug != "" {
				return "stash:" + slug
			}
		}
	}
	if t.ByOwner {
		return "phone:" + t.ID
	}
	if stored, _ := split(t.Asked); len(stored) > 0 {
		return "once:" + t.ID
	}
	return "code:" + t.ID
}

func (s *Service) insert(t Ticket, now time.Time, status string, public, sealed []byte) db.SignInInsertParams {
	closed := int64(0)
	if status != StatusPending {
		closed = now.Unix()
	}
	return db.SignInInsertParams{
		ID: t.ID, Caller: t.Caller, Who: t.Who, Chat: t.Chat, Run: t.Run, App: t.App, Site: t.Site, Label: t.Label, Signers: jsonOf(t.signers), Reason: t.Reason,
		Fields: jsonOf(t.Fields), Asked: jsonOf(t.Asked), Sources: jsonOf(t.sources), Reference: t.Reference, Reader: t.reader, Unattended: b2i(t.Unattended),
		Changed: b2i(t.Changed), Status: status, PublicKey: public, SealedKey: sealed, Nonce: t.nonce, Item: t.item, CreatedAt: now.Unix(), ExpiresAt: t.ExpiresAt, ClosedAt: closed, Slot: t.slot,
	}
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) grant(ctx context.Context, t Ticket, now time.Time) (Ticket, error) {
	t.Status, t.Reference = StatusAnswered, s.referenceOf(ctx, t)
	t.ExpiresAt = now.Add(GrantTTL).Unix()
	err := s.d.Stash.Tx(ctx, func(q *db.Queries) error {
		for _, src := range t.sources {
			if err := pin(ctx, q, src.Entry, t.App, t.signers, false); err != nil {
				return err
			}
		}
		return q.SignInInsert(ctx, s.insert(t, now, StatusAnswered, []byte{}, []byte{}))
	})
	if err != nil {
		return Ticket{}, ErrStorage
	}
	_, _ = s.d.Q.SignInTold(ctx, t.ID)
	s.cover(ctx, t, now)
	return t, nil
}

// cover hides the secrets of a ticket from now on.
func (s *Service) cover(ctx context.Context, t Ticket, now time.Time) {
	for f, src := range t.sources {
		if src.Entry == "" || src.Part == vault.PartCode || plain(f) {
			continue
		}
		if v, err := s.d.Stash.PartToHide(ctx, src.Entry, src.Part); err == nil {
			s.d.Mask.Add(v, now.Add(MaskTTL))
		}
	}
}

func (s *Service) ask(ctx context.Context, c Caller, t Ticket, now time.Time) (Ticket, error) {
	open, err := s.d.Q.SignInPending(ctx, db.SignInPendingParams{Caller: c.Key, ExpiresAt: now.Unix()})
	if err != nil {
		return Ticket{}, ErrStorage
	}
	for _, r := range open {
		old := ticketOf(r)
		if old.App == t.App && old.Site == t.Site && old.Chat == t.Chat && old.Run == t.Run && slices.Equal(old.Fields, t.Fields) && slices.Equal(old.Asked, t.Asked) && slices.Equal(old.signers, t.signers) && old.slot == t.slot {
			return old, nil
		}
	}
	if len(open) >= maxOpen {
		return Ticket{}, ErrFull
	}
	private, public, err := newKey()
	if err != nil {
		return Ticket{}, ErrStorage
	}
	sealed, err := s.d.Stash.SealFor(t.ID, private)
	clear(private)
	if err != nil {
		return Ticket{}, ErrStorage
	}
	ttl := LiveTTL
	if t.Unattended {
		ttl = UnattendedTTL
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	t.Status, t.nonce, t.ExpiresAt = StatusPending, hex.EncodeToString(b), now.Add(ttl).Unix()
	t.PublicKey = base64.RawURLEncoding.EncodeToString(public)
	var facts inbox.Facts
	if t.Changed {
		facts.Warning = inbox.WarnSigner
	}
	if t.item, err = s.d.Inbox.SignIn(ctx, inbox.SignInItem{
		Facts: facts,
		Asker: Asker, Request: t.ID, Sender: t.Who, SenderKey: "agent:" + t.Caller, Title: "Sign in to " + t.Label, Reason: t.Reason, TTL: ttl, Chat: t.Chat,
	}); err != nil {
		if errors.Is(err, inbox.ErrFull) {
			return Ticket{}, ErrFull
		}
		return Ticket{}, ErrStorage
	}
	if err := s.d.Q.SignInInsert(ctx, s.insert(t, now, StatusPending, public, sealed)); err != nil {
		_, _ = s.d.Q.InboxClose(ctx, db.InboxCloseParams{Status: inbox.StatusExpired, Now: now.Unix(), ID: t.item})
		return Ticket{}, ErrStorage
	}
	return t, nil
}

func (s *Service) load(ctx context.Context, id string) (db.SigninRequest, error) {
	r, err := s.d.Q.SignInGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, ErrStorage
	}
	if r.Status == StatusPending && r.ExpiresAt <= s.d.Now().Unix() {
		s.expire(ctx, id)
		if r, err = s.d.Q.SignInGet(ctx, id); err != nil {
			return r, ErrStorage
		}
	}
	return r, nil
}

// Get is for the owner's panel and the card: the caller is not checked.
func (s *Service) Get(ctx context.Context, id string) (Ticket, error) {
	r, err := s.load(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	return ticketOf(r), nil
}

// Private is what only the owner's form gets: the one-time answer code and the saved sign-ins to pick from.
func (s *Service) Private(ctx context.Context, t Ticket) (nonce string, saved []SavedSignIn) {
	saved = []SavedSignIn{}
	if t.Status != StatusPending {
		return "", saved
	}
	for _, b := range s.offers(ctx, t) {
		saved = append(saved, SavedSignIn{ID: b.ID, Name: b.Name, Username: b.Username})
	}
	return t.nonce, saved
}

// Code is the one-time answer code a card gets, empty once the request is closed.
func (s *Service) Code(ctx context.Context, t Ticket) string {
	if now, err := s.Get(ctx, t.ID); err != nil || now.Status != StatusPending {
		return ""
	}
	return t.nonce
}

func (s *Service) offers(ctx context.Context, t Ticket) []vault.BoundLogin {
	stored, code := split(t.Asked)
	if len(t.Asked) == 0 {
		return nil
	}
	bound, err := s.d.Stash.Bound(ctx, t.App, t.Site)
	if err != nil {
		return nil
	}
	kept := func(b vault.BoundLogin) bool { return t.reader != "" && b.Access == vault.AccessMe }
	out := slices.DeleteFunc(bound, func(b vault.BoundLogin) bool { return kept(b) || !covers(b, stored) || code && !b.HasCode })
	key, profile, ok := slotRef(t.slot)
	if !ok {
		return out
	}
	b, ok, err := s.d.Stash.SlotEntry(ctx, key, int(profile))
	if err != nil || !ok || kept(b) || !b.For(t.App) || !b.Covers(stored) || code && !b.HasCode || slices.ContainsFunc(out, func(o vault.BoundLogin) bool { return o.ID == b.ID }) {
		return out
	}
	return append(out, b)
}

// Own is the caller's request; a request of another caller does not exist for them.
func (s *Service) Own(ctx context.Context, c Caller, id string) (Ticket, error) {
	r, err := s.load(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	if r.Caller != c.Key || r.Chat != c.Chat {
		return Ticket{}, ErrNotFound
	}
	return ticketOf(r), nil
}

// Approved is the caller's request when the owner answered it a short time ago. One that Stash, an authenticator or a
// code that arrived answered does not count.
func (s *Service) Approved(ctx context.Context, c Caller, id string) (Ticket, error) {
	t, err := s.Own(ctx, c, id)
	if err != nil {
		return Ticket{}, err
	}
	typed, _ := split(t.Asked)
	if t.Status != StatusAnswered || t.ByOwner || len(typed) == 0 || s.d.Now().Sub(time.Unix(t.closedAt, 0)) > ApprovedTTL {
		return Ticket{}, ErrNotFound
	}
	return t, nil
}

func (s *Service) changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wake
}

// Wait answers when the request is closed or the time is up. A code that arrives meanwhile closes it too.
func (s *Service) Wait(ctx context.Context, c Caller, id string, limit time.Duration) (Ticket, error) {
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	for {
		ch := s.changed()
		t, err := s.Own(ctx, c, id)
		if err != nil {
			return Ticket{}, err
		}
		if t.Status == StatusPending && !t.ByOwner && slices.Equal(t.Asked, []string{KindCode}) && c.Code != nil && (s.level(ctx, c) == agentpolicy.Go || s.agreed(ctx, t, s.d.Now())) {
			if v := textcap.Line(c.Code(ctx, t.App, t.Site), 64); v != "" {
				if t, err = s.close(inbox.In(ctx, inbox.InCode), t, map[string]string{KindCode: v}, "", false, StatusAnswered); err != nil && !errors.Is(err, ErrClosed) {
					return Ticket{}, err
				}
				if err != nil {
					continue
				}
			}
		}
		if t.Status != StatusPending {
			_, _ = s.d.Q.SignInTold(ctx, id)
			return t, nil
		}
		if limit <= 0 {
			return t, nil
		}
		poll := time.NewTimer(codeEvery)
		select {
		case <-ch:
		case <-poll.C:
		case <-deadline.C:
			poll.Stop()
			limit = 0
		case <-ctx.Done():
			poll.Stop()
			return Ticket{}, ctx.Err()
		}
		poll.Stop()
	}
}

func cleanValues(asked []string, in map[string]string) (map[string]string, error) {
	if len(in) != len(asked) {
		return nil, ErrInvalid
	}
	out := map[string]string{}
	for _, f := range asked {
		v, ok := in[f]
		if fieldOf(f).Kind == KindCode || fieldOf(f).Kind == KindLogin {
			v = strings.TrimSpace(v)
		}
		if !ok || v == "" || len(v) > MaxValue || strings.ContainsAny(v, "\x00\r\n") {
			return nil, ErrInvalid
		}
		out[f] = v
	}
	return out, nil
}

// Answer takes the owner's answer from a card, the panel or the Inbox. The first one closes every copy.
func (s *Service) Answer(ctx context.Context, id, nonce string, a Answer) (Ticket, error) {
	r, err := s.load(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	if r.Status == StatusExpired {
		if err := s.gone(ctx, ticketOf(r), a.Deny); err != nil {
			return Ticket{}, err
		}
	}
	if r.Status != StatusPending {
		return Ticket{}, ErrClosed
	}
	if nonce == "" || subtle.ConstantTimeCompare([]byte(nonce), []byte(r.Nonce)) != 1 {
		return Ticket{}, ErrNotFound
	}
	t := ticketOf(r)
	if err := s.gone(ctx, t, a.Deny); err != nil {
		return Ticket{}, err
	}
	if a.Deny {
		return s.close(ctx, t, nil, "", false, StatusDenied)
	}
	if a.OnPhone {
		return s.onPhone(ctx, t)
	}
	if a.SignedIn {
		t.ByOwner = true
		return s.close(ctx, t, nil, "", false, StatusAnswered)
	}
	t.ByOwner = false
	if a.Saved != "" {
		if !slices.ContainsFunc(s.offers(ctx, t), func(b vault.BoundLogin) bool { return b.ID == a.Saved }) {
			return Ticket{}, ErrInvalid
		}
		return s.close(ctx, t, nil, a.Saved, false, StatusAnswered)
	}
	values, save := a.Values, a.Save
	if values == nil {
		t.client, ctx = true, inbox.In(ctx, inbox.InClient)
		private, err := s.d.Stash.OpenFor(t.ID, r.SealedKey)
		if err != nil {
			return Ticket{}, ErrStorage
		}
		values, err = openSealed(private, sealInfo(t.ID, t.App, t.Site, t.Asked), a.Sealed)
		clear(private)
		if err != nil {
			return Ticket{}, err
		}
	}
	if values, err = cleanValues(t.Asked, values); err != nil {
		return Ticket{}, err
	}
	return s.close(ctx, t, values, "", save, StatusAnswered)
}

// onPhone leaves the request open for the owner, who signs in on the phone and says so then.
func (s *Service) onPhone(ctx context.Context, t Ticket) (Ticket, error) {
	now := s.d.Now()
	until := max(t.ExpiresAt, now.Add(OwnTTL).Unix())
	err := s.d.Stash.Tx(ctx, func(q *db.Queries) error {
		n, err := q.SignInByOwner(ctx, db.SignInByOwnerParams{Until: until, ID: t.ID, Now: now.Unix()})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrClosed
		}
		_, err = q.InboxExtend(ctx, db.InboxExtendParams{Until: until, ID: t.item, Now: now.Unix()})
		return err
	})
	if errors.Is(err, ErrClosed) {
		return Ticket{}, ErrClosed
	}
	if err != nil {
		return Ticket{}, ErrStorage
	}
	return s.Get(ctx, t.ID)
}

// close is the one place a request ends: a conditional update decides who was first, and the Stash entry, the
// certificate pin and the Inbox copy change with it or not at all.
func (s *Service) close(ctx context.Context, t Ticket, values map[string]string, saved string, save bool, status string) (Ticket, error) {
	ctx = context.WithoutCancel(ctx)
	now := s.d.Now()
	for f, v := range values {
		if k := fieldOf(f).Kind; k == KindPassword || k == KindSecret {
			s.d.Mask.Add(v, now.Add(MaskTTL))
		}
	}
	code, hasCode := values[KindCode]
	if hasCode {
		s.d.Mask.Add(code, now.Add(2*CodeTTL))
		t.sources[KindCode] = source{Part: vault.PartCode}
	}
	stored, _ := split(t.Asked)
	once := status == StatusAnswered && saved == "" && !save && len(values) > 0 && len(stored) > 0
	if once {
		maps.Copy(t.sources, sourcesOf("", stored))
	}
	liveAfter := now.Unix()
	if status == StatusExpired {
		liveAfter = -1
	}
	claim := func(q *db.Queries) error {
		n, err := q.SignInClose(ctx, db.SignInCloseParams{Status: status, Sources: jsonOf(t.sources), Reference: t.Reference, Now: now.Unix(), ID: t.ID, LiveAfter: liveAfter})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrClosed
		}
		if status == StatusAnswered {
			if err := q.SignInOwnDone(ctx, db.SignInOwnDoneParams{ByOwner: b2i(t.ByOwner), ID: t.ID}); err != nil {
				return err
			}
		}
		return inbox.CloseSignIn(ctx, q, t.item, status, now)
	}
	settle := func(q *db.Queries, entry, slug string) error {
		if entry != "" {
			maps.Copy(t.sources, sourcesOf(entry, stored))
			if _, code := split(t.Asked); code && saved != "" {
				t.sources[KindCode] = source{Entry: entry, Part: vault.PartCode}
			}
			if err := pin(ctx, q, entry, t.App, t.signers, t.client); err != nil {
				return err
			}
			t.Reference = "stash:" + slug
			if err := s.fillSlot(ctx, q, t, entry, now); err != nil {
				return err
			}
		}
		return q.SignInSettle(ctx, db.SignInSettleParams{Sources: jsonOf(t.sources), Reference: t.Reference, ID: t.ID})
	}
	var err error
	switch {
	case status != StatusAnswered:
		err = s.d.Stash.Tx(ctx, claim)
	case saved != "" || len(stored) == 0 || once || t.ByOwner:
		slug := ""
		if saved != "" {
			slug = s.d.Stash.SlugOf(ctx, saved)
		} else {
			t.Reference = s.referenceOf(ctx, t)
		}
		err = s.d.Stash.Tx(ctx, func(q *db.Queries) error {
			if err := claim(q); err != nil {
				return err
			}
			return settle(q, saved, slug)
		})
	default:
		in := vault.SignIn{Name: t.Label, Username: values[KindLogin], Password: values[KindPassword], App: t.App, Site: t.Site, Client: t.client, ByClient: t.reader == "mcp"}
		for _, f := range stored {
			if fieldOf(f).Kind == KindSecret {
				in.Fields = append(in.Fields, vault.StashField{Label: f, Value: values[f], Secret: true})
			}
		}
		err = s.d.Stash.SaveSignIn(ctx, in, vault.StashActor{Kind: "you"}, claim, settle)
	}
	if err != nil {
		if errors.Is(err, ErrClosed) {
			return Ticket{}, ErrClosed
		}
		if errors.Is(err, vault.ErrFull) {
			return Ticket{}, err
		}
		return Ticket{}, ErrStorage
	}
	if hasCode {
		s.hold(t.ID, KindCode, code)
	}
	if once {
		for _, f := range stored {
			s.hold(t.ID, f, values[f])
		}
	}
	t.Status, t.nonce, t.closedAt = status, "", now.Unix()
	s.cover(ctx, t, now)
	s.mu.Lock()
	close(s.wake)
	s.wake = make(chan struct{})
	fs := slices.Clone(s.closed)
	s.mu.Unlock()
	for _, f := range fs {
		f(ctx, t)
	}
	return t, nil
}

// fillSlot puts the answer in the slot it was asked for. What came through a client's card never takes the place of an
// entry the slot already has.
func (s *Service) fillSlot(ctx context.Context, q *db.Queries, t Ticket, entry string, now time.Time) error {
	key, profile, ok := slotRef(t.slot)
	if !ok {
		return nil
	}
	if t.client {
		if r, err := q.StashSlotGet(ctx, db.StashSlotGetParams{Key: key, Profile: profile}); err == nil && r.EntryID.Valid {
			return nil
		}
	}
	_, err := q.StashSlotLink(ctx, db.StashSlotLinkParams{EntryID: sql.NullString{String: entry, Valid: true}, UpdatedAt: now.Unix(), Key: key, Profile: profile})
	return err
}

func (s *Service) expire(ctx context.Context, id string) {
	r, err := s.d.Q.SignInGet(ctx, id)
	if err != nil || r.Status != StatusPending {
		return
	}
	_, _ = s.close(ctx, ticketOf(r), nil, "", false, StatusExpired)
}

// gone takes a request back whose answer can reach nobody, and says why.
func (s *Service) gone(ctx context.Context, t Ticket, deny bool) error {
	ended := s.d.EndedNow
	if deny {
		ended = s.d.Ended
	}
	if ended == nil {
		return nil
	}
	why := ended(ctx, t.Run, t.Chat, t.Caller)
	if why == "" {
		return nil
	}
	s.takeBack(ctx, t, why)
	return &EndedError{Why: why}
}

func (s *Service) takeBack(ctx context.Context, t Ticket, why string) {
	ctx = context.WithoutCancel(ctx)
	_, _ = s.d.Q.SignInTold(ctx, t.ID)
	if _, err := s.close(ctx, t, nil, "", false, StatusExpired); err == nil {
		s.d.Inbox.Report(ctx, t.item, inbox.InboxResult{State: inbox.ResultNothing, Reason: why})
	}
}

// EndRun takes back what a run that ended still asks.
func (s *Service) EndRun(ctx context.Context, run, why string) {
	for _, t := range s.OfRun(ctx, run) {
		if t.Status == StatusPending {
			s.takeBack(ctx, t, why)
		}
	}
}

// EndGone takes back every request whose asker is gone.
func (s *Service) EndGone(ctx context.Context) {
	if s.d.Ended == nil {
		return
	}
	rows, err := s.d.Q.SignInOpen(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if why := s.d.Ended(ctx, r.Run, r.Chat, r.Caller); why != "" {
			s.takeBack(ctx, ticketOf(r), why)
		}
	}
}

// Resolved closes a request whose Inbox copy ran out or was declined there.
func (s *Service) Resolved(ctx context.Context, r inbox.Resolution) error {
	switch r.Decision {
	case inbox.Expired:
		s.expire(ctx, r.Ref)
	case inbox.Deny:
		row, err := s.load(ctx, r.Ref)
		if err != nil {
			return err
		}
		if row.Status != StatusPending {
			return ErrClosed
		}
		if err := s.gone(ctx, ticketOf(row), true); err != nil {
			return err
		}
		_, err = s.close(ctx, ticketOf(row), nil, "", false, StatusDenied)
		return err
	}
	return nil
}

func (s *Service) Sweep(ctx context.Context) {
	now := s.d.Now()
	if ids, err := s.d.Q.SignInOverdue(ctx, now.Unix()); err == nil {
		for _, id := range ids {
			s.expire(ctx, id)
		}
	}
	_ = s.d.Q.SignInPrune(ctx, now.Add(-MaskTTL).Unix())
	s.mu.Lock()
	maps.DeleteFunc(s.codes, func(_ string, h heldCode) bool { return !h.until.After(now) })
	s.mu.Unlock()
	s.d.Mask.mu.Lock()
	s.d.Mask.sweep()
	s.d.Mask.mu.Unlock()
}

// Waiting is true while an unattended chat has a request the owner has not answered.
func (s *Service) Waiting(ctx context.Context, chat string) bool {
	if chat == "" {
		return false
	}
	n, err := s.d.Q.SignInWaitingChat(ctx, db.SignInWaitingChatParams{Chat: chat, ExpiresAt: s.d.Now().Unix()})
	return err == nil && n > 0
}

// Tell is true for the first one to hand the outcome to the caller, so a chat is not told twice.
func (s *Service) Tell(ctx context.Context, id string) bool {
	n, err := s.d.Q.SignInTold(ctx, id)
	return err == nil && n == 1
}

// Fill types one field of a sign-in the caller was given, only into the app or site it belongs to.
func (s *Service) Fill(ctx context.Context, c Caller, reference, field string, el *Element, display *int) (bool, error) {
	names, err := cleanFields([]string{field})
	if err != nil {
		return false, ErrReference
	}
	field = names[0]
	rows, err := s.d.Q.SignInGrants(ctx, db.SignInGrantsParams{Caller: c.Key, Reference: reference, ClosedAt: s.d.Now().Add(-GrantTTL).Unix()})
	if err != nil {
		return false, ErrStorage
	}
	var t Ticket
	var src source
	for _, r := range rows {
		x := ticketOf(r)
		if x.ByOwner {
			return false, ErrByOwner
		}
		if f, ok := x.sources[field]; ok {
			t, src = x, f
			break
		}
	}
	if t.ID == "" {
		return false, ErrReference
	}
	if s.level(ctx, c) == agentpolicy.Refuse {
		return false, Refuse("the owner does not let agents sign in")
	}
	address := ""
	if src.Entry != "" {
		b, err := s.d.Stash.BoundEntry(ctx, src.Entry)
		if err != nil || !b.For(t.App) || !slices.Contains(t.Asked, field) && !silent(b, c.Reader) {
			return false, ErrReference
		}
		if (field == KindLogin || field == KindPassword) && strings.IndexByte(b.Username, '@') < 1 {
			address = b.Email
		}
	}
	p := s.phone()
	if p == nil {
		return false, Refuse("the phone is not connected")
	}
	var taken *heldCode
	moved, err := p.Type(ctx, Typing{
		Display: display, Place: Place{App: t.App, Site: t.Site, Signers: t.signers}, Kind: fieldOf(field).Kind, Element: el, Address: address,
		Value: func() (string, error) {
			if src.Entry == "" {
				h, ok := s.take(t.ID, field)
				if !ok {
					return "", ErrUsed
				}
				taken = &h
				return h.value, nil
			}
			v, err := s.d.Stash.Part(ctx, src.Entry, src.Part)
			if err != nil {
				return "", ErrReference
			}
			switch {
			case src.Part == vault.PartCode:
				s.d.Mask.Add(v, s.d.Now().Add(2*CodeTTL))
			case !plain(field):
				s.d.Mask.Add(v, s.d.Now().Add(MaskTTL))
			}
			return v, nil
		},
	})
	status := "signin-fill"
	if err != nil {
		status = "signin-fill-refused"
		if taken != nil && errors.Is(err, ErrRefused) {
			s.giveBack(t.ID, field, *taken)
		}
	}
	if s.d.Audit != nil {
		s.d.Audit(context.WithoutCancel(ctx), c.Key, status, cmp.Or(packageOf(t.App), strings.TrimPrefix(t.Site, "http://")))
	}
	if err != nil {
		return false, err
	}
	if src.Entry != "" {
		s.d.Stash.Typed(context.WithoutCancel(ctx), src.Entry, src.Part, vault.Place{App: t.App, Site: t.Site}, vault.StashActor{Kind: actorKind(c.Reader), Name: textcap.Line(c.Label, 80)})
	}
	return moved, nil
}

func actorKind(reader string) string {
	switch reader {
	case "mcp":
		return "mcp"
	case "skills":
		return "skill"
	case "agents":
		return "agent"
	}
	return "you"
}
