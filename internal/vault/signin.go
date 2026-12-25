package vault

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// BoundLogin is a login bound to an app or site, without its values.
type BoundLogin struct {
	ID          string
	Kind        Kind
	Name        string
	Slug        string
	Username    string
	Email       string
	HasPassword bool
	HasCode     bool
	Fields      []string
	Access      Access
	NoClients   bool
	apps        []string
}

// In says whether the login may be used in an Android profile, 0 for the main one.
func (b BoundLogin) In(profile int) bool { return offeredIn(profilesOf(b.apps), profile) }

// For says whether the login may be used in this app, or without one in the browser of the main profile.
func (b BoundLogin) For(app string) bool {
	if app == "" {
		return b.In(0)
	}
	pkg, user, ok := deviceapi.ParseAppTarget(app)
	return ok && usableIn(b.apps, pkg, user)
}

// usableIn goes by the bindings to the app itself, and by all of them when there is none.
func usableIn(apps []string, pkg string, user int) bool {
	var there []string
	for _, a := range apps {
		if p, _, _, ok := loginApp(a); ok && p == pkg {
			there = append(there, a)
		}
	}
	if len(there) == 0 {
		there = apps
	}
	return offeredIn(profilesOf(there), user)
}

const (
	PartLogin    = "login"
	PartPassword = "password"
	PartCode     = "code"
	PartField    = "field:"
)

// SignIn is what an answered sign-in request leaves in Stash.
type SignIn struct {
	// Client answers came through a client's card, which a person is supposed to have filled in: they never replace
	// what Stash already holds.
	Client bool
	// ByClient is a sign-in a connected client asked for.
	ByClient bool
	Name     string
	Username string
	Password string
	Fields   []StashField
	App      string
	Site     string
}

// BoundEntry is an entry as it is now, without its values.
func (s *Service) BoundEntry(ctx context.Context, id string) (BoundLogin, error) {
	r, err := s.get(ctx, id)
	if err != nil {
		return BoundLogin{}, err
	}
	return s.boundOf(r)
}

// Bound lists the sign-ins bound to exactly this app (as FormatAppTarget writes it) or site.
func (s *Service) Bound(ctx context.Context, app, site string) ([]BoundLogin, error) {
	rows, err := s.st.Q.StashBound(ctx, db.StashBoundParams{App: app, Site: site})
	if err != nil {
		return nil, err
	}
	out := make([]BoundLogin, 0, len(rows))
	for _, r := range rows {
		if b, err := s.boundOf(r); err == nil && b.For(app) {
			out = append(out, b)
		}
	}
	return out, nil
}

func (s *Service) boundOf(r db.StashEntry) (BoundLogin, error) {
	sec, err := s.openSecret(r.ID, r.Sealed)
	if err != nil {
		return BoundLogin{}, err
	}
	b := BoundLogin{
		ID: r.ID, Kind: Kind(r.Kind), Name: r.Name, Slug: r.Slug, Username: cmp.Or(r.Username, r.Email), Email: r.Email, HasPassword: sec.hasValue(r.Ref), HasCode: sec.hasSeed(),
		Access: Access(r.Access), NoClients: r.NoClients == 1, apps: listOf(r.Apps),
	}
	if b.Kind == KindCard {
		for _, f := range declare.CardFields {
			if f == "card number" && b.HasPassword || cardPart(r, sec, sec.Value, f) != "" {
				b.Fields = append(b.Fields, f)
			}
		}
		return b, nil
	}
	for _, f := range sec.Fields {
		if f.Value != "" {
			b.Fields = append(b.Fields, f.Label)
		}
	}
	return b, nil
}

// Part opens one value of an entry for the server to type. The caller never hands it on.
func (s *Service) Part(ctx context.Context, id, part string) (string, error) {
	r, err := s.get(ctx, id)
	if err != nil {
		return "", err
	}
	return s.partOf(r, part)
}

// PartToHide is Part for a value that must stay hidden after it was typed: it reads deleted and joined entries as well.
func (s *Service) PartToHide(ctx context.Context, id, part string) (string, error) {
	r, err := s.any(ctx, s.st.Q, id)
	if err != nil {
		return "", err
	}
	return s.partOf(r, part)
}

func (s *Service) partOf(r db.StashEntry, part string) (string, error) {
	if part == PartLogin {
		if r.Username == "" && r.Email == "" {
			return "", ErrNotFound
		}
		return cmp.Or(r.Username, r.Email), nil
	}
	if part == PartCode {
		c, err := s.codeOf(r)
		return c.Code, err
	}
	sec, err := s.openSecret(r.ID, r.Sealed)
	if err != nil {
		return "", err
	}
	label, field := strings.CutPrefix(part, PartField)
	if single := r.Kind == string(KindCard) || r.Kind == string(KindKey) || r.Kind == string(KindNote); field && single {
		v := sec.Value
		if r.Ref != "" {
			if v, err = s.resolve(r.Ref); err != nil {
				return "", err
			}
		}
		if r.Kind == string(KindCard) {
			v = cardPart(r, sec, v, label)
		}
		if v == "" {
			return "", ErrNotFound
		}
		return v, nil
	}
	if field {
		i := slices.IndexFunc(sec.Fields, func(f StashField) bool { return f.Label == label && f.Value != "" })
		if i < 0 {
			return "", ErrNotFound
		}
		return sec.Fields[i].Value, nil
	}
	if part != PartPassword || r.Kind != string(KindLogin) {
		return "", ErrInvalid
	}
	v := sec.Value
	if r.Ref != "" {
		if v, err = s.resolve(r.Ref); err != nil {
			return "", err
		}
	}
	if v == "" {
		return "", ErrNotFound
	}
	return v, nil
}

// Typed notes in an entry's history that the server typed one of its parts and where.
func (s *Service) Typed(ctx context.Context, id, part string, at Place, by StashActor) {
	_ = s.noted(ctx, s.st.Q, id, by, mark{change: "read", summary: "Typed on the phone", used: usedOf(part), place: at})
}

// SaveSignIn stores a sign-in in the transaction that claim runs first in. An entry bound to the same
// place with the same username gets the new values; otherwise a new entry is made.
func (s *Service) SaveSignIn(ctx context.Context, in SignIn, by StashActor, claim func(q *db.Queries) error, done func(q *db.Queries, id, slug string) error) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		if err := claim(q); err != nil {
			return err
		}
		id, slug, err := s.saveSignIn(ctx, q, in, by)
		if err != nil {
			return err
		}
		return done(q, id, slug)
	})
}

func (s *Service) saveSignIn(ctx context.Context, q *db.Queries, in SignIn, by StashActor) (id, slug string, err error) {
	username := textcap.Line(in.Username, 300)
	if username != "" {
		rows, err := q.StashBound(ctx, db.StashBoundParams{App: in.App, Site: in.Site})
		if err != nil {
			return "", "", err
		}
		for _, r := range rows {
			if r.Kind == string(KindLogin) && r.Ref == "" && strings.EqualFold(r.Username, username) && s.takes(r, in) && (BoundLogin{apps: listOf(r.Apps)}).For(in.App) {
				return r.ID, r.Slug, s.updateSignIn(ctx, q, r, in, by)
			}
		}
	}
	v := in.Password
	create := StashInput{Kind: KindLogin, Name: in.Name, Username: username, Value: &v, Fields: in.Fields, Access: AccessAll, NoClients: !in.ByClient}
	if IsRef(v) {
		create.Value = nil
	}
	if in.App != "" {
		create.Apps = []string{in.App}
	}
	if in.Site != "" {
		create.Sites = []string{in.Site}
	}
	if id, err = s.create(ctx, q, create, by); err != nil {
		return "", "", err
	}
	r, err := q.StashGet(ctx, id)
	if err != nil {
		return "", "", err
	}
	if create.Value == nil {
		return id, r.Slug, s.updateSignIn(ctx, q, r, in, by)
	}
	return id, r.Slug, nil
}

// takes says whether an entry may get what was typed. A client chose where its own entry is used, so the owner's word does
// not go there.
func (s *Service) takes(r db.StashEntry, in SignIn) bool {
	if in.Client {
		return s.same(r, in)
	}
	return r.ByKind != byClient
}

func (s *Service) same(r db.StashEntry, in SignIn) bool {
	sec, err := s.openSecret(r.ID, r.Sealed)
	return err == nil && len(in.Fields) == 0 && (in.Password == "" || sec.Value == in.Password)
}

func (s *Service) updateSignIn(ctx context.Context, q *db.Queries, r db.StashEntry, in SignIn, by StashActor) error {
	sec, err := s.openSecret(r.ID, r.Sealed)
	if err != nil {
		return err
	}
	if in.Password != "" {
		sec.Value = in.Password
	}
	for _, f := range cleanFields(in.Fields) {
		i := slices.IndexFunc(sec.Fields, func(x StashField) bool { return x.Label == f.Label })
		if i >= 0 {
			sec.Fields[i] = f
		} else if len(sec.Fields) < maxFields {
			sec.Fields = append(sec.Fields, f)
		}
	}
	sealed, err := s.sealSecret(r.ID, sec)
	if err != nil {
		return err
	}
	if err := q.StashUpdate(ctx, db.StashUpdateParams{
		Name: r.Name, Slug: r.Slug, Username: r.Username, Email: r.Email, Note: r.Note, Sealed: sealed, Ref: r.Ref, Meta: r.Meta, Access: r.Access, Sites: r.Sites, Apps: r.Apps,
		HasPassword: b2i(sec.hasValue(r.Ref)), HasCode: r.HasCode, Devices: r.Devices, ByKind: by.Kind, ByName: by.Name, UpdatedAt: s.now().Unix(), ID: r.ID,
	}); err != nil {
		return err
	}
	return s.history(ctx, q, r.ID, by, "value", "Value changed")
}

// SlugOf is the entry's slug, empty when it is gone.
func (s *Service) SlugOf(ctx context.Context, id string) string {
	r, err := s.get(ctx, id)
	if err != nil {
		return ""
	}
	return r.Slug
}

// SealFor seals bytes that live outside Stash under its key, bound to the id they belong to.
func (s *Service) SealFor(id string, b []byte) ([]byte, error) {
	key, err := s.keys.Load()
	if err != nil {
		return nil, err
	}
	return seal(key, id, b)
}

func (s *Service) OpenFor(id string, sealed []byte) ([]byte, error) {
	key, err := s.keys.Load()
	if err != nil {
		return nil, err
	}
	return open(key, id, sealed)
}

// Tx runs f in one transaction, for answers that save nothing here.
func (s *Service) Tx(ctx context.Context, f func(q *db.Queries) error) error { return s.st.Tx(ctx, f) }
