package people

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	InviteTTL   = 7 * 24 * time.Hour
	MaxPasskeys = 20

	maxName = 80
	// seenEvery is how exactly it is kept when somebody was here.
	seenEvery = time.Minute
)

type Store interface {
	Tx(ctx context.Context, fn func(q *db.Queries) error) error
}

type Deps struct {
	Q       *db.Queries
	Store   Store
	Secrets secrets.Store
	Apps    Apps
	// TTL is how long a sign-in lasts.
	TTL func(ctx context.Context) time.Duration
	// Recent is how long after a sign-in a passkey can be added.
	Recent func(ctx context.Context) time.Duration
	// Ended is told after a sign-in or a right was taken away, so that what is still open can end.
	Ended func(ctx context.Context)
	Now   func() time.Time
}

// People is the Service.
type People struct {
	d          Deps
	ceremonies auth.Ceremonies

	// mu keeps a passkey or a session from landing after the owner took the person's away.
	mu sync.Mutex
}

var _ Service = (*People)(nil)

func New(d Deps) *People { return &People{d: d, ceremonies: auth.Ceremonies{Now: d.Now}} }

func (p *People) now() int64 { return p.d.Now().Unix() }

func (p *People) ended(ctx context.Context) {
	if p.d.Ended != nil {
		p.d.Ended(context.WithoutCancel(ctx))
	}
}

func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func changed(n int64, err error) error {
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func (p *People) Member(ctx context.Context, token string) (auth.Principal, error) {
	if !strings.HasPrefix(token, auth.MemberPrefix) {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	now := p.now()
	ss, err := p.d.Q.PersonSessionGet(ctx, db.PersonSessionGetParams{TokenHash: auth.HashToken(token), Now: now})
	if err != nil {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	if now-ss.UsedAt >= int64(seenEvery/time.Second) {
		_ = p.d.Q.PersonSessionUsed(ctx, db.PersonSessionUsedParams{Now: now, TokenHash: ss.TokenHash})
		_ = p.d.Q.PersonSeen(ctx, db.PersonSeenParams{Now: now, ID: ss.Person})
	}
	return auth.Principal{Kind: auth.KindMember, Person: ss.Person}, nil
}

func (p *People) List(ctx context.Context) ([]Person, error) {
	rows, err := p.d.Q.PersonList(ctx)
	if err != nil {
		return nil, err
	}
	invites, err := p.d.Q.PersonInvites(ctx, p.now())
	if err != nil {
		return nil, err
	}
	keys, err := p.d.Q.PersonPasskeysAll(ctx)
	if err != nil {
		return nil, err
	}
	apps, err := p.d.Q.PersonAppsAll(ctx)
	if err != nil {
		return nil, err
	}
	logins, err := p.d.Q.PersonLoginsAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Person, len(rows))
	at := map[string]*Person{}
	for i, r := range rows {
		out[i] = Person{ID: r.ID, Name: r.Name, Email: r.Email, Created: r.CreatedAt, LastSeen: r.SeenAt, Apps: []string{}, Accounts: []PersonAccount{}}
		at[r.ID] = &out[i]
	}
	for _, x := range invites {
		if o := at[x.Person]; o != nil {
			o.Invited = x.ExpiresAt
		}
	}
	for _, x := range keys {
		if o := at[x.Person]; o != nil {
			o.Passkeys, o.Since = int(x.Passkeys), x.Since
		}
	}
	for _, x := range apps {
		if o := at[x.Person]; o != nil {
			o.Apps = append(o.Apps, x.App)
		}
	}
	return out, p.accounts(ctx, out, logins)
}

func (p *People) one(ctx context.Context, id string) (Person, error) {
	all, err := p.List(ctx)
	if err != nil {
		return Person{}, err
	}
	i := slices.IndexFunc(all, func(o Person) bool { return o.ID == id })
	if i < 0 {
		return Person{}, ErrNotFound
	}
	return all[i], nil
}

func cleaned(in PersonInput) (PersonInput, error) {
	in.Name = textcap.Line(in.Name, maxName)
	in.Email = strings.TrimSpace(in.Email)
	if in.Name == "" {
		return in, ErrInvalid
	}
	if in.Email != "" {
		if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email || len(in.Email) > 254 {
			return in, ErrInvalid
		}
	}
	return in, nil
}

func (p *People) Invite(ctx context.Context, in PersonInput, apps []string) (PersonInvitation, error) {
	in, err := cleaned(in)
	if err != nil {
		return PersonInvitation{}, err
	}
	token, err := auth.NewToken(auth.InvitePrefix)
	if err != nil {
		return PersonInvitation{}, err
	}
	raw := make([]byte, 40)
	if _, err := rand.Read(raw); err != nil {
		return PersonInvitation{}, err
	}
	id, handle := hex.EncodeToString(raw[:8]), raw[8:]
	p.mu.Lock()
	defer p.mu.Unlock()
	expires := p.d.Now().Add(InviteTTL).Unix()
	err = p.d.Store.Tx(ctx, func(q *db.Queries) error {
		all, err := q.PersonList(ctx)
		if err != nil {
			return err
		}
		if len(all) >= MaxPeople {
			return ErrLimit
		}
		if err := q.PersonCreate(ctx, db.PersonCreateParams{ID: id, Name: in.Name, Email: in.Email, WebauthnID: handle, CreatedAt: p.now()}); err != nil {
			return err
		}
		if _, err := giveLogin(ctx, q, id, in.Name); err != nil {
			return err
		}
		if err := putApps(ctx, q, id, apps); err != nil {
			return err
		}
		return q.PersonInvitePut(ctx, db.PersonInvitePutParams{Hash: auth.HashToken(token), Person: id, ExpiresAt: expires})
	})
	if err != nil {
		return PersonInvitation{}, err
	}
	who, err := p.one(ctx, id)
	return PersonInvitation{Person: who, Token: token, Expires: expires}, err
}

func putApps(ctx context.Context, q *db.Queries, id string, apps []string) error {
	for _, app := range apps {
		if _, err := q.ServerAppGet(ctx, app); err != nil {
			return missing(err)
		}
		if err := q.PersonAppPut(ctx, db.PersonAppPutParams{Person: id, App: app}); err != nil {
			return err
		}
	}
	return nil
}

func (p *People) InviteAgain(ctx context.Context, id string) (PersonInvitation, error) {
	token, err := auth.NewToken(auth.InvitePrefix)
	if err != nil {
		return PersonInvitation{}, err
	}
	expires := p.d.Now().Add(InviteTTL).Unix()
	defer p.ended(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	err = p.d.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.PersonGet(ctx, id); err != nil {
			return missing(err)
		}
		if err := shut(ctx, q, id); err != nil {
			return err
		}
		return q.PersonInvitePut(ctx, db.PersonInvitePutParams{Hash: auth.HashToken(token), Person: id, ExpiresAt: expires})
	})
	if err != nil {
		return PersonInvitation{}, err
	}
	p.ceremonies.Forget(id)
	who, err := p.one(ctx, id)
	return PersonInvitation{Person: who, Token: token, Expires: expires}, err
}

// shut takes every way in from a person.
func shut(ctx context.Context, q *db.Queries, id string) error {
	if _, err := q.PersonPasskeysDelete(ctx, id); err != nil {
		return err
	}
	if _, err := q.PersonSessionsDelete(ctx, id); err != nil {
		return err
	}
	return q.DeviceKeysDeleteOf(ctx, sql.NullString{String: id, Valid: true})
}

func (p *People) Update(ctx context.Context, id string, in PersonInput) (Person, error) {
	in, err := cleaned(in)
	if err != nil {
		return Person{}, err
	}
	if err := changed(p.d.Q.PersonUpdate(ctx, db.PersonUpdateParams{Name: in.Name, Email: in.Email, ID: id})); err != nil {
		return Person{}, err
	}
	return p.one(ctx, id)
}

func (p *People) SetApps(ctx context.Context, id string, apps []string) (Person, error) {
	defer p.ended(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	err := p.d.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.PersonGet(ctx, id); err != nil {
			return missing(err)
		}
		if err := q.PersonAppsClear(ctx, id); err != nil {
			return err
		}
		if err := putApps(ctx, q, id, apps); err != nil {
			return err
		}
		return q.DeviceKeysDeleteClosed(ctx, sql.NullString{String: id, Valid: true})
	})
	if err != nil {
		return Person{}, err
	}
	return p.one(ctx, id)
}

func (p *People) SetLogin(ctx context.Context, id, app string, in PersonLogin) error {
	in.Login = strings.TrimSpace(in.Login)
	if in.Login == "" || in.Password == "" || strings.ContainsFunc(in.Login+in.Password, unicode.IsControl) {
		return ErrInvalid
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	who, err := p.d.Q.PersonGet(ctx, id)
	if err != nil {
		return missing(err)
	}
	a, err := p.d.Q.ServerAppGet(ctx, app)
	if err != nil {
		return missing(err)
	}
	ctx = context.WithoutCancel(ctx)
	old, err := p.d.Q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: id, App: app})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	sec := secrets.Secret{Kind: secrets.KindPassword, Name: a.Title + ", " + who.Name, Username: in.Login, Value: in.Password, Private: true}
	ref, err := p.d.Secrets.Put(ctx, old.Secret, sec)
	if old.Secret != "" && errors.Is(err, secrets.ErrNotFound) {
		ref, err = p.d.Secrets.Put(ctx, "", sec)
	}
	if err != nil {
		return err
	}
	err = p.d.Q.PersonLoginPut(ctx, db.PersonLoginPutParams{Person: id, App: app, Login: in.Login, Secret: ref})
	if err != nil && ref != old.Secret {
		return errors.Join(err, p.d.Secrets.Delete(ctx, ref))
	}
	return err
}

func (p *People) DeleteLogin(ctx context.Context, id, app string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	l, err := p.d.Q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: id, App: app})
	if err != nil {
		return missing(err)
	}
	how, err := p.d.Apps.Accounts(ctx, []string{app})
	if err != nil {
		return err
	}
	if how[app].Make && l.GoodAt != 0 {
		return ErrMade
	}
	return p.dropLogin(context.WithoutCancel(ctx), l)
}

func (p *People) dropLogin(ctx context.Context, l db.PeopleLogin) error {
	if err := p.d.Secrets.Delete(ctx, l.Secret); err != nil {
		return err
	}
	_, err := p.d.Q.PersonLoginDelete(ctx, db.PersonLoginDeleteParams{Person: l.Person, App: l.App})
	return err
}

func (p *People) SignOut(ctx context.Context, id string) error {
	defer p.ended(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.d.Q.PersonGet(ctx, id); err != nil {
		return missing(err)
	}
	p.ceremonies.Forget(id)
	return p.d.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.PersonSessionsDelete(ctx, id); err != nil {
			return err
		}
		return q.DeviceKeysDeleteOf(ctx, sql.NullString{String: id, Valid: true})
	})
}

// Remove closes everything first, so that a Stash that fails leaves a person who cannot come in.
func (p *People) Remove(ctx context.Context, id string) error {
	defer p.ended(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	if _, err := p.d.Q.PersonGet(ctx, id); err != nil {
		return missing(err)
	}
	err := p.d.Store.Tx(ctx, func(q *db.Queries) error {
		if err := shut(ctx, q, id); err != nil {
			return err
		}
		if err := q.PersonInviteDelete(ctx, id); err != nil {
			return err
		}
		return q.PersonAppsClear(ctx, id)
	})
	if err != nil {
		return err
	}
	p.ceremonies.Forget(id)
	logins, err := p.d.Q.PersonLogins(ctx, id)
	if err != nil {
		return err
	}
	for _, l := range logins {
		if err := p.dropLogin(ctx, l); err != nil {
			return err
		}
	}
	return changed(p.d.Q.PersonDelete(ctx, id))
}
