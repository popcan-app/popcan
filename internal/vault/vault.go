package vault

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/totp"
	"github.com/popcan-app/popcan/internal/vault/csvimport"
)

var (
	ErrNotFound   = errors.New("stash: not found")
	ErrInvalid    = errors.New("stash: invalid")
	ErrSlugTaken  = errors.New("stash: slug taken")
	ErrFull       = errors.New("stash: too many entries")
	ErrUnresolved = errors.New("stash: reference cannot be resolved")
	// ErrOwner refuses anyone else what only the owner may do to an entry.
	ErrOwner = errors.New("stash: only the owner can do this")
	// ErrStale refuses a change that was made to an earlier version of the entry.
	ErrStale = errors.New("stash: the entry was changed in the meantime")
)

type Kind string

const (
	KindLogin   Kind = "login"
	KindKey     Kind = "key"
	KindNote    Kind = "note"
	KindPersona Kind = "persona"
	KindCard    Kind = "card"
)

var Kinds = []Kind{KindLogin, KindKey, KindNote, KindPersona, KindCard}

const (
	maxEntries  = 10_000
	maxValue    = 16 << 10
	maxFields   = 32
	maxBindings = 32
	keepHistory = 100
	maxRefFile  = 64 << 10
)

var (
	slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	envRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
)

type StashField struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

type StashCard struct {
	Brand   string `json:"brand"`
	Last    string `json:"last"`
	Holder  string `json:"holder"`
	Expires string `json:"expires"`
	Billing string `json:"billing,omitempty"`
}

type StashMeta struct {
	Card   *StashCard   `json:"card,omitempty"`
	Fields []StashField `json:"fields,omitempty"`
}

type secret struct {
	Value string `json:"value"`
	// Seed makes the codes of a login; SeedRef is a reference to it instead.
	Seed    string        `json:"seed,omitempty"`
	SeedRef string        `json:"seedRef,omitempty"`
	CVC     string        `json:"cvc,omitempty"`
	Fields  []StashField  `json:"fields,omitempty"`
	Persona *StashPersona `json:"persona,omitempty"`
	// Set names who set each part, but for the owner.
	Set map[string]string `json:"set,omitempty"`
}

type StashActor struct {
	Kind string `json:"kind" enum:"you,agent,skill,task,mcp"`
	Name string `json:"name,omitempty"`
}

type StashSummary struct {
	ID        string     `json:"id"`
	Kind      Kind       `json:"kind" enum:"login,key,note,persona,card"`
	Name      string     `json:"name"`
	Slug      string     `json:"slug"`
	Username  string     `json:"username,omitempty"`
	Email     string     `json:"email,omitempty"`
	Access    Access     `json:"access" enum:"me,ask,all" doc:"Who may use it: only the owner, others after asking the owner every time, or agents and skills too"`
	Password  bool       `json:"password" doc:"A login that has a password"`
	Code      bool       `json:"code" doc:"A login that makes one-time codes"`
	Passkeys  int        `json:"passkeys" doc:"How many passkeys the login has"`
	IsRef     bool       `json:"isRef"`
	Unplaced  bool       `json:"unplaced,omitempty" doc:"It lost its last app or profile: nothing uses it until the owner chooses an app for it again"`
	By        StashActor `json:"by"`
	UpdatedAt int64      `json:"updatedAt"`
}

type StashChange struct {
	ID         int64      `json:"id"`
	At         int64      `json:"at"`
	StashActor StashActor `json:"actor"`
	Change     string     `json:"change" enum:"create,import,value,edit,read,give,reveal" doc:"give is a login that went to the phone and is not known to be filled in"`
	Summary    string     `json:"summary"`
	Used       []string   `json:"used,omitempty" enum:"login,password,code,passkey,value,field,persona" doc:"What of it was used, for a read"`
	App        string     `json:"app,omitempty" doc:"The app it went to"`
	Site       string     `json:"site,omitempty" doc:"The site it went to"`
}

type StashEntry struct {
	StashSummary
	Version  int64          `json:"version" doc:"Goes up with every change; a change names the version it was made to"`
	Note     string         `json:"note"`
	Ref      string         `json:"ref,omitempty"`
	CodeRef  string         `json:"codeRef,omitempty"`
	Keys     []StashPasskey `json:"keys" doc:"The passkeys of a login, oldest first"`
	Parts    []StashPart    `json:"parts,omitempty" doc:"Logins joined into this one, which can be taken out again"`
	Meta     StashMeta      `json:"meta"`
	Sites    []string       `json:"sites"`
	Apps     []string       `json:"apps"`
	History  []StashChange  `json:"history" doc:"All that is kept, the newest first: the last 100"`
	LastUse  *StashUse      `json:"lastUse,omitempty" doc:"Missing while nobody has used it"`
	Skills   []string       `json:"skills" doc:"The skills that use it: they have a slot it fills or may use its code"`
	Services []StashService `json:"services" doc:"The owner's services made of those skills; empty for a token"`
	Alias    *StashAlias    `json:"alias,omitempty" doc:"Its email or login name is an alias Popcan made; for the owner only"`
	Changes  int            `json:"changes"`
	Snippet  string         `json:"snippet,omitempty" doc:"The line for skills, only for a login with one-time codes"`
	Created  int64          `json:"createdAt"`
	HasValue bool           `json:"hasValue"`
	Persona  *StashPersona  `json:"persona,omitempty" doc:"Sensitive values are blank"`
}

type StashSecret struct {
	Value    string        `json:"value"`
	Seed     string        `json:"seed,omitempty" doc:"What the one-time codes of a login are made from"`
	CVC      string        `json:"cvc,omitempty"`
	Fields   []StashField  `json:"fields,omitempty"`
	Persona  *StashPersona `json:"persona,omitempty"`
	Ref      string        `json:"ref,omitempty"`
	Resolved bool          `json:"resolved"`
}

type StashInput struct {
	Kind     Kind          `json:"kind" enum:"login,key,note,persona,card"`
	Name     string        `json:"name" maxLength:"200"`
	Slug     string        `json:"slug,omitempty" maxLength:"64"`
	Username string        `json:"username,omitempty" maxLength:"300"`
	Email    string        `json:"email,omitempty" maxLength:"300"`
	Access   Access        `json:"access,omitempty" enum:"me,ask,all" doc:"Who may use it; ask for a new entry and unchanged for a stored one when left out"`
	Value    *string       `json:"value,omitempty" maxLength:"16384"`
	Seed     *string       `json:"seed,omitempty" maxLength:"2048" doc:"For the one-time codes of a login: the key or otpauth address a site shows; empty takes it off"`
	CVC      *string       `json:"cvc,omitempty" maxLength:"8"`
	Fields   []StashField  `json:"fields,omitempty" maxItems:"32"`
	Persona  *StashPersona `json:"persona,omitempty"`
	Note     string        `json:"note,omitempty" maxLength:"2000"`
	Meta     *StashMeta    `json:"meta,omitempty"`
	Sites    []string      `json:"sites,omitempty" maxItems:"32"`
	Apps     []string      `json:"apps,omitempty" maxItems:"32" doc:"A package is that app in every Android profile, com.example.shop@10 only in the profile 10 and com.example.shop@0 only in the main one"`

	// Literal keeps a value that looks like a reference as it is.
	Literal bool `json:"-"`
	// Own is an entry of a part of Popcan, which stays out of the owner's list.
	Own bool `json:"-"`
	// NoClients keeps connected clients asking although agents and skills need not: nobody said yes to a client.
	NoClients bool `json:"-"`
	// Imported is an entry that came from a file.
	Imported bool `json:"-"`
	// Version is the one a change was made to; 0 is whichever is stored.
	Version int64 `json:"-"`
}

type StashEdit struct {
	StashInput
	Version int64 `json:"version" minimum:"1" doc:"The version of the entry this change was made to; 412 when it is no longer the stored one"`
}

func (in StashInput) isRef() bool { return in.Value != nil && !in.Literal && IsRef(*in.Value) }

// setSeed puts what makes the codes of a login into its secret.
func (in StashInput) setSeed(sec *secret, by StashActor) error {
	if in.Seed == nil {
		return nil
	}
	sec.Seed, sec.SeedRef = "", ""
	switch {
	case *in.Seed == "":
	case !in.Literal && IsRef(*in.Seed):
		if by.Kind != byOwner {
			return ErrOwner
		}
		if !validRef(*in.Seed) {
			return ErrInvalid
		}
		sec.SeedRef = *in.Seed
	default:
		if _, err := totp.ParseSecret(*in.Seed); err != nil {
			return ErrInvalid
		}
		sec.Seed = *in.Seed
	}
	return nil
}

const byOwner, byClient = "you", "mcp"

func (a StashActor) made(r db.StashEntry) bool { return a.Kind == r.ByKind && a.Name == r.ByName }

type Env func(string) string

type Service struct {
	st        *store.Store
	keys      *Keyring
	now       func() time.Time
	env       Env
	onPasskey func()
}

func New(st *store.Store, keys *Keyring, now func() time.Time, env Env) *Service {
	return &Service{st: st, keys: keys, now: now, env: env}
}

// OnPasskeyChange registers a callback fired when a passkey is removed or its login gets other apps, so the device's
// offered set can be synced again. It never carries a value.
func (s *Service) OnPasskeyChange(f func()) { s.onPasskey = f }

func (s *Service) notifyPasskey() {
	if s.onPasskey != nil {
		s.onPasskey()
	}
}

func KeyPath(dataDir string) string { return filepath.Join(dataDir, "stash.key") }

func validKind(k Kind) bool { return slices.Contains(Kinds, k) }

func Slugify(s string) string {
	var b strings.Builder
	dash := false
loop:
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 56 {
			break loop
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "entry"
	}
	return out
}

func IsRef(v string) bool {
	return strings.HasPrefix(v, "env:") || strings.HasPrefix(v, "file:")
}

func validRef(v string) bool {
	if name, ok := strings.CutPrefix(v, "env:"); ok {
		return envRe.MatchString(name)
	}
	if p, ok := strings.CutPrefix(v, "file:"); ok {
		return filepath.IsAbs(p) && !strings.ContainsRune(p, 0) && len(p) < 1024
	}
	return false
}

func (s *Service) resolve(ref string) (string, error) {
	if name, ok := strings.CutPrefix(ref, "env:"); ok {
		v := s.env(name)
		if v == "" {
			return "", ErrUnresolved
		}
		return v, nil
	}
	if p, ok := strings.CutPrefix(ref, "file:"); ok {
		f, err := s.openRef(filepath.Clean(p))
		if err != nil {
			return "", ErrUnresolved
		}
		defer f.Close()
		b := make([]byte, maxRefFile+1)
		n, _ := f.Read(b)
		if n == 0 || n > maxRefFile {
			return "", ErrUnresolved
		}
		return strings.TrimRight(string(b[:n]), "\r\n"), nil
	}
	return "", ErrUnresolved
}

// openRef opens a referenced file unless it is, after every link, inside the folder that holds the Stash key.
func (s *Service) openRef(path string) (*os.File, error) {
	data, err := os.Stat(filepath.Dir(s.keys.path))
	if err != nil {
		return nil, err
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(target)
	if err != nil {
		return nil, err
	}
	if !outside(f, target, data) {
		_ = f.Close()
		return nil, ErrUnresolved
	}
	return f, nil
}

func outside(f *os.File, path string, folder os.FileInfo) bool {
	got, err := f.Stat()
	if err != nil {
		return false
	}
	at, err := os.Lstat(path)
	if err != nil || !os.SameFile(got, at) {
		return false
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		at, err := os.Stat(dir)
		if err != nil || os.SameFile(at, folder) {
			return false
		}
		if dir == filepath.Dir(dir) {
			return true
		}
	}
}

func cleanList(in []string, n int) []string {
	out := textcap.List(in, n, 200)
	slices.Sort(out)
	return slices.Compact(out)
}

func cleanApps(in []string) ([]string, error) {
	out := make([]string, 0, min(len(in), maxBindings))
	for _, raw := range in {
		if len(out) == maxBindings {
			break
		}
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		pkg, user, main, ok := loginApp(s)
		if !ok {
			return nil, ErrInvalid
		}
		s = deviceapi.FormatAppTarget(pkg, user)
		if main {
			s += mainOnly
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// mainOnly ends an app of a login that is for the main profile alone. Without a profile the login is for the app in every one.
const mainOnly = "@0"

func loginApp(s string) (pkg string, user int, main, ok bool) {
	s, main = strings.CutSuffix(s, mainOnly)
	pkg, user, ok = deviceapi.ParseAppTarget(s)
	return pkg, user, main, ok && (!main || user == 0)
}

func cleanFields(in []StashField) []StashField {
	out := make([]StashField, 0, min(len(in), maxFields))
	for _, f := range in {
		if len(out) == maxFields {
			break
		}
		l := textcap.Line(f.Label, 80)
		if l == "" {
			continue
		}
		out = append(out, StashField{Label: l, Value: textcap.Clean(f.Value, 2000), Secret: f.Secret})
	}
	return out
}

// snippet is the line by which a skill gets what it may have of an entry: the code of a login and nothing else.
func snippet(slug string, code bool) string {
	if !code {
		return ""
	}
	return `const { code } = await codes.totp("` + slug + `")`
}

func (s *Service) uniqueSlug(ctx context.Context, q *db.Queries, base, self string) (string, error) {
	for i := range 1000 {
		cand := base
		if i > 0 {
			cand = base + "-" + strconv.Itoa(i+1)
		}
		e, err := q.StashBySlug(ctx, cand)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && e.ID == self) {
			return cand, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", ErrSlugTaken
}

func (s *Service) Create(ctx context.Context, in StashInput, by StashActor) (StashEntry, error) {
	var id string
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		var err error
		id, err = s.create(ctx, q, in, by)
		return err
	})
	if err != nil {
		return StashEntry{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) create(ctx context.Context, q *db.Queries, in StashInput, by StashActor) (string, error) {
	if !validKind(in.Kind) {
		return "", ErrInvalid
	}
	name := textcap.Line(in.Name, 200)
	if name == "" {
		return "", ErrInvalid
	}
	if n, err := q.StashCount(ctx); err != nil {
		return "", err
	} else if n >= maxEntries {
		return "", ErrFull
	}
	slug := in.Slug
	if slug == "" {
		var err error
		if slug, err = s.uniqueSlug(ctx, q, Slugify(name), ""); err != nil {
			return "", err
		}
	} else if !slugRe.MatchString(slug) {
		return "", ErrInvalid
	} else if _, err := q.StashBySlug(ctx, slug); err == nil {
		return "", ErrSlugTaken
	}
	sec := secret{Fields: cleanFields(in.Fields)}
	if in.Kind == KindPersona {
		if in.Persona == nil || len(sec.Fields) > 0 {
			return "", ErrInvalid
		}
		p := cleanPersona(*in.Persona)
		sec.Persona = &p
	}
	ref := ""
	if in.Value != nil {
		if in.isRef() {
			if by.Kind != byOwner {
				return "", ErrOwner
			}
			if !validRef(*in.Value) {
				return "", ErrInvalid
			}
			ref = *in.Value
		} else {
			sec.Value = *in.Value
		}
	}
	if in.CVC != nil {
		sec.CVC = textcap.Line(*in.CVC, 8)
	}
	if in.Kind == KindLogin {
		if err := in.setSeed(&sec, by); err != nil {
			return "", err
		}
	}
	if err := s.checkValue(in.Kind, sec.Value, ref); err != nil {
		return "", err
	}
	access := cmp.Or(in.Access, AccessAsk)
	if !access.valid() {
		return "", ErrInvalid
	}
	if in.Own {
		access = AccessMe
	}
	if in.Kind == KindCard && ref == "" && sec.Value != "" {
		sec.Value, _ = cardDigits(sec.Value)
	}
	sec.sign(secret{}, "", ref, string(in.Kind), by)
	id := ids.New("stash_")
	sealed, err := s.sealSecret(id, sec)
	if err != nil {
		return "", err
	}
	apps, err := cleanApps(in.Apps)
	if err != nil {
		return "", err
	}
	meta := cardFromNumber(normalizeMeta(in.Meta, in.Kind), sec.Value)
	now := s.now().Unix()
	if err := q.StashInsert(ctx, db.StashInsertParams{
		ID: id, Kind: string(in.Kind), Name: name, Slug: slug, Username: textcap.Line(in.Username, 300), Email: textcap.Line(in.Email, 300),
		Note: textcap.Clean(in.Note, 2000), Sealed: sealed, Ref: ref, Meta: jsonOf(meta), Access: string(access), Own: b2i(in.Own), NoClients: b2i(in.NoClients),
		HasPassword: b2i(in.Kind == KindLogin && sec.hasValue(ref)), HasCode: b2i(sec.hasSeed()),
		Sites: jsonOf(cleanList(in.Sites, maxBindings)), Apps: jsonOf(apps),
		Devices: "[]", ByKind: by.Kind, ByName: by.Name, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return "", err
	}
	if in.Imported {
		return id, s.history(ctx, q, id, by, "import", "Imported")
	}
	return id, s.history(ctx, q, id, by, "create", "Created")
}

func (s *Service) checkValue(kind Kind, value, ref string) error {
	if len(value) > maxValue || strings.ContainsRune(value, 0) {
		return ErrInvalid
	}
	if kind == KindCard && ref == "" && value != "" {
		if _, ok := cardDigits(value); !ok {
			return ErrInvalid
		}
	}
	return nil
}

func normalizeMeta(m *StashMeta, kind Kind) StashMeta {
	out := StashMeta{}
	if m != nil {
		out = *m
	}
	if kind == KindCard {
		c := StashCard{}
		if out.Card != nil {
			c = *out.Card
		}
		c.Brand, c.Holder, c.Expires = textcap.Line(c.Brand, 40), textcap.Line(c.Holder, 120), textcap.Line(c.Expires, 7)
		c.Last, c.Billing = textcap.Line(c.Last, 4), textcap.Line(c.Billing, 64)
		out.Card = &c
	} else {
		out.Card = nil
	}
	out.Fields = nil
	return out
}

func (s *Service) sealSecret(id string, sec secret) ([]byte, error) {
	key, err := s.keys.Load()
	if err != nil {
		return nil, err
	}
	return seal(key, id, []byte(jsonOf(sec)))
}

func (s *Service) openSecret(id string, sealed []byte) (secret, error) {
	key, err := s.keys.Load()
	if err != nil {
		return secret{}, err
	}
	b, err := open(key, id, sealed)
	if err != nil {
		return secret{}, err
	}
	var sec secret
	if json.Unmarshal(b, &sec) != nil {
		return secret{}, ErrKey
	}
	return sec, nil
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (s *Service) history(ctx context.Context, q *db.Queries, id string, by StashActor, change, summary string) error {
	return s.noted(ctx, q, id, by, mark{change: change, summary: summary})
}

func summaryOf(r db.StashListRow) StashSummary {
	return StashSummary{
		ID: r.ID, Kind: Kind(r.Kind), Name: r.Name, Slug: r.Slug, Username: r.Username, Email: r.Email, Access: Access(r.Access),
		Password: r.HasPassword == 1, Code: r.HasCode == 1, Passkeys: int(r.Passkeys), IsRef: r.Ref != "", Unplaced: r.Unplaced == 1,
		By: StashActor{Kind: r.ByKind, Name: r.ByName}, UpdatedAt: r.UpdatedAt,
	}
}

type StashListResult struct {
	Items  []StashSummary `json:"items"`
	Next   string         `json:"next,omitempty"`
	Counts map[string]int `json:"counts" doc:"How many there are of each kind, and of logins with a password, a code or a passkey"`
	Total  int            `json:"total"`
}

func encodeCursor(name, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.ToLower(name))) + "." + id
}

func decodeCursor(c string) (string, string, bool) {
	if c == "" {
		return "", "", true
	}
	if len(c) > 512 {
		return "", "", false
	}
	n, id, ok := strings.Cut(c, ".")
	b, err := base64.RawURLEncoding.DecodeString(n)
	if !ok || err != nil || id == "" {
		return "", "", false
	}
	return string(b), id, true
}

func (s *Service) List(ctx context.Context, kind, holds, q, app, cursor string, limit int) (StashListResult, error) {
	if kind != "" && !validKind(Kind(kind)) {
		return StashListResult{}, ErrInvalid
	}
	if holds != "" && !slices.Contains([]string{PartPassword, PartCode, partPasskey}, holds) {
		return StashListResult{}, ErrInvalid
	}
	afterName, afterID, ok := decodeCursor(cursor)
	if !ok {
		return StashListResult{}, ErrInvalid
	}
	lim := page.Limit(limit)
	rows, err := s.st.Q.StashList(ctx, db.StashListParams{Kind: kind, Holds: holds, Q: textcap.Line(q, 100), App: textcap.Line(app, 255), AfterName: afterName, AfterID: afterID, Lim: int64(lim) + 1})
	if err != nil {
		return StashListResult{}, err
	}
	res := StashListResult{Items: make([]StashSummary, 0, len(rows)), Counts: map[string]int{}}
	if len(rows) > lim {
		rows = rows[:lim]
		res.Next = encodeCursor(rows[lim-1].Name, rows[lim-1].ID)
	}
	for _, r := range rows {
		res.Items = append(res.Items, summaryOf(r))
	}
	counts, err := s.st.Q.StashKindCounts(ctx)
	if err != nil {
		return StashListResult{}, err
	}
	for _, c := range counts {
		res.Counts[c.Kind] = int(c.N)
		res.Total += int(c.N)
	}
	held, err := s.st.Q.StashHeldCounts(ctx)
	if err != nil {
		return StashListResult{}, err
	}
	res.Counts[PartPassword], res.Counts[PartCode], res.Counts[partPasskey] = int(held.Passwords), int(held.Codes), int(held.Keyed)
	return res, nil
}

// get reads an entry that is neither deleted nor joined into another.
func (s *Service) get(ctx context.Context, id string) (db.StashEntry, error) {
	return s.getIn(ctx, s.st.Q, id)
}

func (s *Service) getIn(ctx context.Context, q *db.Queries, id string) (db.StashEntry, error) {
	r, err := s.any(ctx, q, id)
	if err == nil && !live(r) {
		return db.StashEntry{}, ErrNotFound
	}
	return r, err
}

func (s *Service) Get(ctx context.Context, id string) (StashEntry, error) {
	r, err := s.get(ctx, id)
	if err != nil {
		return StashEntry{}, err
	}
	e := StashEntry{
		StashSummary: summaryOf(rowOf(r)),
		Version:      r.Version,
		Note:         r.Note, Ref: r.Ref, Sites: []string{}, Apps: []string{}, Created: r.CreatedAt,
		Snippet: snippet(r.Slug, r.HasCode == 1), History: []StashChange{},
	}
	if e.Keys, err = s.passkeysOf(ctx, r.ID); err != nil {
		return StashEntry{}, err
	}
	parts, err := s.st.Q.StashParts(ctx, r.ID)
	if err != nil {
		return StashEntry{}, err
	}
	for _, p := range parts {
		var g gave
		_ = json.Unmarshal([]byte(p.Gave), &g)
		e.Parts = append(e.Parts, StashPart{ID: p.ID, Name: p.Name, Username: p.Username, JoinedAt: g.At, Access: Access(p.Access), Stricter: g.Stricter})
	}
	_ = json.Unmarshal([]byte(r.Meta), &e.Meta)
	_ = json.Unmarshal([]byte(r.Sites), &e.Sites)
	_ = json.Unmarshal([]byte(r.Apps), &e.Apps)
	if sec, err := s.openSecret(r.ID, r.Sealed); err == nil {
		e.HasValue = sec.hasValue(r.Ref) || sec.hasSeed()
		e.CodeRef = sec.SeedRef
		for _, f := range sec.Fields {
			if f.Secret {
				f.Value = ""
			}
			e.Meta.Fields = append(e.Meta.Fields, f)
		}
		if sec.Persona != nil {
			p := blankPersona(*sec.Persona)
			e.Persona = &p
		}
	}
	hist, err := s.st.Q.StashHistory(ctx, db.StashHistoryParams{EntryID: id, Limit: keepHistory})
	if err != nil {
		return StashEntry{}, err
	}
	for _, h := range hist {
		e.History = append(e.History, StashChange{ID: h.ID, At: h.At, StashActor: StashActor{Kind: h.ActorKind, Name: h.Actor}, Change: h.Change, Summary: h.Summary, Used: strings.Fields(h.Used), App: h.App, Site: h.Site})
	}
	n, _ := s.st.Q.StashHistoryCount(ctx, id)
	e.Changes = int(n)
	if e.LastUse, err = s.lastUse(ctx, id); err != nil {
		return StashEntry{}, err
	}
	if e.Skills, e.Services, err = s.users(ctx, r); err != nil {
		return StashEntry{}, err
	}
	e.Alias, err = s.aliasOf(ctx, r)
	return e, err
}

func (s *Service) Update(ctx context.Context, id string, in StashInput, by StashActor) (StashEntry, error) {
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		r, err := s.getIn(ctx, q, id)
		if err != nil {
			return err
		}
		if in.Version != 0 && in.Version != r.Version {
			return ErrStale
		}
		name := textcap.Line(in.Name, 200)
		if name == "" {
			return ErrInvalid
		}
		slug := r.Slug
		if in.Slug != "" && in.Slug != r.Slug {
			if !slugRe.MatchString(in.Slug) {
				return ErrInvalid
			}
			if _, err := q.StashBySlug(ctx, in.Slug); err == nil {
				return ErrSlugTaken
			}
			slug = in.Slug
		}
		sec, err := s.openSecret(r.ID, r.Sealed)
		if err != nil {
			return err
		}
		ref := r.Ref
		change, summary := "edit", "Edited"
		if in.Value != nil {
			change, summary = "value", "Value changed"
			if in.isRef() {
				if by.Kind != byOwner {
					return ErrOwner
				}
				if !validRef(*in.Value) {
					return ErrInvalid
				}
				ref, sec.Value = *in.Value, ""
			} else {
				ref, sec.Value = "", *in.Value
			}
		}
		if in.CVC != nil {
			sec.CVC = textcap.Line(*in.CVC, 8)
		}
		oldSeedRef := sec.SeedRef
		if r.Kind == string(KindLogin) && in.Seed != nil {
			if err := in.setSeed(&sec, by); err != nil {
				return err
			}
			change, summary = "value", "Value changed"
		}
		access := cmp.Or(in.Access, Access(r.Access))
		if !access.valid() {
			return ErrInvalid
		}
		if r.Kind == string(KindPersona) && len(in.Fields) > 0 {
			return ErrInvalid
		}
		if in.Fields != nil {
			merged := cleanFields(in.Fields)
			for i, f := range merged {
				if f.Secret && f.Value == "" {
					for _, old := range sec.Fields {
						if old.Label == f.Label {
							merged[i].Value = old.Value
						}
					}
				}
			}
			sec.Fields = merged
		}
		if r.Kind == string(KindPersona) && in.Persona != nil {
			p := mergePersona(cleanPersona(*in.Persona), sec.Persona)
			sec.Persona = &p
		}
		if err := s.checkValue(Kind(r.Kind), sec.Value, ref); err != nil {
			return err
		}
		if r.Kind == string(KindCard) && ref == "" && sec.Value != "" {
			sec.Value, _ = cardDigits(sec.Value)
		}
		if err := s.keep(ctx, q, r, &sec, ref, by); err != nil {
			return err
		}
		sealed, err := s.sealSecret(r.ID, sec)
		if err != nil {
			return err
		}
		meta := r.Meta
		if in.Meta != nil {
			meta = jsonOf(normalizeMeta(in.Meta, Kind(r.Kind)))
		}
		apps, err := cleanApps(in.Apps)
		if err != nil {
			return err
		}
		places := cleanList(in.Sites, maxBindings)
		sites, bound, unplaced := jsonOf(places), jsonOf(apps), b2i(boundTo(r).unplacedBy(apps, places))
		if by.Kind != byOwner && !by.made(r) && (slug != r.Slug || ref != r.Ref || sec.SeedRef != oldSeedRef || string(access) != r.Access || sites != r.Sites || bound != r.Apps || !sameRules(meta, r)) {
			return ErrOwner
		}
		if by.Kind != byOwner && unplaced < r.Unplaced {
			return ErrOwner
		}
		madeBy := StashActor{Kind: r.ByKind, Name: r.ByName}
		if by.Kind != byClient {
			madeBy = by
		}
		if r.Kind == string(KindCard) && in.Value != nil {
			var m StashMeta
			_ = json.Unmarshal([]byte(meta), &m)
			meta = jsonOf(cardFromNumber(m, sec.Value))
		}
		if err := q.StashUpdate(ctx, db.StashUpdateParams{
			Name: name, Slug: slug, Username: textcap.Line(in.Username, 300), Email: textcap.Line(in.Email, 300), Note: textcap.Clean(in.Note, 2000), Sealed: sealed, Ref: ref,
			Meta: meta, Access: string(access), HasPassword: b2i(r.Kind == string(KindLogin) && sec.hasValue(ref)), HasCode: b2i(sec.hasSeed()), Sites: sites, Apps: bound, Unplaced: unplaced,
			Devices: "[]", ByKind: madeBy.Kind, ByName: madeBy.Name, UpdatedAt: s.now().Unix(), ID: id,
		}); err != nil {
			return err
		}
		if string(access) != r.Access && by.Kind == byOwner {
			if err := q.StashAllowClients(ctx, id); err != nil {
				return err
			}
		}
		return s.history(ctx, q, id, by, change, summary)
	})
	if err != nil {
		return StashEntry{}, err
	}
	return s.passkeyChanged(ctx, id)
}

func (s *Service) passkeyChanged(ctx context.Context, id string) (StashEntry, error) {
	e, err := s.Get(ctx, id)
	if err == nil && e.Passkeys > 0 {
		s.notifyPasskey()
	}
	return e, err
}

func sameRules(meta string, r db.StashEntry) bool {
	var was, next StashMeta
	if json.Unmarshal([]byte(r.Meta), &was) != nil || json.Unmarshal([]byte(meta), &next) != nil {
		return false
	}
	return jsonOf(normalizeMeta(&was, Kind(r.Kind))) == jsonOf(normalizeMeta(&next, Kind(r.Kind)))
}

// DeleteBy deletes an entry for whoever asks: a client only what it made itself, and never a passkey.
func (s *Service) DeleteBy(ctx context.Context, id string, by StashActor) error {
	if by.Kind != byOwner {
		r, err := s.get(ctx, id)
		if err != nil {
			return err
		}
		if !by.made(r) || r.Passkeys > 0 {
			return ErrOwner
		}
	}
	return s.Delete(ctx, id, by)
}

func (s *Service) Reveal(ctx context.Context, id string, by StashActor) (StashSecret, error) {
	r, err := s.get(ctx, id)
	if err != nil {
		return StashSecret{}, err
	}
	sec, err := s.openSecret(r.ID, r.Sealed)
	if err != nil {
		return StashSecret{}, err
	}
	out := s.whole(sec, r.Ref)
	_ = s.noted(ctx, s.st.Q, id, by, mark{change: "reveal", summary: "Revealed in the panel", used: wholeOf(r)})
	return out, nil
}

// whole is a secret as the owner sees it, with its references followed.
func (s *Service) whole(sec secret, ref string) StashSecret {
	out := StashSecret{Value: sec.Value, Seed: sec.Seed, CVC: sec.CVC, Fields: sec.Fields, Persona: sec.Persona, Ref: ref, Resolved: true}
	if out.Fields == nil {
		out.Fields = []StashField{}
	}
	for _, x := range []struct {
		ref string
		to  *string
	}{{ref, &out.Value}, {sec.SeedRef, &out.Seed}} {
		if x.ref == "" {
			continue
		}
		v, err := s.resolve(x.ref)
		if err != nil {
			out.Resolved = false
			continue
		}
		*x.to = v
	}
	return out
}

type StashOTP struct {
	Code     string `json:"code"`
	IssuedAt int64  `json:"issuedAt"`
	Period   int    `json:"period"`
}

func (s *Service) OTP(ctx context.Context, id string) (StashOTP, error) {
	r, err := s.get(ctx, id)
	if err != nil {
		return StashOTP{}, err
	}
	return s.codeOf(r)
}

// codeOf makes the current code of a login and opens nothing else of it.
func (s *Service) codeOf(r db.StashEntry) (StashOTP, error) {
	if r.HasCode != 1 {
		return StashOTP{}, ErrInvalid
	}
	sec, err := s.openSecret(r.ID, r.Sealed)
	if err != nil {
		return StashOTP{}, err
	}
	seed := sec.Seed
	if sec.SeedRef != "" {
		if seed, err = s.resolve(sec.SeedRef); err != nil {
			return StashOTP{}, err
		}
	}
	b, err := totp.ParseSecret(seed)
	if err != nil {
		return StashOTP{}, ErrInvalid
	}
	code, issued := totp.Code(b, s.now())
	return StashOTP{Code: code, IssuedAt: issued.Unix(), Period: totp.Period}, nil
}

// codeIn is the login whose code a slug stands for, when it may be used in an Android profile.
func (s *Service) codeIn(ctx context.Context, slug string, profile int) (db.StashEntry, error) {
	r, err := s.codeAt(ctx, slug)
	if err == nil && !boundTo(r).in(profile) {
		return db.StashEntry{}, ErrClosed
	}
	return r, err
}

// CodeAccess is who may use the code a slug stands for in an Android profile, and the name of its login.
func (s *Service) CodeAccess(ctx context.Context, slug string, profile int) (access Access, name string, err error) {
	r, err := s.codeIn(ctx, slug, profile)
	return Access(r.Access), r.Name, err
}

// OTPBySlug is the current code of a login for a skill that works in an Android profile and may use only its code. Nothing
// else of the login leaves, and the read is recorded in its history.
func (s *Service) OTPBySlug(ctx context.Context, slug string, profile int, by StashActor) (StashOTP, error) {
	r, err := s.codeIn(ctx, slug, profile)
	if err != nil {
		return StashOTP{}, err
	}
	if by.Kind != byOwner && r.Access == string(AccessMe) {
		return StashOTP{}, ErrClosed
	}
	out, err := s.codeOf(r)
	if err != nil {
		return StashOTP{}, err
	}
	_ = s.noted(ctx, s.st.Q, r.ID, by, mark{change: "read", summary: "Read", used: PartCode})
	return out, nil
}

func (s *Service) Resolve(ctx context.Context, slug string, by StashActor) (string, error) {
	r, err := s.st.Q.StashBySlug(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !live(r) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if by.Kind != byOwner && r.Own != 1 && r.Access == string(AccessMe) {
		return "", ErrClosed
	}
	v, err := s.valueOf(r)
	if err != nil {
		return "", err
	}
	_ = s.noted(ctx, s.st.Q, r.ID, by, mark{change: "read", summary: "Read", used: wholeOf(r)})
	return v, nil
}

// sameReader is how long the server's own next reads of an entry for one feature stay out of its history.
const sameReader = 24 * time.Hour

// ReadFor opens an entry for a feature of this server that signs in with it again and again. The history keeps the
// feature's first read of a day, so that its other changes and readers are not pushed out.
func (s *Service) ReadFor(ctx context.Context, id, feature string) (string, error) {
	r, err := s.get(ctx, id)
	if err != nil {
		return "", err
	}
	v, err := s.valueOf(r)
	if err != nil {
		return "", err
	}
	by, now := StashActor{Kind: "task", Name: feature}, s.now()
	n, err := s.st.Q.StashReadsSince(ctx, db.StashReadsSinceParams{EntryID: id, ActorKind: by.Kind, Actor: by.Name, Since: now.Add(-sameReader).Unix(), Until: now.Unix()})
	if err != nil || n == 0 {
		_ = s.noted(ctx, s.st.Q, id, by, mark{change: "read", summary: "Read", used: wholeOf(r)})
	}
	return v, nil
}

func (s *Service) valueOf(r db.StashEntry) (string, error) {
	sec, err := s.openSecret(r.ID, r.Sealed)
	if err != nil {
		return "", err
	}
	v := sec.Value
	if r.Ref != "" {
		if v, err = s.resolve(r.Ref); err != nil {
			return "", err
		}
	}
	if r.Kind == string(KindPersona) && sec.Persona != nil {
		v = jsonOf(sec.Persona)
	}
	return v, nil
}

type StashImportResult struct {
	Imported int `json:"imported"`
	Skipped  int `json:"skipped"`
}

func (s *Service) Import(ctx context.Context, data []byte, by StashActor) (StashImportResult, error) {
	res, err := csvimport.Parse(data)
	if err != nil {
		return StashImportResult{}, ErrInvalid
	}
	out := StashImportResult{Skipped: res.Skipped}
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		for _, l := range res.Logins {
			in := StashInput{Kind: KindLogin, Name: l.Name, Username: l.Username, Email: l.Email, Note: l.Note, Access: AccessAsk, Literal: true, Imported: true}
			if l.Password != "" {
				in.Value = &l.Password
			}
			in.Sites, in.Apps = csvimport.Places(l.URL)
			in.Apps = slices.DeleteFunc(in.Apps, func(a string) bool { _, _, _, ok := loginApp(a); return !ok })
			if _, err := totp.ParseSecret(l.TOTP); err == nil && l.TOTP != "" {
				in.Seed = &l.TOTP
			}
			if in.Value == nil && in.Seed == nil {
				out.Skipped++
				continue
			}
			if _, err := s.create(ctx, q, in, by); err != nil {
				if errors.Is(err, ErrFull) {
					return err
				}
				out.Skipped++
				continue
			}
			out.Imported++
		}
		return nil
	})
	return out, err
}

func (s *Service) Count(ctx context.Context) int {
	n, _ := s.st.Q.StashListed(ctx)
	return int(n)
}

func cardFromNumber(m StashMeta, number string) StashMeta {
	if m.Card == nil || len(number) < 12 {
		return m
	}
	c := *m.Card
	c.Last = number[len(number)-4:]
	if c.Brand == "" {
		c.Brand = cardBrand(number)
	}
	m.Card = &c
	return m
}

func (s *Service) Duplicate(ctx context.Context, id string, by StashActor) (StashEntry, error) {
	var newID string
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		r, err := s.getIn(ctx, q, id)
		if err != nil {
			return err
		}
		if n, err := q.StashCount(ctx); err != nil {
			return err
		} else if n >= maxEntries {
			return ErrFull
		}
		sec, err := s.openSecret(r.ID, r.Sealed)
		if err != nil {
			return err
		}
		base := r.Slug
		if len(base) > 56 {
			base = strings.TrimRight(base[:56], "-")
		}
		slug, err := s.uniqueSlug(ctx, q, base, "")
		if err != nil {
			return err
		}
		newID = ids.New("stash_")
		sealed, err := s.sealSecret(newID, sec)
		if err != nil {
			return err
		}
		now := s.now().Unix()
		if err := q.StashInsert(ctx, db.StashInsertParams{
			ID: newID, Kind: r.Kind, Name: textcap.Line(r.Name+" copy", 200), Slug: slug, Username: r.Username, Email: r.Email, Note: r.Note,
			Sealed: sealed, Ref: r.Ref, Meta: r.Meta, Access: r.Access, NoClients: r.NoClients, HasPassword: r.HasPassword, HasCode: r.HasCode, Sites: r.Sites, Apps: r.Apps, Unplaced: r.Unplaced, Devices: "[]",
			ByKind: by.Kind, ByName: by.Name, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
		return s.history(ctx, q, newID, by, "create", "Duplicated")
	})
	if err != nil {
		return StashEntry{}, err
	}
	return s.Get(ctx, newID)
}
