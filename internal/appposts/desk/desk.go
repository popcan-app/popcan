// Package desk keeps what apps on the server write to people.
package desk

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	sameWithin = 10 * time.Minute

	perHour     = 60
	perDay      = 500
	neededADay  = 20
	importantly = 5

	keepEach      = 500
	keepFor       = 90 * 24 * time.Hour
	keepStrangers = 7 * 24 * time.Hour

	tidyEvery = time.Hour
)

type Options struct {
	Store *store.Store
	Apps  appposts.Apps
	Inbox *inbox.Service
	// Mail is the address Popcan gave a person in an app, empty while nobody knows.
	Mail func(app, person string) string
	// Owner is the name of the owner, and Zone their time zone.
	Owner func(ctx context.Context) string
	Zone  func(ctx context.Context) *time.Location
	// Full says that the disk has no room for more.
	Full func() bool
	Now  func() time.Time
	Log  *slog.Logger
}

// Desk is the store of posts.
type Desk struct {
	o Options
	// key makes the hashes of this run. One in the database would give away a code of six digits.
	key  []byte
	wait time.Duration

	mu     sync.Mutex
	proofs map[way][]chan struct{}
}

type way struct {
	app  string
	kind appposts.Kind
}

var (
	_ appposts.Service  = (*Desk)(nil)
	_ appposts.Taker    = (*Desk)(nil)
	_ appposts.Ways     = (*Desk)(nil)
	_ inbox.PostsKeeper = (*Desk)(nil)
)

func New(o Options) *Desk {
	d := &Desk{o: o, key: make([]byte, 32), wait: appposts.ProofWait, proofs: map[way][]chan struct{}{}}
	_, _ = rand.Read(d.key)
	return d
}

// day is the owner's day of a moment.
func (d *Desk) day(ctx context.Context, at time.Time) (name string, from, until time.Time) {
	zone := d.o.Zone(ctx)
	y, m, n := at.In(zone).Date()
	from = time.Date(y, m, n, 0, 0, 0, 0, zone)
	return from.Format(time.DateOnly), from, time.Date(y, m, n+1, 0, 0, 0, 0, zone)
}

func (d *Desk) Take(ctx context.Context, p appposts.Post) error {
	if err := p.Check(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return appposts.ErrUnavailable
	}
	app, err := d.o.Apps.App(ctx, p.App)
	if errors.Is(err, appposts.ErrNoApp) {
		return appposts.ErrNoApp
	}
	if err != nil {
		return d.failed(p, err)
	}
	// A message is short and may be about the disk itself.
	if p.Kind == appposts.Mail && d.o.Full != nil && d.o.Full() {
		return appposts.ErrFull
	}
	to, err := d.recipients(ctx, app, p)
	if err != nil {
		return d.failed(p, err)
	}
	t := d.taking(ctx, app, p, to)
	if err := d.o.Store.Tx(ctx, func(q *db.Queries) error { return t.keep(ctx, q) }); err != nil {
		return d.failed(p, err)
	}
	if t.kept && p.Kind == appposts.Mail {
		if err := d.o.Store.Flush(); err != nil {
			return d.failed(p, err)
		}
	}
	d.proved(way{p.App, p.Kind})
	if t.told {
		d.o.Inbox.PostsChanged(context.WithoutCancel(ctx))
	}
	return nil
}

func (d *Desk) failed(p appposts.Post, err error) error {
	d.o.Log.Warn("what an app wrote was not kept", "app", p.App, "kind", p.Kind, "err", err)
	return appposts.ErrUnavailable
}

// taking is one post on its way into the tables.
type taking struct {
	d     *Desk
	app   appposts.App
	kind  appposts.Kind
	to    []recipient
	words words
	quiet bool

	now        time.Time
	day        string
	from       time.Time
	place      appposts.Place
	kept, told bool
	// many says that the app had its rows of their own for codes and links today.
	many bool
}

func (d *Desk) taking(ctx context.Context, app appposts.App, p appposts.Post, to []recipient) *taking {
	t := &taking{d: d, app: app, kind: p.Kind, to: to, words: d.read(p, app.Own), quiet: d.proving(way{p.App, p.Kind}), now: d.o.Now()}
	t.day, t.from, _ = d.day(ctx, t.now)
	return t
}

func (t *taking) keep(ctx context.Context, q *db.Queries) error {
	now := t.now.Unix()
	if err := q.AppPostWayCame(ctx, db.AppPostWayCameParams{App: t.app.ID, Kind: string(t.kind), Now: now}); err != nil {
		return err
	}
	place, readers, err := chosen(ctx, q, t.app.ID)
	if err != nil {
		return err
	}
	t.place = place
	if t.kind == appposts.Message {
		t.to = slices.DeleteFunc(t.to, func(r recipient) bool {
			return !slices.Contains(readers, r.person) || r.person == appposts.Owner && place == appposts.Off
		})
	}
	var fresh []recipient
	for _, r := range t.to {
		// A new day is never joined to the one before, or the owner would not hear of it.
		again, err := q.AppPostAgain(ctx, db.AppPostAgainParams{
			Now: now, App: t.app.ID, Hash: t.words.hash, Person: r.person, Address: r.address, Since: max(t.now.Add(-sameWithin).Unix(), t.from.Unix()-1),
		})
		if err != nil {
			return err
		}
		if len(again) == 0 {
			fresh = append(fresh, r)
			continue
		}
		t.kept = true
		p, err := q.AppPostForOwner(ctx, again[0])
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err == nil {
			err = t.tell(ctx, q, r, p, true)
		}
		if err != nil {
			return err
		}
	}
	if len(fresh) == 0 {
		return t.count(ctx, q, 1, 0)
	}
	has, err := q.AppPostsKept(ctx, db.AppPostsKeptParams{App: t.app.ID, HourAt: t.now.Add(-time.Hour).Unix(), DayAt: t.from.Unix()})
	if err != nil {
		return err
	}
	if (has.Hour >= perHour || has.Day >= perDay) && (!t.needed() || has.Needed >= neededADay) {
		if t.owners() && place != appposts.Off && !t.quiet {
			if err := t.d.o.Inbox.PostLeftOut(ctx, q, t.app.ID, t.day); err != nil {
				return err
			}
		}
		return t.count(ctx, q, 0, 1)
	}
	t.words.important, t.many = t.words.important && has.Important < importantly, has.Needed >= neededADay
	for _, r := range fresh {
		if err := t.add(ctx, q, r); err != nil {
			return err
		}
	}
	t.kept = true
	return t.count(ctx, q, 1, 0)
}

func (t *taking) add(ctx context.Context, q *db.Queries, r recipient) error {
	w := t.words
	p := db.AppPost{
		ID: ids.New("apo_"), App: t.app.ID, Kind: string(t.kind), Person: r.person, Address: r.address, Title: w.title, Body: w.text,
		Code: w.code, Link: w.link, LinkKind: w.linkKind, Risk: w.risk, Hash: w.hash, At: t.now.Unix(),
	}
	if w.important {
		p.Important = 1
	}
	if err := q.AppPostAdd(ctx, db.AppPostAddParams{
		ID: p.ID, App: p.App, Kind: p.Kind, Person: p.Person, Address: p.Address, Title: p.Title, Body: p.Body, Code: p.Code, Link: p.Link,
		LinkKind: p.LinkKind, Risk: p.Risk, Important: p.Important, Hash: p.Hash, At: p.At,
	}); err != nil {
		return err
	}
	if _, err := q.AppPostsMany(ctx, db.AppPostsManyParams{App: p.App, Person: p.Person, Keep: keepEach}); err != nil {
		return err
	}
	return t.tell(ctx, q, r, p, false)
}

// needed is a mail somebody waits for: with a code, or a link that signs in, confirms or resets.
func (t *taking) needed() bool {
	return t.kind == appposts.Mail && hasOf(t.words.code, t.words.linkKind) != ""
}

// owners says whether the owner hears of it at all. Of a message for others they do not.
func (t *taking) owners() bool {
	return t.kind == appposts.Mail && slices.ContainsFunc(t.to, func(r recipient) bool { return r.person == appposts.Unknown }) ||
		slices.ContainsFunc(t.to, func(r recipient) bool { return r.person == appposts.Owner })
}

func (t *taking) count(ctx context.Context, q *db.Queries, kept, left int64) error {
	if t.kind == appposts.Message && !t.owners() {
		return nil
	}
	return q.AppPostCount(ctx, db.AppPostCountParams{App: t.app.ID, Hour: hourOf(t.now), Kept: kept, LeftOut: left})
}

func hourOf(at time.Time) int64 { return at.Unix() / 3600 }

// tell brings it to the Inbox of the owner, when it is theirs or for somebody nobody knows. Of the second the row has only the address.
func (t *taking) tell(ctx context.Context, q *db.Queries, r recipient, p db.AppPost, again bool) error {
	if t.quiet || t.place == appposts.Off || r.person != appposts.Owner && r.person != appposts.Unknown {
		return nil
	}
	row := inbox.PostsRow{App: t.app.ID, Sender: t.app.Title, IconPath: t.app.IconPath, Day: t.day, Again: again, Push: t.place == appposts.Phone}
	row.Line = inbox.InboxPost{ID: p.ID, At: t.now.Unix()}
	if r.person == appposts.Unknown {
		row.Line.Title, row.Line.Text, row.Line.To = "Mail to "+p.Address, "Nobody in Popcan has this address. The mail was not sent on.", p.Address
	} else {
		row.Line.Title, row.Line.Text = p.Title, p.Body
		row.Important = p.Important == 1
		if p.Kind == string(appposts.Mail) && !t.many {
			row.Has = hasOf(p.Code, p.LinkKind)
		}
		if row.Important || row.Has != "" {
			row.Post = p.ID
		}
	}
	t.told = true
	return t.d.o.Inbox.PutPosts(ctx, q, row)
}

func hasOf(code, linkKind string) string {
	switch {
	case code != "":
		return inbox.HasCode
	case linkKind != "" && linkKind != linkOther:
		return inbox.HasLink
	}
	return ""
}

// chosen is where the messages of an app go, and who gets them.
func chosen(ctx context.Context, q *db.Queries, app string) (appposts.Place, []string, error) {
	place, err := q.AppPostPlaceGet(ctx, app)
	if errors.Is(err, sql.ErrNoRows) {
		return appposts.Inbox, []string{appposts.Owner}, nil
	}
	if err != nil {
		return "", nil, err
	}
	readers, err := q.AppPostReaders(ctx, app)
	return appposts.Place(place), readers, err
}

type recipient struct{ person, address string }

// recipients of a mail are whom its addresses belong to. Of a message they are everybody who may get it.
func (d *Desk) recipients(ctx context.Context, app appposts.App, p appposts.Post) ([]recipient, error) {
	q := d.o.Store.Q
	may, err := q.PersonsOfApp(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	if p.Kind == appposts.Message {
		out := []recipient{{}}
		for _, id := range may {
			out = append(out, recipient{person: id})
		}
		return out, nil
	}
	people, err := q.PersonList(ctx)
	if err != nil {
		return nil, err
	}
	logins, err := q.PersonLoginsOfApp(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	said, err := q.AppPostAddresses(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	b := newBook(may)
	b.add(d.o.Mail(app.ID, appposts.Owner), appposts.Owner)
	b.add(app.Login, appposts.Owner)
	for _, x := range people {
		b.add(d.o.Mail(app.ID, x.ID), x.ID)
		b.add(x.Email, x.ID)
	}
	for _, l := range logins {
		// Less than nothing is a name somebody else has in the app.
		if l.GoodAt >= 0 {
			b.add(l.Login, l.Person)
		}
	}
	for _, a := range said {
		b.said[a.Address] = a.Person
	}
	return b.all(p.To), nil
}

// book knows whose an address is in one app.
type book struct {
	may  map[string]bool
	whom map[string][]string
	said map[string]string
}

func newBook(may []string) *book {
	b := &book{map[string]bool{appposts.Owner: true}, map[string][]string{}, map[string]string{}}
	for _, id := range may {
		b.may[id] = true
	}
	return b
}

func (b *book) add(address, person string) {
	a := addressOf(address)
	if strings.Contains(a, "@") && !slices.Contains(b.whom[a], person) {
		b.whom[a] = append(b.whom[a], person)
	}
}

func (b *book) of(address string) string {
	if address == appposts.OwnerMail {
		return appposts.Owner
	}
	who, said := b.said[address]
	if !said {
		if all := b.whom[address]; len(all) == 1 {
			who = all[0]
		} else {
			return appposts.Unknown
		}
	}
	if !b.may[who] {
		return appposts.Unknown
	}
	return who
}

// all has each person once, and each address nobody has.
func (b *book) all(to []string) []recipient {
	out := []recipient{}
	for _, a := range to {
		a = addressOf(a)
		r := recipient{b.of(a), a}
		if !slices.ContainsFunc(out, func(x recipient) bool {
			return x.person == r.person && (r.person != appposts.Unknown || x.address == a)
		}) {
			out = append(out, r)
		}
	}
	return out
}
