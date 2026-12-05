package contacts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/vcard"
)

var (
	ErrNotFound    = errors.New("contacts: not found")
	ErrInvalid     = errors.New("contacts: invalid contact")
	ErrFull        = errors.New("contacts: the address book is full")
	ErrUnavailable = errors.New("contacts: device sync is not available")
	ErrForbidden   = errors.New("contacts: not allowed")
)

const (
	MaxContacts    = 20000
	MaxLabels      = 50
	FavoritesGroup = "Favorites"
	idPrefix       = "ct_"
	maxValues      = 20
	maxLabel       = 60
)

type ContactValue struct {
	Label string `json:"label,omitempty" maxLength:"40"`
	Value string `json:"value" maxLength:"1000"`
}

type ContactInput struct {
	Name      string         `json:"name" maxLength:"1000"`
	Given     string         `json:"given,omitempty" maxLength:"1000"`
	Family    string         `json:"family,omitempty" maxLength:"1000"`
	Org       string         `json:"org,omitempty" maxLength:"1000"`
	Title     string         `json:"title,omitempty" maxLength:"1000"`
	Note      string         `json:"note,omitempty" maxLength:"4000"`
	Birthday  string         `json:"birthday,omitempty" maxLength:"40"`
	Phones    []ContactValue `json:"phones,omitempty" maxItems:"20"`
	Emails    []ContactValue `json:"emails,omitempty" maxItems:"20"`
	Addresses []ContactValue `json:"addresses,omitempty" maxItems:"20"`
	Labels    []string       `json:"labels,omitempty" maxItems:"50"`
	Favorite  bool           `json:"favorite,omitempty"`
}

type ContactItem struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Given     string         `json:"given,omitempty"`
	Family    string         `json:"family,omitempty"`
	Org       string         `json:"org,omitempty"`
	Title     string         `json:"title,omitempty"`
	Note      string         `json:"note,omitempty"`
	Birthday  string         `json:"birthday,omitempty"`
	Phones    []ContactValue `json:"phones"`
	Emails    []ContactValue `json:"emails"`
	Addresses []ContactValue `json:"addresses"`
	Labels    []string       `json:"labels"`
	Favorite  bool           `json:"favorite"`
	Source    string         `json:"source" enum:"local,import,device"`
	Device    string         `json:"device,omitempty"`
	Devices   []string       `json:"devices"`
	Version   int64          `json:"version"`
	Created   int64          `json:"created"`
	Updated   int64          `json:"updated"`
}

type ContactListResult struct {
	Items []ContactItem `json:"items"`
	Next  string        `json:"next,omitempty"`
	Total int           `json:"total"`
}

type ContactImportResult struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
}

type ContactSyncResult struct {
	Devices int `json:"devices"`
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
	Pushed  int `json:"pushed"`
	Kept    int `json:"kept"`
}

type Service struct {
	st      *store.Store
	now     func() time.Time
	setting func(ctx context.Context, key string) string
	syncMu  sync.RWMutex
	sync    Sync
}

func New(st *store.Store, now func() time.Time) *Service {
	return &Service{st: st, now: now, setting: func(context.Context, string) string { return "" }}
}

func (s *Service) SetSync(sy Sync) {
	s.syncMu.Lock()
	s.sync = sy
	s.syncMu.Unlock()
}

func (s *Service) SetSettings(get func(ctx context.Context, key string) string) { s.setting = get }

func (s *Service) syncer() Sync {
	s.syncMu.RLock()
	defer s.syncMu.RUnlock()
	return s.sync
}

func (s *Service) changed() {
	if sy := s.syncer(); sy != nil {
		sy.Kick()
	}
}

func cleanLabels(in []string) []string {
	out := make([]string, 0, min(len(in), MaxLabels))
	for _, l := range in {
		l = textcap.Line(l, maxLabel)
		if l != "" && len(out) < MaxLabels && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

func labelsJSON(v []string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func labelsOf(s string) []string {
	var out []string
	_ = json.Unmarshal([]byte(s), &out)
	if out == nil {
		out = []string{}
	}
	return out
}

func cleanValues(in []ContactValue, n int) []ContactValue {
	out := make([]ContactValue, 0, min(len(in), maxValues))
	for _, v := range in {
		v.Value = textcap.Line(v.Value, n)
		v.Label = textcap.Line(strings.ToLower(v.Label), 40)
		if v.Value != "" && len(out) < maxValues {
			out = append(out, v)
		}
	}
	return out
}

func clean(in ContactInput) (ContactInput, error) {
	in.Name = textcap.Line(in.Name, 1000)
	in.Given = textcap.Line(in.Given, 1000)
	in.Family = textcap.Line(in.Family, 1000)
	in.Org = textcap.Line(in.Org, 1000)
	in.Title = textcap.Line(in.Title, 1000)
	in.Note = textcap.Clean(in.Note, 4000)
	in.Birthday = textcap.Line(in.Birthday, 40)
	in.Phones = cleanValues(in.Phones, 80)
	in.Emails = cleanValues(in.Emails, 320)
	in.Addresses = cleanValues(in.Addresses, 1000)
	in.Labels = cleanLabels(in.Labels)
	if in.Name == "" {
		in.Name = strings.TrimSpace(in.Given + " " + in.Family)
	}
	if in.Name == "" {
		return in, ErrInvalid
	}
	return in, nil
}

func searchText(in ContactInput) string {
	parts := []string{in.Name, in.Org, in.Title}
	for _, v := range in.Phones {
		parts = append(parts, v.Value, digits(v.Value))
	}
	for _, v := range in.Emails {
		parts = append(parts, v.Value)
	}
	parts = append(parts, in.Labels...)
	return strings.ToLower(strings.Join(parts, " "))
}

func digits(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func sortKey(name string) string { return strings.ToLower(name) }

func asJSON(v []ContactValue) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func values(s string) []ContactValue {
	var out []ContactValue
	_ = json.Unmarshal([]byte(s), &out)
	if out == nil {
		out = []ContactValue{}
	}
	return out
}

func toItem(r db.Contact) ContactItem {
	return ContactItem{
		ID: r.ID, Name: r.Name, Given: r.Given, Family: r.Family, Org: r.Org, Title: r.Title, Note: r.Note, Birthday: r.Birthday,
		Phones: values(r.Phones), Emails: values(r.Emails), Addresses: values(r.Addresses), Labels: labelsOf(r.Labels), Favorite: r.Favorite == 1,
		Source: r.Source, Device: r.Device, Devices: []string{}, Version: r.Version, Created: r.CreatedAt, Updated: r.UpdatedAt,
	}
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) insert(ctx context.Context, q *db.Queries, in ContactInput, uid, source, device string) (string, error) {
	return s.insertCounted(ctx, q, in, uid, source, device, nil)
}

func (s *Service) insertCounted(ctx context.Context, q *db.Queries, in ContactInput, uid, source, device string, count *int64) (string, error) {
	if count == nil {
		n, err := q.ContactCount(ctx)
		if err != nil {
			return "", err
		}
		count = &n
	}
	if *count >= MaxContacts {
		return "", ErrFull
	}
	*count++
	id := ids.New(idPrefix)
	at := s.now().Unix()
	return id, q.ContactInsert(ctx, db.ContactInsertParams{
		ID: id, Name: in.Name, SortKey: sortKey(in.Name), Search: searchText(in), Given: in.Given, Family: in.Family, Org: in.Org, Title: in.Title,
		Note: in.Note, Birthday: in.Birthday, Phones: asJSON(in.Phones), Emails: asJSON(in.Emails), Addresses: asJSON(in.Addresses),
		Labels: labelsJSON(in.Labels), Favorite: b2i(in.Favorite), Uid: uid, Source: source, Device: device, CreatedAt: at, UpdatedAt: at,
	})
}

func (s *Service) update(ctx context.Context, q *db.Queries, id string, in ContactInput) error {
	return q.ContactUpdate(ctx, db.ContactUpdateParams{
		Name: in.Name, SortKey: sortKey(in.Name), Search: searchText(in), Given: in.Given, Family: in.Family, Org: in.Org, Title: in.Title,
		Note: in.Note, Birthday: in.Birthday, Phones: asJSON(in.Phones), Emails: asJSON(in.Emails), Addresses: asJSON(in.Addresses),
		Labels: labelsJSON(in.Labels), Favorite: b2i(in.Favorite), UpdatedAt: s.now().Unix(), ID: id,
	})
}

func (s *Service) Create(ctx context.Context, in ContactInput) (ContactItem, error) {
	in, err := clean(in)
	if err != nil {
		return ContactItem{}, err
	}
	id, err := s.insert(ctx, s.st.Q, in, "", "local", "")
	if err != nil {
		return ContactItem{}, err
	}
	s.changed()
	return s.Get(ctx, id)
}

func (s *Service) Get(ctx context.Context, id string) (ContactItem, error) {
	if !ids.Valid(id, idPrefix) {
		return ContactItem{}, ErrNotFound
	}
	r, err := s.st.Q.ContactGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ContactItem{}, ErrNotFound
	}
	if err != nil {
		return ContactItem{}, err
	}
	it := toItem(r)
	if devs, err := s.st.Q.ContactSyncDevicesOf(ctx, id); err == nil {
		it.Devices = devs
	}
	return it, nil
}

func (s *Service) Update(ctx context.Context, id string, in ContactInput) (ContactItem, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return ContactItem{}, err
	}
	in, err := clean(in)
	if err != nil {
		return ContactItem{}, err
	}
	if err := s.update(ctx, s.st.Q, id, in); err != nil {
		return ContactItem{}, err
	}
	s.changed()
	return s.Get(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	if err := s.st.Q.ContactDelete(ctx, id); err != nil {
		return err
	}
	s.changed()
	return nil
}

func encodeCursor(key, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(key + "\x00" + id))
}

func decodeCursor(c string) (string, string, bool) {
	if c == "" {
		return "", "", true
	}
	if len(c) > 2800 {
		return "", "", false
	}
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return "", "", false
	}
	k, id, ok := strings.Cut(string(b), "\x00")
	return k, id, ok
}

func (s *Service) List(ctx context.Context, q string, favorites bool, cursor string, limit int) (ContactListResult, error) {
	return s.ListIn(ctx, Everything, q, favorites, cursor, limit)
}

func (s *Service) ListIn(ctx context.Context, sc Scope, q string, favorites bool, cursor string, limit int) (ContactListResult, error) {
	if sc.Level == LevelNone {
		return ContactListResult{}, ErrForbidden
	}
	key, after, ok := decodeCursor(cursor)
	if !ok {
		return ContactListResult{}, ErrInvalid
	}
	lim := page.Limit(limit)
	scoped := sc.Level != LevelAll
	rows, err := s.st.Q.ContactList(ctx, db.ContactListParams{
		Q: strings.ToLower(textcap.Line(q, 100)), Favorites: b2i(favorites), Scoped: b2i(scoped), Shared: sc.shared(),
		AfterKey: key, AfterID: after, Lim: int64(lim) + 1,
	})
	if err != nil {
		return ContactListResult{}, err
	}
	total, _ := s.st.Q.ContactCount(ctx)
	if scoped {
		total, _ = s.st.Q.ContactCountScoped(ctx, sc.shared())
	}
	res := ContactListResult{Items: make([]ContactItem, 0, len(rows)), Total: int(total)}
	if len(rows) > lim {
		rows = rows[:lim]
		res.Next = encodeCursor(rows[lim-1].SortKey, rows[lim-1].ID)
	}
	for _, r := range rows {
		res.Items = append(res.Items, toItem(r))
	}
	return res, nil
}

func (s *Service) Count(ctx context.Context) int {
	n, _ := s.st.Q.ContactCount(ctx)
	return int(n)
}

func fromCard(c vcard.Card) ContactInput {
	conv := func(in []vcard.Value) []ContactValue {
		out := make([]ContactValue, 0, len(in))
		for _, v := range in {
			out = append(out, ContactValue{Label: v.Label, Value: v.Value})
		}
		return out
	}
	return ContactInput{Name: c.Name, Given: c.Given, Family: c.Family, Org: c.Org, Title: c.Title, Note: c.Note, Birthday: c.Birthday, Phones: conv(c.Phones), Emails: conv(c.Emails), Addresses: conv(c.Addresses)}
}

func toCard(it ContactItem) vcard.Card {
	conv := func(in []ContactValue) []vcard.Value {
		out := make([]vcard.Value, 0, len(in))
		for _, v := range in {
			out = append(out, vcard.Value{Label: v.Label, Value: v.Value})
		}
		return out
	}
	return vcard.Card{UID: it.ID, Name: it.Name, Given: it.Given, Family: it.Family, Org: it.Org, Title: it.Title, Note: it.Note, Birthday: it.Birthday, Phones: conv(it.Phones), Emails: conv(it.Emails), Addresses: conv(it.Addresses)}
}

func cardUID(c vcard.Card) string {
	if c.UID != "" {
		return c.UID
	}
	h := sha256.New()
	h.Write([]byte(c.Name))
	for _, p := range c.Phones {
		h.Write([]byte("\x00" + p.Value))
	}
	for _, e := range c.Emails {
		h.Write([]byte("\x00" + e.Value))
	}
	return "h:" + hex.EncodeToString(h.Sum(nil))[:24]
}

func (s *Service) upsert(ctx context.Context, q *db.Queries, c vcard.Card, source, device string) (string, bool, error) {
	in, cerr := clean(fromCard(c))
	if cerr != nil {
		return "", false, nil //nolint:nilerr // an invalid entry is skipped, not an error
	}
	uid := cardUID(c)
	cur, err := q.ContactByUID(ctx, db.ContactByUIDParams{Source: source, Device: device, Uid: uid})
	if err == nil {
		in.Favorite, in.Labels = cur.Favorite == 1, labelsOf(cur.Labels)
		return cur.ID, false, s.update(ctx, q, cur.ID, in)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	id, err := s.insert(ctx, q, in, uid, source, device)
	return id, true, err
}

func (s *Service) Import(ctx context.Context, vcf []byte) (ContactImportResult, error) {
	cards, err := vcard.Parse(vcf)
	if err != nil {
		return ContactImportResult{}, err
	}
	var res ContactImportResult
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		for _, c := range cards {
			id, added, err := s.upsert(ctx, q, c, "import", "")
			if err != nil {
				return err
			}
			switch {
			case id == "":
			case added:
				res.Added++
			default:
				res.Updated++
			}
		}
		return nil
	})
	if err == nil {
		s.changed()
	}
	return res, err
}

func (s *Service) Export(ctx context.Context) ([]byte, error) {
	b, _, err := s.ExportIn(ctx, Everything)
	return b, err
}

func (s *Service) ExportIn(ctx context.Context, sc Scope) ([]byte, int, error) {
	if sc.Level == LevelNone {
		return nil, 0, ErrForbidden
	}
	rows, err := s.st.Q.ContactAll(ctx, MaxContacts)
	if err != nil {
		return nil, 0, err
	}
	cards := make([]vcard.Card, 0, len(rows))
	for _, r := range rows {
		it := toItem(r)
		if sc.Allows(it) {
			cards = append(cards, toCard(it))
		}
	}
	return vcard.Encode(cards), len(cards), nil
}
