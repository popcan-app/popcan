package people

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	kindInvite = "invite"
	kindSignIn = "sign-in"
	kindAdd    = "add"

	firstPasskey = "Passkey"
	maxAgent     = 200
)

type user struct {
	p     db.Person
	creds []webauthn.Credential
}

func (u user) WebAuthnID() []byte                         { return u.p.WebauthnID }
func (u user) WebAuthnName() string                       { return u.p.Name }
func (u user) WebAuthnDisplayName() string                { return u.p.Name }
func (u user) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (p *People) load(ctx context.Context, who db.Person) (user, error) {
	rows, err := p.d.Q.PersonPasskeys(ctx, who.ID)
	if err != nil {
		return user{}, err
	}
	u := user{p: who}
	for _, r := range rows {
		var c webauthn.Credential
		if json.Unmarshal([]byte(r.Credential), &c) == nil {
			u.creds = append(u.creds, c)
		}
	}
	return u, nil
}

func (p *People) host(ctx context.Context) (string, error) {
	o, err := p.d.Q.GetOwner(ctx)
	return o.Name, err
}

func (p *People) invited(ctx context.Context, token string) (db.PeopleInvite, error) {
	i, err := p.d.Q.PersonInviteGet(ctx, auth.HashToken(token))
	switch {
	case err != nil:
		return i, auth.ErrBadToken
	case i.UsedAt != 0:
		return i, auth.ErrLinkUsed
	case i.ExpiresAt <= p.now():
		return i, auth.ErrLinkExpired
	}
	return i, nil
}

func (p *People) CheckInvite(ctx context.Context, _ Visitor, token string) (Invited, error) {
	i, err := p.invited(ctx, token)
	if err != nil {
		return Invited{}, err
	}
	who, err := p.d.Q.PersonGet(ctx, i.Person)
	if err != nil {
		return Invited{}, auth.ErrBadToken
	}
	host, err := p.host(ctx)
	if err != nil {
		return Invited{}, err
	}
	rows, err := p.d.Q.PersonApps(ctx, who.ID)
	if err != nil {
		return Invited{}, err
	}
	out := Invited{Name: who.Name, Host: host, Apps: []string{}, Again: who.SeenAt > 0}
	for _, a := range rows {
		out.Apps = append(out.Apps, a.Title)
	}
	return out, nil
}

func (p *People) BeginInvite(ctx context.Context, v Visitor, token string) (PersonCeremony, error) {
	i, err := p.invited(ctx, token)
	if err != nil {
		return PersonCeremony{}, err
	}
	who, err := p.d.Q.PersonGet(ctx, i.Person)
	if err != nil {
		return PersonCeremony{}, auth.ErrBadToken
	}
	return p.register(ctx, v.RP, who, auth.Ceremony{Kind: kindInvite, Person: who.ID, Invite: i.Hash, Name: firstPasskey, Visitor: v.Name})
}

func (p *People) register(ctx context.Context, rp auth.RP, who db.Person, c auth.Ceremony) (PersonCeremony, error) {
	u, err := p.load(ctx, who)
	if err != nil {
		return PersonCeremony{}, err
	}
	if len(u.creds) >= MaxPasskeys {
		return PersonCeremony{}, ErrLimit
	}
	w, err := auth.WebAuthn(rp)
	if err != nil {
		return PersonCeremony{}, auth.ErrPasskey
	}
	known := make([]protocol.CredentialDescriptor, 0, len(u.creds))
	for _, k := range u.creds {
		known = append(known, k.Descriptor())
	}
	opts, data, err := w.BeginRegistration(u, webauthn.WithExclusions(known), webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
		RequireResidentKey: protocol.ResidentKeyRequired(), ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired,
	}))
	if err != nil {
		return PersonCeremony{}, auth.ErrPasskey
	}
	c.Data = *data
	return p.pending(c, opts)
}

func (p *People) pending(c auth.Ceremony, opts any) (PersonCeremony, error) {
	b, err := json.Marshal(opts)
	if err != nil {
		return PersonCeremony{}, err
	}
	id, err := p.ceremonies.Put(c)
	return PersonCeremony{Ceremony: id, Options: b}, err
}

func (p *People) take(id, kind string) (auth.Ceremony, error) {
	c, ok := p.ceremonies.Take(id)
	if !ok || c.Kind != kind {
		return c, auth.ErrCeremony
	}
	return c, nil
}

// made checks a new passkey. Its id must be nobody else's, which the table insists on.
func (p *People) made(ctx context.Context, rp auth.RP, c auth.Ceremony, response json.RawMessage) (db.PersonPasskeyCreateParams, error) {
	var none db.PersonPasskeyCreateParams
	who, err := p.d.Q.PersonGet(ctx, c.Person)
	if err != nil {
		return none, auth.ErrCeremony
	}
	u, err := p.load(ctx, who)
	if err != nil {
		return none, err
	}
	if len(u.creds) >= MaxPasskeys {
		return none, ErrLimit
	}
	w, err := auth.WebAuthn(rp)
	if err != nil {
		return none, auth.ErrPasskey
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return none, auth.ErrPasskey
	}
	cred, err := w.CreateCredential(u, c.Data, parsed)
	if err != nil {
		return none, auth.ErrPasskey
	}
	b, err := json.Marshal(cred)
	if err != nil {
		return none, err
	}
	return db.PersonPasskeyCreateParams{ID: base64.RawURLEncoding.EncodeToString(cred.ID), Person: who.ID, Name: c.Name, Credential: string(b), CreatedAt: p.now()}, nil
}

func (p *People) FinishInvite(ctx context.Context, v Visitor, ceremony string, response json.RawMessage) (Signed, error) {
	if v.Session != "" {
		defer p.ended(ctx)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	c, err := p.take(ceremony, kindInvite)
	if err != nil {
		return Signed{}, err
	}
	key, err := p.made(ctx, v.RP, c, response)
	if err != nil {
		return Signed{}, err
	}
	ctx = context.WithoutCancel(ctx)
	var s Signed
	ttl := p.d.TTL(ctx)
	err = p.d.Store.Tx(ctx, func(q *db.Queries) error {
		if who, err := q.PersonInviteTake(ctx, db.PersonInviteTakeParams{Now: p.now(), Hash: c.Invite}); err != nil || who != c.Person {
			return auth.ErrBadToken
		}
		if err := q.PersonPasskeyCreate(ctx, key); err != nil {
			return auth.ErrPasskey
		}
		s, err = p.session(ctx, q, c.Person, v, ttl)
		return err
	})
	return s, err
}

func (p *People) session(ctx context.Context, q *db.Queries, person string, v Visitor, ttl time.Duration) (Signed, error) {
	token, err := auth.NewToken(auth.MemberPrefix)
	if err != nil {
		return Signed{}, err
	}
	now := p.d.Now()
	s := Signed{Token: token, Expires: now.Add(ttl)}
	if _, err := q.PersonSessionsPrune(ctx, now.Unix()); err != nil {
		return Signed{}, err
	}
	if v.Session != "" {
		if _, err := q.PersonSessionDelete(ctx, auth.HashToken(v.Session)); err != nil {
			return Signed{}, err
		}
	}
	if err := q.PersonSessionCreate(ctx, db.PersonSessionCreateParams{TokenHash: auth.HashToken(token), Person: person, Now: now.Unix(), ExpiresAt: s.Expires.Unix(), UserAgent: textcap.Line(v.UserAgent, maxAgent)}); err != nil {
		return Signed{}, err
	}
	return s, q.PersonSeen(ctx, db.PersonSeenParams{Now: now.Unix(), ID: person})
}

// BeginSignIn names nobody's passkeys: the browser offers those it has for this address.
func (p *People) BeginSignIn(_ context.Context, v Visitor) (PersonCeremony, error) {
	w, err := auth.WebAuthn(v.RP)
	if err != nil {
		return PersonCeremony{}, auth.ErrPasskey
	}
	opts, data, err := w.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return PersonCeremony{}, auth.ErrPasskey
	}
	return p.pending(auth.Ceremony{Data: *data, Kind: kindSignIn, Visitor: v.Name}, opts)
}

func (p *People) FinishSignIn(ctx context.Context, v Visitor, ceremony string, response json.RawMessage) (Signed, error) {
	if v.Session != "" {
		defer p.ended(ctx)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	c, err := p.take(ceremony, kindSignIn)
	if err != nil {
		return Signed{}, err
	}
	w, err := auth.WebAuthn(v.RP)
	if err != nil {
		return Signed{}, auth.ErrPasskey
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return Signed{}, auth.ErrPasskeyRefused
	}
	var who user
	cred, err := w.ValidateDiscoverableLogin(func(_, handle []byte) (webauthn.User, error) {
		row, err := p.d.Q.PersonByHandle(ctx, handle)
		if err != nil {
			return nil, err
		}
		who, err = p.load(ctx, row)
		return who, err
	}, c.Data, parsed)
	if err != nil {
		return Signed{}, auth.ErrPasskeyRefused
	}
	b, err := json.Marshal(cred)
	if err != nil {
		return Signed{}, err
	}
	ctx = context.WithoutCancel(ctx)
	var s Signed
	// Asked outside the transaction, which may hold the only connection.
	ttl := p.d.TTL(ctx)
	err = p.d.Store.Tx(ctx, func(q *db.Queries) error {
		n, err := q.PersonPasskeyUsed(ctx, db.PersonPasskeyUsedParams{Credential: string(b), LastUsedAt: p.now(), ID: base64.RawURLEncoding.EncodeToString(cred.ID), Person: who.p.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return auth.ErrPasskeyRefused
		}
		s, err = p.session(ctx, q, who.p.ID, v, ttl)
		return err
	})
	return s, err
}

func (p *People) Me(ctx context.Context, person, token string) (Me, error) {
	who, err := p.d.Q.PersonGet(ctx, person)
	if err != nil {
		return Me{}, missing(err)
	}
	ss, err := p.d.Q.PersonSessionGet(ctx, db.PersonSessionGetParams{TokenHash: auth.HashToken(token), Now: p.now()})
	if err != nil || ss.Person != person {
		return Me{}, auth.ErrUnauthorized
	}
	host, err := p.host(ctx)
	return Me{Person: who.ID, Name: who.Name, Email: who.Email, Host: host, Expires: ss.ExpiresAt}, err
}

func (p *People) allowed(ctx context.Context, person string) ([]string, error) {
	rows, err := p.d.Q.PersonApps(ctx, person)
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids, err
}

func (p *People) Apps(ctx context.Context, person string) ([]MyApp, error) {
	ids, err := p.allowed(ctx, person)
	if err != nil || len(ids) == 0 {
		return []MyApp{}, err
	}
	logins, err := p.d.Q.PersonLogins(ctx, person)
	if err != nil {
		return nil, err
	}
	got, err := p.d.Apps.ForPeople(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]MyApp, 0, len(got))
	for _, a := range got {
		if !slices.Contains(ids, a.ID) {
			continue
		}
		a.Login = slices.ContainsFunc(logins, func(l db.PeopleLogin) bool { return l.App == a.ID && l.GoodAt >= 0 })
		out = append(out, a)
	}
	return out, nil
}

// Login is hidden with the app: what the owner closed shows no password either.
func (p *People) Login(ctx context.Context, person, app string) (PersonLogin, error) {
	who, err := p.d.Q.PersonGet(ctx, person)
	if err != nil {
		return PersonLogin{}, missing(err)
	}
	ids, err := p.allowed(ctx, person)
	if err != nil {
		return PersonLogin{}, err
	}
	if !slices.Contains(ids, app) {
		return PersonLogin{}, ErrNotFound
	}
	l, err := p.d.Q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: person, App: app})
	if err != nil {
		return PersonLogin{}, missing(err)
	}
	if l.GoodAt < 0 {
		return PersonLogin{}, ErrNotFound
	}
	v, err := p.d.Secrets.Value(ctx, l.Secret, who.Name)
	if errors.Is(err, secrets.ErrNotFound) {
		err = ErrNotFound
	}
	if err != nil {
		return PersonLogin{}, err
	}
	return PersonLogin{Login: l.Login, Password: v}, nil
}

func (p *People) Passkeys(ctx context.Context, person string) ([]MyPasskey, error) {
	rows, err := p.d.Q.PersonPasskeys(ctx, person)
	out := make([]MyPasskey, 0, len(rows))
	for _, r := range rows {
		out = append(out, MyPasskey{ID: r.ID, Name: r.Name, Created: r.CreatedAt, LastUsed: r.LastUsedAt})
	}
	return out, err
}

func (p *People) Recent(ctx context.Context, person, token string) error {
	ss, err := p.d.Q.PersonSessionGet(ctx, db.PersonSessionGetParams{TokenHash: auth.HashToken(token), Now: p.now()})
	if err != nil || ss.Person != person {
		return auth.ErrUnauthorized
	}
	if p.now()-ss.CreatedAt > int64(p.d.Recent(ctx)/time.Second) {
		return ErrOld
	}
	return nil
}

func (p *People) BeginPasskey(ctx context.Context, person string, v Visitor, name string) (PersonCeremony, error) {
	if name = textcap.Line(name, maxName); name == "" {
		name = firstPasskey
	}
	who, err := p.d.Q.PersonGet(ctx, person)
	if err != nil {
		return PersonCeremony{}, missing(err)
	}
	return p.register(ctx, v.RP, who, auth.Ceremony{Kind: kindAdd, Person: person, Name: name, Visitor: "person:" + person})
}

func (p *People) FinishPasskey(ctx context.Context, person, token string, v Visitor, ceremony string, response json.RawMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, err := p.take(ceremony, kindAdd)
	if err != nil {
		return err
	}
	if c.Person != person {
		return auth.ErrCeremony
	}
	key, err := p.made(ctx, v.RP, c, response)
	if err != nil {
		return err
	}
	return p.d.Store.Tx(ctx, func(q *db.Queries) error {
		if err := p.still(ctx, q, person, token); err != nil {
			return err
		}
		if err := q.PersonPasskeyCreate(ctx, key); err != nil {
			return auth.ErrPasskey
		}
		return nil
	})
}

// still asks again for the session: a request is let in by its head, and its body can come after the session ended.
func (p *People) still(ctx context.Context, q *db.Queries, person, token string) error {
	ss, err := q.PersonSessionGet(ctx, db.PersonSessionGetParams{TokenHash: auth.HashToken(token), Now: p.now()})
	if err != nil || ss.Person != person {
		return auth.ErrUnauthorized
	}
	return nil
}

func (p *People) RenamePasskey(ctx context.Context, person, id, name string) error {
	if name = textcap.Line(name, maxName); name == "" {
		return ErrInvalid
	}
	return changed(p.d.Q.PersonPasskeyRename(ctx, db.PersonPasskeyRenameParams{Name: name, ID: id, Person: person}))
}

func (p *People) DeletePasskey(ctx context.Context, person, token, id string) error {
	defer p.ended(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.d.Store.Tx(ctx, func(q *db.Queries) error {
		if err := p.still(ctx, q, person, token); err != nil {
			return err
		}
		rows, err := q.PersonPasskeys(ctx, person)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(rows, func(r db.PeoplePasskey) bool { return r.ID == id }) {
			return ErrNotFound
		}
		if len(rows) == 1 {
			return ErrLast
		}
		if _, err := q.PersonPasskeyDelete(ctx, db.PersonPasskeyDeleteParams{ID: id, Person: person}); err != nil {
			return err
		}
		_, err = q.PersonSessionsDeleteOthers(ctx, db.PersonSessionsDeleteOthersParams{Person: person, TokenHash: auth.HashToken(token)})
		return err
	})
}

func (p *People) Sessions(ctx context.Context, person, token string) ([]MySession, error) {
	rows, err := p.d.Q.PersonSessions(ctx, db.PersonSessionsParams{Person: person, Now: p.now()})
	out := make([]MySession, 0, len(rows))
	here := auth.HashToken(token)
	for _, r := range rows {
		out = append(out, MySession{UserAgent: r.UserAgent, Created: r.CreatedAt, LastUsed: r.UsedAt, Here: r.TokenHash == here})
	}
	return out, err
}

func (p *People) SignOutOthers(ctx context.Context, person, token string) error {
	defer p.ended(ctx)
	_, err := p.d.Q.PersonSessionsDeleteOthers(ctx, db.PersonSessionsDeleteOthersParams{Person: person, TokenHash: auth.HashToken(token)})
	return err
}

func (p *People) SignOutMe(ctx context.Context, token string) error {
	defer p.ended(ctx)
	_, err := p.d.Q.PersonSessionDelete(ctx, auth.HashToken(token))
	return err
}
