package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNoOwner        = errors.New("auth: no owner yet")
	ErrOwnerExists    = errors.New("auth: owner exists")
	ErrBadCredentials = errors.New("auth: bad credentials")
	ErrWeakPassword   = errors.New("auth: password too short or too long")
	ErrBadToken       = errors.New("auth: bad or expired token")
	ErrUnauthorized   = errors.New("auth: unauthorized")
	ErrRateLimited    = errors.New("auth: too many attempts")
	ErrPasskey        = errors.New("auth: passkey ceremony failed")
	// ErrPasskeyRefused is an ErrBadCredentials of a passkey, ErrBadCode one of a recovery code.
	ErrPasskeyRefused = fmt.Errorf("%w: the passkey was not accepted", ErrBadCredentials)
	ErrBadCode        = fmt.Errorf("%w: the recovery code was not accepted", ErrBadCredentials)
	// ErrLinkUsed and ErrLinkExpired are said only to somebody who has the link.
	ErrLinkUsed    = fmt.Errorf("%w: the link was used", ErrBadToken)
	ErrLinkExpired = fmt.Errorf("%w: the link has expired", ErrBadToken)
	// ErrCeremony: the passkey was asked for too long ago.
	ErrCeremony    = fmt.Errorf("%w: ask for the passkey again", ErrBadToken)
	ErrPasskeyName = errors.New("auth: a passkey needs a name")
	ErrNoPasskey   = errors.New("auth: there is no such passkey")
	// ErrSessionNotExtendable: the session is not in its last minutes, or has had its extra day.
	ErrSessionNotExtendable = errors.New("auth: session cannot be extended now")
)

const (
	PurposeSetup   = "setup"
	PurposeRecover = "recover"

	SessionPrefix = "pcs_"
	APIPrefix     = "pc_"
	SetupPrefix   = "pcu_"
	// MemberPrefix starts the session of a person the owner invited. Authenticate knows no such prefix.
	MemberPrefix = "pcm_"

	// KindMember is a Principal with a Person. Only api.Members lets one in.
	KindMember = "member"

	sessionTTL = 30 * 24 * time.Hour
	// A session may be stretched by an hour at a time in its last minutes, a day past its length at most (WCAG 2.2.1).
	ExtendWindow = 15 * time.Minute
	extendStep   = time.Hour
	extendCap    = 24 * time.Hour
	ceremonyTTL  = 5 * time.Minute
	// linkMemory is how long a used or expired link can still be told from an unknown one.
	linkMemory   = 30 * 24 * time.Hour
	maxCeremony  = 1024
	maxTokenName = 80

	maxPasskeyName = 80

	// ModeLite tokens get no tool that writes code or reaches the phone, its traffic or app data. New tokens start with it.
	ModeLite = "lite"
	ModeDev  = "dev"

	// ChatToken keeps the agent in a lite token's chats within the token's scopes; ChatAgent gives it the agent's own.
	ChatToken = "token"
	ChatAgent = "agent"
)

// liteScopes are all a lite token may use itself. A scope missing here is refused, so a new one starts refused.
var liteScopes = []string{
	"mcp.use", "agent.chat", "skills.run", "wallet.read", "wallet.write", "calendar.read", "calendar.write",
	"contacts.read", "contacts.write", "tasks.read", "tasks.write", "inbox.read", "inbox.write",
}

type Principal struct {
	Kind    string
	TokenID string
	Scopes  []string
	// Autonomous tokens belong to a program that runs with nobody watching.
	Autonomous bool
	// Cards says the owner vouches that the token's client shows MCP Apps cards.
	Cards bool
	Mode  string
	// ChatRights is what the agent may do in this token's chats: ChatToken or ChatAgent.
	ChatRights string
	Name       string
	// Person is who a member is.
	Person string
}

// Lite is whether the owner keeps the token to everyday tools.
func (p Principal) Lite() bool { return p.Kind == "token" && p.Mode == ModeLite }

// Can says what the token may do itself: its scopes, narrowed by its mode.
func (p Principal) Can(scope string) bool {
	return p.Holds(scope) && (!p.Lite() || slices.Contains(liteScopes, scope))
}

// Holds says whether the owner gave the scope, whatever the mode. It limits what approved skills and the agent do
// for the token; what the token reaches itself is up to Can.
func (p Principal) Holds(scope string) bool {
	if p.Kind == "owner" {
		return true
	}
	for _, s := range p.Scopes {
		if s == scope || s == "*" || (strings.HasSuffix(s, ".*") && strings.HasPrefix(scope, strings.TrimSuffix(s, "*"))) {
			return true
		}
	}
	return false
}

type RP struct {
	ID     string
	Origin string
}

type Policy interface {
	SessionTTL(ctx context.Context) time.Duration
	TokenMaxAge(ctx context.Context) time.Duration
}

type Service struct {
	q      *db.Queries
	now    func() time.Time
	policy Policy

	passwords attempts
	// changes are counted apart, so that strangers at the sign-in cannot keep the owner from changing the password.
	changes attempts
	hashing chan struct{}
	hash    func(password string) (string, error)
	check   func(encoded, password string) bool

	// changing keeps a sign-in or a change that checked an old password from landing after a new one was set.
	changing sync.Mutex

	mu       sync.Mutex
	ceremony map[string]ceremony

	ended func(ctx context.Context)
}

type ceremony struct {
	data    webauthn.SessionData
	expires time.Time
	name    string
	visitor string
}

func New(q *db.Queries, now func() time.Time) *Service {
	return &Service{q: q, now: now, ceremony: map[string]ceremony{}, hashing: make(chan struct{}, maxHashing), hash: HashPassword, check: CheckPassword}
}

func (s *Service) SetPolicy(p Policy) { s.policy = p }

// OnEnd is told after sessions or a token ended, so that what they keep open can end too.
func (s *Service) OnEnd(f func(ctx context.Context)) { s.ended = f }

func (s *Service) Ended(ctx context.Context) {
	if s.ended != nil {
		s.ended(ctx)
	}
}

func (s *Service) SessionTTL(ctx context.Context) time.Duration {
	if s.policy != nil {
		if d := s.policy.SessionTTL(ctx); d > 0 {
			return d
		}
	}
	return sessionTTL
}

func (s *Service) TokenMaxAge(ctx context.Context) time.Duration {
	if s.policy != nil {
		return s.policy.TokenMaxAge(ctx)
	}
	return 0
}

type State struct {
	HasOwner    bool
	HasPassword bool
	Passkeys    int
	Name        string
	// PasswordAt is when the password was set, 0 when that was before Popcan kept it.
	PasswordAt int64
}

func (s *Service) State(ctx context.Context) (State, error) {
	o, err := s.q.GetOwner(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	pks, err := s.q.ListPasskeys(ctx)
	if err != nil {
		return State{}, err
	}
	return State{HasOwner: true, HasPassword: o.PasswordHash.Valid && o.PasswordHash.String != "", Passkeys: len(pks), Name: o.Name, PasswordAt: o.PasswordAt}, nil
}

func (s *Service) NewSetupToken(ctx context.Context, purpose string, ttl time.Duration) (string, error) {
	t, err := NewToken(SetupPrefix)
	if err != nil {
		return "", err
	}
	if err := s.q.PruneSetupTokens(ctx, s.now().Add(-linkMemory).Unix()); err != nil {
		return "", err
	}
	err = s.q.CreateSetupToken(ctx, db.CreateSetupTokenParams{TokenHash: HashToken(t), Purpose: purpose, ExpiresAt: s.now().Add(ttl).Unix()})
	return t, err
}

func (s *Service) CheckSetupToken(ctx context.Context, purpose, token string) error {
	t, err := s.q.PeekSetupToken(ctx, db.PeekSetupTokenParams{TokenHash: HashToken(token), Purpose: purpose})
	if purpose == PurposeSetup {
		// Whether there is an owner is no secret, and no setup link works after that.
		if st, serr := s.State(ctx); serr != nil {
			return serr
		} else if st.HasOwner {
			return ErrLinkUsed
		}
	}
	switch {
	case err != nil:
		return ErrBadToken
	case t.UsedAt != 0:
		return ErrLinkUsed
	case t.ExpiresAt <= s.now().Unix():
		return ErrLinkExpired
	}
	return nil
}

func (s *Service) Setup(ctx context.Context, token, name, password, ua string) (string, error) {
	st, err := s.State(ctx)
	if err != nil {
		return "", err
	}
	if st.HasOwner {
		return "", ErrOwnerExists
	}
	if err := s.CheckSetupToken(ctx, PurposeSetup, token); err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		name = "Owner"
	}
	hash, err := s.hashPassword(ctx, password)
	if err != nil {
		return "", err
	}
	ctx = context.WithoutCancel(ctx)
	if _, err := s.q.TakeSetupToken(ctx, db.TakeSetupTokenParams{TokenHash: HashToken(token), Purpose: PurposeSetup, Now: s.now().Unix()}); err != nil {
		return "", ErrBadToken
	}
	wid := make([]byte, 32)
	if _, err := rand.Read(wid); err != nil {
		return "", err
	}
	if err := s.q.CreateOwner(ctx, db.CreateOwnerParams{Name: name, PasswordHash: sql.NullString{String: hash, Valid: true}, WebauthnID: wid, CreatedAt: s.now().Unix()}); err != nil {
		return "", ErrOwnerExists
	}
	return s.newSession(ctx, ua)
}

func (s *Service) Recover(ctx context.Context, token, password, ua string) (string, error) {
	if err := s.CheckSetupToken(ctx, PurposeRecover, token); err != nil {
		return "", err
	}
	hash, err := s.hashPassword(ctx, password)
	if err != nil {
		return "", err
	}
	ctx = context.WithoutCancel(ctx)
	s.changing.Lock()
	defer s.changing.Unlock()
	if _, err := s.q.TakeSetupToken(ctx, db.TakeSetupTokenParams{TokenHash: HashToken(token), Purpose: PurposeRecover, Now: s.now().Unix()}); err != nil {
		return "", ErrBadToken
	}
	if err := s.q.SetOwnerPassword(ctx, db.SetOwnerPasswordParams{PasswordHash: sql.NullString{String: hash, Valid: true}, PasswordAt: s.now().Unix()}); err != nil {
		return "", err
	}
	if err := s.q.DeleteAllSessions(ctx); err != nil {
		return "", err
	}
	s.Ended(ctx)
	return s.newSession(ctx, ua)
}

// ChangePassword counts wrong current passwords like Login does and ends every session but the given one.
func (s *Service) ChangePassword(ctx context.Context, visitor, session, current, next string) error {
	o, err := s.q.GetOwner(ctx)
	if err != nil {
		return ErrNoOwner
	}
	if o.PasswordHash.Valid && o.PasswordHash.String != "" {
		forget, wait := s.changes.add(visitor, s.now())
		if wait > 0 {
			return &Limited{After: wait}
		}
		ok, err := s.checkPassword(ctx, o.PasswordHash.String, current)
		if err != nil {
			forget()
			return err
		}
		if !ok {
			return ErrBadCredentials
		}
		forget()
	}
	hash, err := s.hashPassword(ctx, next)
	if err != nil {
		return err
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	if !s.unchanged(ctx, o) {
		return ErrBadCredentials
	}
	ctx = context.WithoutCancel(ctx)
	if err := s.q.DeleteOtherSessions(ctx, HashToken(session)); err != nil {
		return err
	}
	s.Ended(ctx)
	return s.q.SetOwnerPassword(ctx, db.SetOwnerPasswordParams{PasswordHash: sql.NullString{String: hash, Valid: true}, PasswordAt: s.now().Unix()})
}

func (s *Service) unchanged(ctx context.Context, checked db.Owner) bool {
	o, err := s.q.GetOwner(ctx)
	return err == nil && o.PasswordHash == checked.PasswordHash
}

// Login counts the attempt before it checks the password. The visitor is whoever the caller says is asking, for counting.
func (s *Service) Login(ctx context.Context, visitor, password, ua string) (string, error) {
	forget, wait := s.passwords.add(visitor, s.now())
	if wait > 0 {
		return "", &Limited{After: wait}
	}
	o, err := s.q.GetOwner(ctx)
	if err != nil {
		forget()
		return "", ErrNoOwner
	}
	if !o.PasswordHash.Valid {
		return "", ErrBadCredentials
	}
	ok, err := s.checkPassword(ctx, o.PasswordHash.String, password)
	if err != nil {
		forget()
		return "", err
	}
	if !ok {
		return "", ErrBadCredentials
	}
	forget()
	s.changing.Lock()
	defer s.changing.Unlock()
	if !s.unchanged(ctx, o) {
		return "", ErrBadCredentials
	}
	return s.newSession(ctx, ua)
}

func (s *Service) newSession(ctx context.Context, ua string) (string, error) {
	t, err := NewToken(SessionPrefix)
	if err != nil {
		return "", err
	}
	if len(ua) > 200 {
		ua = ua[:200]
	}
	now := s.now()
	_ = s.q.DeleteExpiredSessions(ctx, now.Unix())
	err = s.q.CreateSession(ctx, db.CreateSessionParams{TokenHash: HashToken(t), CreatedAt: now.Unix(), ExpiresAt: now.Add(s.SessionTTL(ctx)).Unix(), UserAgent: ua})
	return t, err
}

func (s *Service) Logout(ctx context.Context, token string) error {
	defer s.Ended(ctx)
	return s.q.DeleteSession(ctx, HashToken(token))
}

func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	switch {
	case strings.HasPrefix(token, SessionPrefix):
		ss, err := s.q.GetSession(ctx, HashToken(token))
		if err != nil || ss.ExpiresAt <= s.now().Unix() {
			return Principal{}, ErrUnauthorized
		}
		return Principal{Kind: "owner"}, nil
	case strings.HasPrefix(token, APIPrefix):
		t, err := s.q.GetAPITokenByHash(ctx, HashToken(token))
		if err != nil || t.Widget.Valid || s.expired(t) {
			return Principal{}, ErrUnauthorized
		}
		_ = s.q.TouchAPIToken(ctx, db.TouchAPITokenParams{Now: sql.NullInt64{Int64: s.now().Unix(), Valid: true}, ID: t.ID})
		return tokenPrincipal(t), nil
	}
	return Principal{}, ErrUnauthorized
}

func (s *Service) expired(t db.ApiToken) bool {
	return t.ExpiresAt.Valid && t.ExpiresAt.Int64 <= s.now().Unix()
}

func tokenPrincipal(t db.ApiToken) Principal {
	var scopes []string
	_ = json.Unmarshal([]byte(t.Scopes), &scopes)
	p := Principal{Kind: "token", TokenID: t.ID, Scopes: scopes, Autonomous: t.Autonomous == 1, Cards: t.Cards == 1, Mode: ModeLite, ChatRights: ChatToken, Name: t.Name}
	if t.Mode == ModeDev {
		p.Mode = ModeDev
	}
	if t.ChatRights == ChatAgent {
		p.ChatRights = ChatAgent
	}
	return p
}

func (s *Service) TokenPrincipal(ctx context.Context, id string) (Principal, error) {
	t, err := s.q.GetAPIToken(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Principal{}, err
	}
	if err != nil || t.Widget.Valid || s.expired(t) {
		return Principal{}, ErrUnauthorized
	}
	return tokenPrincipal(t), nil
}

// CreateAPIToken makes a token in the developer mode. What the owner creates goes through CreateOwnerToken.
func (s *Service) CreateAPIToken(ctx context.Context, name string, scopes []string) (id, token string, err error) {
	return s.createAPIToken(ctx, name, scopes, 0, ModeDev)
}

// CreateOwnerToken makes a token in the mode the owner picked, lite when they did not.
func (s *Service) CreateOwnerToken(ctx context.Context, name string, scopes []string, ttl time.Duration, mode string) (id, token string, expires time.Time, err error) {
	if mode == "" {
		mode = ModeLite
	}
	if ttl < 0 || mode != ModeLite && mode != ModeDev {
		return "", "", time.Time{}, ErrBadToken
	}
	if max := s.TokenMaxAge(ctx); max > 0 && (ttl == 0 || ttl > max) {
		ttl = max
	}
	if ttl > 0 {
		expires = s.now().Add(ttl)
	}
	id, token, err = s.createAPIToken(ctx, name, scopes, ttl, mode)
	return id, token, expires, err
}

func (s *Service) createAPIToken(ctx context.Context, name string, scopes []string, ttl time.Duration, mode string) (id, token string, err error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > maxTokenName || len(scopes) == 0 || len(scopes) > 64 {
		return "", "", ErrBadToken
	}
	token, err = NewToken(APIPrefix)
	if err != nil {
		return "", "", err
	}
	id = "tok_" + HashToken(token)[:12]
	sc, _ := json.Marshal(scopes)
	var exp sql.NullInt64
	if ttl > 0 {
		exp = sql.NullInt64{Int64: s.now().Add(ttl).Unix(), Valid: true}
	}
	err = s.q.CreateAPIToken(ctx, db.CreateAPITokenParams{ID: id, Name: name, TokenHash: HashToken(token), Scopes: string(sc), CreatedAt: s.now().Unix(), ExpiresAt: exp, Mode: mode})
	return id, token, err
}

// KeepWhileUsed makes an everyday token last as long from each use as it did from its making.
func (s *Service) KeepWhileUsed(ctx context.Context, id string) error {
	n, err := s.q.KeepTokenWhileUsed(ctx, id)
	if err == nil && n == 0 {
		err = ErrBadToken
	}
	return err
}

// MarkAutonomous says whether the token's client runs with nobody watching. A revoked token is not found.
func (s *Service) MarkAutonomous(ctx context.Context, id string, on bool) error {
	v := int64(0)
	if on {
		v = 1
	}
	n, err := s.q.SetAPITokenAutonomous(ctx, db.SetAPITokenAutonomousParams{Autonomous: v, ID: id})
	if err == nil && n == 0 {
		return ErrBadToken
	}
	return err
}

// MarkCards says whether the token's client shows cards, for clients that do not say so themselves.
func (s *Service) MarkCards(ctx context.Context, id string, on bool) error {
	v := int64(0)
	if on {
		v = 1
	}
	n, err := s.q.SetAPITokenCards(ctx, db.SetAPITokenCardsParams{Cards: v, ID: id})
	if err == nil && n == 0 {
		return ErrBadToken
	}
	return err
}

// SetMode picks the token's mode. A revoked token is not found.
func (s *Service) SetMode(ctx context.Context, id, mode string) error {
	if mode != ModeLite && mode != ModeDev {
		return ErrBadToken
	}
	n, err := s.q.SetAPITokenMode(ctx, db.SetAPITokenModeParams{Mode: mode, ID: id})
	if err == nil && n == 0 {
		return ErrBadToken
	}
	return err
}

// SetChatRights picks what the agent may do in the token's chats.
func (s *Service) SetChatRights(ctx context.Context, id, rights string) error {
	if rights != ChatToken && rights != ChatAgent {
		return ErrBadToken
	}
	n, err := s.q.SetAPITokenChatRights(ctx, db.SetAPITokenChatRightsParams{ChatRights: rights, ID: id})
	if err == nil && n == 0 {
		return ErrBadToken
	}
	return err
}

func (s *Service) RevokeAPIToken(ctx context.Context, id string) error {
	defer s.Ended(ctx)
	return s.q.RevokeAPIToken(ctx, db.RevokeAPITokenParams{RevokedAt: sql.NullInt64{Int64: s.now().Unix(), Valid: true}, ID: id})
}

type owner struct {
	o     db.Owner
	creds []webauthn.Credential
}

func (u owner) WebAuthnID() []byte                         { return u.o.WebauthnID }
func (u owner) WebAuthnName() string                       { return "owner" }
func (u owner) WebAuthnDisplayName() string                { return u.o.Name }
func (u owner) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (s *Service) loadOwner(ctx context.Context) (owner, []db.Passkey, error) {
	o, err := s.q.GetOwner(ctx)
	if err != nil {
		return owner{}, nil, ErrNoOwner
	}
	pks, err := s.q.ListPasskeys(ctx)
	if err != nil {
		return owner{}, nil, err
	}
	u := owner{o: o}
	for _, p := range pks {
		var c webauthn.Credential
		if json.Unmarshal([]byte(p.Credential), &c) == nil {
			u.creds = append(u.creds, c)
		}
	}
	return u, pks, nil
}

func wa(rp RP) (*webauthn.WebAuthn, error) {
	return webauthn.New(&webauthn.Config{RPID: rp.ID, RPDisplayName: "Popcan", RPOrigins: []string{rp.Origin}})
}

func (s *Service) putCeremony(data webauthn.SessionData, name, visitor string) (string, error) {
	id, err := NewToken("")
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, c := range s.ceremony {
		if c.expires.Before(now) {
			delete(s.ceremony, k)
		}
	}
	if len(s.ceremony) >= maxCeremony {
		s.dropCeremony()
	}
	s.ceremony[id] = ceremony{data: data, expires: now.Add(ceremonyTTL), name: name, visitor: visitor}
	return id, nil
}

// dropCeremony makes room by ending the oldest ceremony of whoever has the most open.
func (s *Service) dropCeremony() {
	open := map[string]int{}
	for _, c := range s.ceremony {
		open[c.visitor]++
	}
	oldest := ""
	for id, c := range s.ceremony {
		o, found := s.ceremony[oldest]
		if n, most := open[c.visitor], open[o.visitor]; !found || n > most || n == most && c.expires.Before(o.expires) {
			oldest = id
		}
	}
	delete(s.ceremony, oldest)
}

func (s *Service) takeCeremony(id string) (ceremony, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.ceremony[id]
	delete(s.ceremony, id)
	if !ok || c.expires.Before(s.now()) {
		return ceremony{}, false
	}
	return c, true
}

func (s *Service) BeginPasskeyRegistration(ctx context.Context, rp RP, name string) (json.RawMessage, string, error) {
	u, _, err := s.loadOwner(ctx)
	if err != nil {
		return nil, "", err
	}
	w, err := wa(rp)
	if err != nil {
		return nil, "", ErrPasskey
	}
	excl := make([]protocol.CredentialDescriptor, 0, len(u.creds))
	for _, c := range u.creds {
		excl = append(excl, c.Descriptor())
	}
	opts, data, err := w.BeginRegistration(u, webauthn.WithExclusions(excl), webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementPreferred))
	if err != nil {
		return nil, "", ErrPasskey
	}
	id, err := s.putCeremony(*data, name, "owner")
	if err != nil {
		return nil, "", err
	}
	b, err := json.Marshal(opts)
	return b, id, err
}

func (s *Service) FinishPasskeyRegistration(ctx context.Context, rp RP, ceremonyID string, response []byte) error {
	c, ok := s.takeCeremony(ceremonyID)
	if !ok {
		return ErrBadToken
	}
	w, err := wa(rp)
	if err != nil {
		return ErrPasskey
	}
	u, _, err := s.loadOwner(ctx)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return ErrPasskey
	}
	cred, err := w.CreateCredential(u, c.data, parsed)
	if err != nil {
		return ErrPasskey
	}
	b, _ := json.Marshal(cred)
	name := textcap.Line(strings.TrimSpace(c.name), maxPasskeyName)
	if name == "" {
		name = "Passkey"
	}
	return s.q.CreatePasskey(ctx, db.CreatePasskeyParams{ID: base64.RawURLEncoding.EncodeToString(cred.ID), Name: name, Credential: string(b), CreatedAt: s.now().Unix()})
}

// BeginPasskeyLogin starts a passkey sign-in for a visitor, as Login has them.
func (s *Service) BeginPasskeyLogin(ctx context.Context, rp RP, visitor string) (json.RawMessage, string, error) {
	u, _, err := s.loadOwner(ctx)
	if err != nil {
		return nil, "", err
	}
	if len(u.creds) == 0 {
		return nil, "", ErrBadCredentials
	}
	w, err := wa(rp)
	if err != nil {
		return nil, "", ErrPasskey
	}
	opts, data, err := w.BeginLogin(u)
	if err != nil {
		return nil, "", ErrPasskey
	}
	id, err := s.putCeremony(*data, "", visitor)
	if err != nil {
		return nil, "", err
	}
	b, err := json.Marshal(opts)
	return b, id, err
}

func (s *Service) FinishPasskeyLogin(ctx context.Context, rp RP, ceremonyID string, response []byte, ua string) (string, error) {
	c, ok := s.takeCeremony(ceremonyID)
	if !ok {
		return "", ErrCeremony
	}
	w, err := wa(rp)
	if err != nil {
		return "", ErrPasskey
	}
	u, _, err := s.loadOwner(ctx)
	if err != nil {
		return "", err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return "", ErrPasskeyRefused
	}
	cred, err := w.ValidateLogin(u, c.data, parsed)
	if err != nil {
		return "", ErrPasskeyRefused
	}
	b, _ := json.Marshal(cred)
	_ = s.q.UpdatePasskeyCredential(ctx, db.UpdatePasskeyCredentialParams{Credential: string(b), LastUsedAt: sql.NullInt64{Int64: s.now().Unix(), Valid: true}, ID: base64.RawURLEncoding.EncodeToString(cred.ID)})
	return s.newSession(ctx, ua)
}

func (s *Service) Passkeys(ctx context.Context) ([]db.Passkey, error) { return s.q.ListPasskeys(ctx) }

// RenamePasskey gives a passkey the name the owner knows it by.
func (s *Service) RenamePasskey(ctx context.Context, id, name string) error {
	if name = textcap.Line(strings.TrimSpace(name), maxPasskeyName); name == "" {
		return ErrPasskeyName
	}
	n, err := s.q.RenamePasskey(ctx, db.RenamePasskeyParams{Name: name, ID: id})
	if err == nil && n == 0 {
		err = ErrNoPasskey
	}
	return err
}

func (s *Service) DeletePasskey(ctx context.Context, id string) error {
	st, err := s.State(ctx)
	if err != nil {
		return err
	}
	if !st.HasPassword && st.Passkeys <= 1 {
		return ErrBadCredentials
	}
	return s.q.DeletePasskey(ctx, id)
}

// SessionExpiry says when a session ends and whether ExtendSession would stretch it now.
func (s *Service) SessionExpiry(ctx context.Context, token string) (time.Time, bool, error) {
	if !strings.HasPrefix(token, SessionPrefix) {
		return time.Time{}, false, ErrUnauthorized
	}
	ss, err := s.q.GetSession(ctx, HashToken(token))
	now := s.now()
	if err != nil || ss.ExpiresAt <= now.Unix() {
		return time.Time{}, false, ErrUnauthorized
	}
	expires := time.Unix(ss.ExpiresAt, 0)
	return expires, s.extended(ctx, ss).After(expires) && expires.Sub(now) <= ExtendWindow, nil
}

func (s *Service) extended(ctx context.Context, ss db.Session) time.Time {
	limit := time.Unix(ss.CreatedAt, 0).Add(s.SessionTTL(ctx) + extendCap)
	next := time.Unix(ss.ExpiresAt, 0).Add(extendStep)
	if next.After(limit) {
		return limit
	}
	return next
}

// ExtendSession gives a session in its last minutes another hour, so a sign-in never ends under the owner's hands.
func (s *Service) ExtendSession(ctx context.Context, token string) (time.Time, error) {
	_, ok, err := s.SessionExpiry(ctx, token)
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return time.Time{}, ErrSessionNotExtendable
	}
	ss, err := s.q.GetSession(ctx, HashToken(token))
	if err != nil {
		return time.Time{}, ErrUnauthorized
	}
	next := s.extended(ctx, ss)
	n, err := s.q.ExtendSession(ctx, db.ExtendSessionParams{ExpiresAt: next.Unix(), TokenHash: ss.TokenHash, ExpiresAt_2: s.now().Unix()})
	if err != nil {
		return time.Time{}, err
	}
	if n == 0 {
		return time.Time{}, ErrUnauthorized
	}
	return next, nil
}

func (s *Service) SignedInAt(ctx context.Context, token string) (time.Time, error) {
	if !strings.HasPrefix(token, SessionPrefix) {
		return time.Time{}, ErrUnauthorized
	}
	ss, err := s.q.GetSession(ctx, HashToken(token))
	if err != nil || ss.ExpiresAt <= s.now().Unix() {
		return time.Time{}, ErrUnauthorized
	}
	return time.Unix(ss.CreatedAt, 0), nil
}

func (s *Service) Now() time.Time { return s.now() }
