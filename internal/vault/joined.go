package vault

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxAlike = 200
	maxChain = 20
)

// ErrDiffers refuses to join two logins that hold different things of one sort until the owner says which to keep.
var ErrDiffers = errors.New("stash: the two logins hold different passwords, codes or user names")

// JoinError says what two logins have too much of to be one.
type JoinError struct{ Reason string }

func (e *JoinError) Error() string { return "stash: the two logins together have " + e.Reason }

func (e *JoinError) Is(target error) bool { return target == ErrFull }

const (
	tooManyPasskeys = "too-many-passkeys"
	tooManySites    = "too-many-sites"
	tooManyApps     = "too-many-apps"
)

// fits says whether two logins may become one, by the first thing they have too much of.
func fits(a, b db.StashEntry) error {
	sites, _ := added(listOf(a.Sites), listOf(b.Sites))
	apps, _ := added(listOf(a.Apps), listOf(b.Apps))
	switch {
	case a.Passkeys+b.Passkeys > maxPasskeysOf:
		return &JoinError{tooManyPasskeys}
	case len(sites) > maxBindings:
		return &JoinError{tooManySites}
	case len(apps) > maxBindings:
		return &JoinError{tooManyApps}
	}
	return nil
}

// StashPart is a login that was joined into another one.
type StashPart struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username,omitempty"`
	JoinedAt int64  `json:"joinedAt"`
	Access   Access `json:"access" enum:"me,ask,all" doc:"Who could use it before it was joined"`
	Stricter bool   `json:"stricter" doc:"Fewer may use the joined login since then, because of this part"`
}

// StashSide is one of two logins that look alike.
type StashSide struct {
	StashSummary
	Sites   []string  `json:"sites"`
	Apps    []string  `json:"apps"`
	LastUse *StashUse `json:"lastUse,omitempty" doc:"Missing while nobody has used it"`
}

// StashAlike are two logins that look like one account.
type StashAlike struct {
	Into    StashSide `json:"into"`
	From    StashSide `json:"from"`
	Place   string    `json:"place" doc:"The site or app both are for"`
	Differs []string  `json:"differs" enum:"password,code,username" doc:"What both have and is not the same: the owner says which login to keep. Empty when nothing gets lost"`
	Cannot  string    `json:"cannot,omitempty" enum:"too-many-passkeys,too-many-sites,too-many-apps" doc:"Why the two cannot be joined as they are"`
}

type slotRow struct {
	Key     string `json:"key"`
	Profile int64  `json:"profile"`
}

// gave is what a joined login added to the other one, so that it can be taken out again. It holds no value.
type gave struct {
	At       int64     `json:"at,omitempty"`
	Stricter bool      `json:"stricter,omitempty"`
	Named    string    `json:"named,omitempty"`
	Was      string    `json:"was,omitempty"`
	Password bool      `json:"password,omitempty"`
	Code     bool      `json:"code,omitempty"`
	Username bool      `json:"username,omitempty"`
	Email    bool      `json:"email,omitempty"`
	Note     bool      `json:"note,omitempty"`
	Fields   []string  `json:"fields,omitempty"`
	Sites    []string  `json:"sites,omitempty"`
	Apps     []string  `json:"apps,omitempty"`
	Passkeys []string  `json:"passkeys,omitempty"`
	Certs    []string  `json:"certs,omitempty"`
	Pins     []string  `json:"pins,omitempty"`
	Slots    []slotRow `json:"slots,omitempty"`
	// Everywhere says that the login had no app before, and was for every profile.
	Everywhere bool `json:"everywhere,omitempty"`
}

func listOf(raw string) []string {
	out := []string{}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func added(to, more []string) (all, fresh []string) {
	for _, m := range more {
		if !slices.Contains(to, m) {
			to, fresh = append(to, m), append(fresh, m)
		}
	}
	return to, fresh
}

func without(l, gone []string) []string {
	return slices.DeleteFunc(l, func(x string) bool { return slices.Contains(gone, x) })
}

func stricter(a, b string) string {
	for _, x := range []Access{AccessMe, AccessAsk} {
		if a == string(x) || b == string(x) {
			return string(x)
		}
	}
	return a
}

// differ names what two logins both hold and is not the same.
func differ(a, b db.StashEntry, x, y secret) []string {
	out := []string{}
	if x.hasValue(a.Ref) && y.hasValue(b.Ref) && (x.Value != y.Value || a.Ref != b.Ref) {
		out = append(out, PartPassword)
	}
	if x.hasSeed() && y.hasSeed() && (x.Seed != y.Seed || x.SeedRef != y.SeedRef) {
		out = append(out, PartCode)
	}
	if a.Username != "" && b.Username != "" && !strings.EqualFold(a.Username, b.Username) {
		out = append(out, "username")
	}
	return out
}

func (s *Service) loginIn(ctx context.Context, q *db.Queries, id string) (db.StashEntry, secret, error) {
	r, err := s.getIn(ctx, q, id)
	if err != nil {
		return r, secret{}, err
	}
	if r.Own == 1 || r.Kind != string(KindLogin) {
		return r, secret{}, ErrNotFound
	}
	sec, err := s.openSecret(r.ID, r.Sealed)
	return r, sec, err
}

// Join puts what the login from holds into the login into. Where both hold something of one sort, into keeps its own, and
// that needs keep: the owner's word. The joined login is called name when one is given. Nothing is lost: from stays, out of sight, until it is taken out again.
func (s *Service) Join(ctx context.Context, into, from string, keep bool, name string, by StashActor) (StashEntry, error) {
	err := s.st.Tx(ctx, func(q *db.Queries) error { return s.join(ctx, q, into, from, keep, name, by) })
	if err != nil {
		return StashEntry{}, err
	}
	return s.passkeyChanged(ctx, into)
}

func (s *Service) join(ctx context.Context, q *db.Queries, into, from string, keep bool, name string, by StashActor) error {
	if into == from {
		return ErrInvalid
	}
	r, sec, err := s.loginIn(ctx, q, into)
	if err != nil {
		return err
	}
	p, more, err := s.loginIn(ctx, q, from)
	if err != nil {
		return err
	}
	if err := fits(r, p); err != nil {
		return err
	}
	if !keep && len(differ(r, p, sec, more)) > 0 {
		return ErrDiffers
	}
	g := gave{At: s.now().Unix()}
	took := func(part string) { sec.setBy(part, more.Set[part]) }
	if name = textcap.Line(name, 200); name != "" && name != r.Name {
		g.Was, g.Named, r.Name = r.Name, name, name
	}
	if !sec.hasValue(r.Ref) && more.hasValue(p.Ref) {
		sec.Value, r.Ref, g.Password = more.Value, p.Ref, true
		took(PartPassword)
	}
	if !sec.hasSeed() && more.hasSeed() {
		sec.Seed, sec.SeedRef, g.Code = more.Seed, more.SeedRef, true
		took(PartCode)
	}
	if r.Username == "" && p.Username != "" {
		r.Username, g.Username = p.Username, true
	}
	if r.Email == "" && p.Email != "" {
		r.Email, g.Email = p.Email, true
	}
	if note := strings.TrimSpace(r.Note + "\n" + p.Note); p.Note != "" && !strings.Contains(r.Note, p.Note) && len(note) <= 2000 {
		r.Note, g.Note = note, true
	}
	for _, f := range more.Fields {
		if len(sec.Fields) < maxFields && !slices.ContainsFunc(sec.Fields, func(x StashField) bool { return x.Label == f.Label }) {
			sec.Fields, g.Fields = append(sec.Fields, f), append(g.Fields, f.Label)
			took(PartField + f.Label)
		}
	}
	sites, apps := listOf(r.Sites), listOf(r.Apps)
	g.Everywhere = len(apps) == 0 && r.Unplaced == 0
	sites, g.Sites = added(sites, listOf(p.Sites))
	apps, g.Apps = added(apps, listOf(p.Apps))
	slices.Sort(sites)
	slices.Sort(apps)
	r.Sites, r.Apps = jsonOf(sites), jsonOf(apps)
	r.Unplaced = b2i(len(apps) == 0 && r.Unplaced+p.Unplaced > 0)
	was := r.Access
	r.Access = stricter(r.Access, p.Access)
	g.Stricter = r.Access != was
	if p.NoClients == 1 {
		if err := q.StashDenyClients(ctx, into); err != nil {
			return err
		}
	}
	if err := s.store(ctx, q, r, sec, by, "Joined with "+p.Name); err != nil {
		return err
	}
	if err := s.moveMarks(ctx, q, into, from, &g); err != nil {
		return err
	}
	return q.StashSetJoined(ctx, db.StashSetJoinedParams{JoinedInto: into, Gave: jsonOf(g), ID: from})
}

// store writes an entry back whose row and secret were changed here.
func (s *Service) store(ctx context.Context, q *db.Queries, r db.StashEntry, sec secret, by StashActor, summary string) error {
	sealed, err := s.sealSecret(r.ID, sec)
	if err != nil {
		return err
	}
	if err := q.StashUpdate(ctx, db.StashUpdateParams{
		Name: r.Name, Slug: r.Slug, Username: r.Username, Email: r.Email, Note: r.Note, Sealed: sealed, Ref: r.Ref, Meta: r.Meta, Access: r.Access, Sites: r.Sites, Apps: r.Apps, Unplaced: r.Unplaced,
		HasPassword: b2i(r.Kind == string(KindLogin) && sec.hasValue(r.Ref)), HasCode: b2i(sec.hasSeed()), Devices: r.Devices, ByKind: by.Kind, ByName: by.Name, UpdatedAt: s.now().Unix(), ID: r.ID,
	}); err != nil {
		return err
	}
	return s.history(ctx, q, r.ID, by, "edit", summary)
}

// moveMarks moves the passkeys and slots, and copies the certificates by which an app is known.
func (s *Service) moveMarks(ctx context.Context, q *db.Queries, into, from string, g *gave) error {
	keys, err := q.StashPasskeysOf(ctx, from)
	if err != nil {
		return err
	}
	for _, k := range keys {
		g.Passkeys = append(g.Passkeys, k.ID)
	}
	if err := s.movePasskeys(ctx, q, from, into, g.Passkeys); err != nil {
		return err
	}
	certs, err := q.StashCertsOf(ctx, from)
	if err != nil {
		return err
	}
	for _, c := range certs {
		n, err := q.StashAddCert(ctx, db.StashAddCertParams{EntryID: into, Target: c.Target, Cert: c.Cert})
		if err != nil {
			return err
		}
		if n > 0 {
			g.Certs = append(g.Certs, c.Target)
		}
	}
	pins, err := q.StashPinsOf(ctx, from)
	if err != nil {
		return err
	}
	for _, p := range pins {
		n, err := q.StashAddPin(ctx, db.StashAddPinParams{EntryID: into, Package: p.Package, Signers: p.Signers})
		if err != nil {
			return err
		}
		if n > 0 {
			g.Pins = append(g.Pins, p.Package)
		}
	}
	slots, err := q.StashSlotsOf(ctx, from)
	if err != nil {
		return err
	}
	for _, sl := range slots {
		g.Slots = append(g.Slots, slotRow{sl.Key, sl.Profile})
		if err := s.fill(ctx, q, sl.Key, sl.Profile, into); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) fill(ctx context.Context, q *db.Queries, key string, profile int64, entry string) error {
	_, err := q.StashSlotLink(ctx, db.StashSlotLinkParams{EntryID: sql.NullString{String: entry, Valid: true}, UpdatedAt: s.now().Unix(), Key: key, Profile: profile})
	return err
}

// TakeOut splits a joined login off again with what it brought, as far as the other one still has it unchanged. The two are
// not joined or suggested again.
func (s *Service) TakeOut(ctx context.Context, into, part string, by StashActor) (StashEntry, error) {
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		r, sec, err := s.loginIn(ctx, q, into)
		if err != nil {
			return err
		}
		p, err := s.any(ctx, q, part)
		if err != nil {
			return err
		}
		if p.JoinedInto != into {
			return ErrNotFound
		}
		had, err := s.openSecret(p.ID, p.Sealed)
		if err != nil {
			return err
		}
		var g gave
		if json.Unmarshal([]byte(p.Gave), &g) != nil {
			return ErrInvalid
		}
		if g.Named != "" && r.Name == g.Named {
			r.Name = g.Was
		}
		if g.Password && sec.Value == had.Value && r.Ref == p.Ref {
			sec.Value, r.Ref = "", ""
		}
		if g.Code && sec.Seed == had.Seed && sec.SeedRef == had.SeedRef {
			sec.Seed, sec.SeedRef = "", ""
		}
		if g.Username && r.Username == p.Username {
			r.Username = ""
		}
		if g.Email && r.Email == p.Email {
			r.Email = ""
		}
		if g.Note {
			r.Note = strings.TrimSpace(strings.Replace(r.Note, p.Note, "", 1))
		}
		sec.Fields = slices.DeleteFunc(sec.Fields, func(f StashField) bool { return slices.Contains(g.Fields, f.Label) && slices.Contains(had.Fields, f) })
		apps := without(listOf(r.Apps), g.Apps)
		r.Sites, r.Apps, r.Unplaced = jsonOf(without(listOf(r.Sites), g.Sites)), jsonOf(apps), b2i(len(apps) == 0 && (r.Unplaced == 1 || !g.Everywhere))
		if err := s.store(ctx, q, r, sec, by, "Taken apart from "+p.Name); err != nil {
			return err
		}
		return s.giveBack(ctx, q, r, p, g, by)
	})
	if err != nil {
		return StashEntry{}, err
	}
	s.notifyPasskey()
	return s.Get(ctx, part)
}

func (s *Service) giveBack(ctx context.Context, q *db.Queries, r, p db.StashEntry, g gave, by StashActor) error {
	if err := s.movePasskeys(ctx, q, r.ID, p.ID, g.Passkeys); err != nil {
		return err
	}
	for _, t := range g.Certs {
		if err := q.StashDropCert(ctx, db.StashDropCertParams{EntryID: r.ID, Target: t}); err != nil {
			return err
		}
	}
	for _, x := range g.Pins {
		if err := q.StashDropPin(ctx, db.StashDropPinParams{EntryID: r.ID, Package: x}); err != nil {
			return err
		}
	}
	now, err := q.StashSlotsOf(ctx, r.ID)
	if err != nil {
		return err
	}
	for _, sl := range now {
		if slices.Contains(g.Slots, slotRow{sl.Key, sl.Profile}) {
			if err := s.fill(ctx, q, sl.Key, sl.Profile, p.ID); err != nil {
				return err
			}
		}
	}
	if err := errors.Join(
		q.StashSetJoined(ctx, db.StashSetJoinedParams{ID: p.ID}),
		q.StashSetAccess(ctx, db.StashSetAccessParams{Access: stricter(p.Access, r.Access), ID: p.ID}),
		s.apart(ctx, q, r.ID, p.ID),
	); err != nil {
		return err
	}
	return s.touch(ctx, q, p.ID, by, "Taken apart from "+r.Name)
}

func pairOf(a, b string) [2]string { return [2]string{min(a, b), max(a, b)} }

func (s *Service) apart(ctx context.Context, q *db.Queries, a, b string) error {
	p := pairOf(a, b)
	return q.StashSetApart(ctx, db.StashSetApartParams{A: p[0], B: p[1]})
}

// Apart notes that two logins are not one account, so that they are not suggested again.
func (s *Service) Apart(ctx context.Context, a, b string) error {
	if a == b {
		return ErrInvalid
	}
	return s.st.Tx(ctx, func(q *db.Queries) error {
		for _, id := range []string{a, b} {
			if _, _, err := s.loginIn(ctx, q, id); err != nil {
				return err
			}
		}
		return s.apart(ctx, q, a, b)
	})
}

// codeAt is the entry whose code a slug stands for. A login that brought its code to another keeps its slug, so a skill
// that may use the code goes on; one that had no code gets none by a join.
func (s *Service) codeAt(ctx context.Context, slug string) (db.StashEntry, error) {
	r, err := s.st.Q.StashBySlug(ctx, slug)
	for range maxChain {
		if errors.Is(err, sql.ErrNoRows) || err == nil && (r.Own == 1 || r.DeletedAt != 0) {
			return db.StashEntry{}, ErrNotFound
		}
		if err != nil || r.JoinedInto == "" {
			return r, err
		}
		var g gave
		if json.Unmarshal([]byte(r.Gave), &g) != nil || !g.Code {
			return db.StashEntry{}, ErrNotFound
		}
		r, err = s.st.Q.StashGet(ctx, r.JoinedInto)
	}
	return db.StashEntry{}, ErrNotFound
}

func hostOf(site string) string {
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(strings.TrimSpace(site))
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
}

type loginView struct {
	db.StashEntry
	hosts, apps, rps []string
}

func (s *Service) loginViews(ctx context.Context, q *db.Queries) ([]loginView, map[[2]string]bool, error) {
	rows, err := q.StashLogins(ctx)
	if err != nil {
		return nil, nil, err
	}
	marks, err := q.StashApart(ctx)
	if err != nil {
		return nil, nil, err
	}
	apart := map[[2]string]bool{}
	for _, m := range marks {
		apart[[2]string{m.A, m.B}] = true
	}
	out := make([]loginView, 0, len(rows))
	for _, r := range rows {
		v := loginView{StashEntry: r, apps: listOf(r.Apps)}
		for _, x := range listOf(r.Sites) {
			if h := hostOf(x); h != "" {
				v.hosts = append(v.hosts, h)
			}
		}
		if r.Passkeys > 0 {
			keys, err := q.StashPasskeysOf(ctx, r.ID)
			if err != nil {
				return nil, nil, err
			}
			for _, k := range keys {
				v.rps = append(v.rps, strings.ToLower(k.RpID))
			}
		}
		out = append(out, v)
	}
	return out, apart, nil
}

// under says whether a site is the relying party's own or below it.
func under(host, rp string) bool {
	if _, err := publicsuffix.EffectiveTLDPlusOne(rp); err != nil && host != rp {
		return false
	}
	return host == rp || strings.HasSuffix(host, "."+rp)
}

func sureFor(base, part loginView) bool {
	if base.HasPassword != 1 || part.HasPassword == 1 || part.HasCode != 1 && part.Passkeys == 0 || base.Access != part.Access || base.NoClients != part.NoClients || !slices.Equal(boundTo(base.StashEntry).profiles(), boundTo(part.StashEntry).profiles()) ||
		part.Username == "" || !strings.EqualFold(base.Username, part.Username) || base.ByKind == byClient || part.ByKind == byClient {
		return false
	}
	if part.HasCode == 1 && (base.HasCode == 1 || !slices.ContainsFunc(part.hosts, func(h string) bool { return slices.Contains(base.hosts, h) })) {
		return false
	}
	return !slices.ContainsFunc(part.rps, func(rp string) bool {
		return !slices.ContainsFunc(base.hosts, func(h string) bool { return under(h, rp) })
	})
}

type joinPair struct{ into, from string }

// certain are the joins nobody needs to be asked about: a login without a password of the same user name and site, with
// exactly one login it can belong to.
func certain(all []loginView, apart map[[2]string]bool) []joinPair {
	byName := map[string][]loginView{}
	for _, v := range all {
		if v.Username != "" {
			n := strings.ToLower(v.Username)
			byName[n] = append(byName[n], v)
		}
	}
	var out []joinPair
	codes := map[string]int{}
	for _, part := range all {
		var bases []loginView
		for _, b := range byName[strings.ToLower(part.Username)] {
			if b.ID != part.ID && !apart[pairOf(b.ID, part.ID)] && sureFor(b, part) {
				bases = append(bases, b)
			}
		}
		if len(bases) == 1 {
			out = append(out, joinPair{bases[0].ID, part.ID})
			codes[bases[0].ID] += int(part.HasCode)
		}
	}
	coded := map[string]bool{}
	for _, v := range all {
		coded[v.ID] = v.HasCode == 1
	}
	return slices.DeleteFunc(out, func(p joinPair) bool { return coded[p.from] && codes[p.into] > 1 })
}

// Tidy joins, once in the life of a database, what is certainly one account. It calls backup first and joins nothing when
// that fails.
func (s *Service) Tidy(ctx context.Context, backup func(context.Context) error) (joined int, err error) {
	if n, err := s.st.Q.StashTidied(ctx); err != nil || n > 0 {
		return 0, err
	}
	if _, err := s.keys.Load(); err != nil {
		return 0, err
	}
	all, apart, err := s.loginViews(ctx, s.st.Q)
	if err != nil {
		return 0, err
	}
	if len(certain(all, apart)) > 0 {
		if err := backup(ctx); err != nil {
			return 0, err
		}
	}
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		joined = 0
		all, apart, err := s.loginViews(ctx, q)
		if err != nil {
			return err
		}
		for _, p := range certain(all, apart) {
			switch err := s.join(ctx, q, p.into, p.from, false, "", StashActor{Kind: byOwner}); {
			case errors.Is(err, ErrDiffers), errors.Is(err, ErrFull), errors.Is(err, ErrKey):
			case err != nil:
				return err
			default:
				joined++
			}
		}
		return q.StashSetTidied(ctx, db.StashSetTidiedParams{At: s.now().Unix(), Joined: int64(joined)})
	})
	return joined, err
}

// Alike lists logins that look like one account, for the owner to decide.
func (s *Service) Alike(ctx context.Context) ([]StashAlike, error) {
	all, apart, err := s.loginViews(ctx, s.st.Q)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(all, func(a, b loginView) int {
		return cmp.Or(cmp.Compare(b.HasPassword, a.HasPassword), cmp.Compare(b.UpdatedAt, a.UpdatedAt), cmp.Compare(a.ID, b.ID))
	})
	type bucket struct {
		place string
		names map[string][]loginView
	}
	places := map[string]*bucket{}
	var order []*bucket
	for _, v := range all {
		at := map[string]bool{}
		for _, h := range slices.Concat(v.hosts, v.rps) {
			at[cmp.Or(msgscan.Site(h), h)] = true
		}
		for _, a := range v.apps {
			at[a] = true
		}
		for place := range at {
			b := places[place]
			if b == nil {
				b = &bucket{place: place, names: map[string][]loginView{}}
				places[place], order = b, append(order, b)
			}
			n := strings.ToLower(v.Username)
			b.names[n] = append(b.names[n], v)
		}
	}
	slices.SortFunc(order, func(a, b *bucket) int { return strings.Compare(a.place, b.place) })
	out, seen := []StashAlike{}, map[[2]string]bool{}
	for _, b := range order {
		unnamed := b.names[""]
		if len(unnamed) > 0 && len(b.names) == 2 {
			for n := range b.names {
				if n != "" {
					b.names[n], b.names[""] = append(b.names[n], unnamed...), nil
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(b.names)) {
			l := b.names[name]
			slices.SortStableFunc(l, func(a, b loginView) int { return cmp.Compare(b.HasPassword, a.HasPassword) })
			for i := 1; i < len(l); i++ {
				into, from := l[0], l[i]
				k := pairOf(into.ID, from.ID)
				if seen[k] || apart[k] {
					continue
				}
				if len(out) == maxAlike {
					return out, nil
				}
				seen[k] = true
				pair, err := s.alikeOf(ctx, into.StashEntry, from.StashEntry)
				if err != nil {
					return nil, err
				}
				pair.Place = b.place
				out = append(out, pair)
			}
		}
	}
	return out, nil
}

func (s *Service) alikeOf(ctx context.Context, a, b db.StashEntry) (StashAlike, error) {
	into, err := s.sideOf(ctx, a)
	if err != nil {
		return StashAlike{}, err
	}
	from, err := s.sideOf(ctx, b)
	if err != nil {
		return StashAlike{}, err
	}
	out := StashAlike{Into: into, From: from, Differs: s.differs(a, b)}
	if full, ok := errors.AsType[*JoinError](fits(a, b)); ok {
		out.Cannot = full.Reason
	}
	return out, nil
}

func (s *Service) sideOf(ctx context.Context, r db.StashEntry) (StashSide, error) {
	use, err := s.lastUse(ctx, r.ID)
	return StashSide{StashSummary: summaryOf(rowOf(r)), Sites: listOf(r.Sites), Apps: listOf(r.Apps), LastUse: use}, err
}

// differs takes what cannot be opened for different.
func (s *Service) differs(a, b db.StashEntry) []string {
	x, err := s.openSecret(a.ID, a.Sealed)
	y, err2 := s.openSecret(b.ID, b.Sealed)
	if err != nil || err2 != nil {
		return []string{PartPassword}
	}
	return differ(a, b, x, y)
}
