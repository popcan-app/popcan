package desk

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (d *Desk) Page(ctx context.Context, id string) (appposts.ServerAppMessages, error) {
	app, err := d.o.Apps.App(ctx, id)
	if err != nil {
		return appposts.ServerAppMessages{}, err
	}
	place, readers, err := chosen(ctx, d.o.Store.Q, id)
	if err != nil {
		return appposts.ServerAppMessages{}, err
	}
	out := appposts.ServerAppMessages{Place: place, People: []appposts.AppPostReader{{Name: d.o.Owner(ctx), On: slices.Contains(readers, appposts.Owner)}}}
	people, err := d.peopleOf(ctx, id)
	if err != nil {
		return appposts.ServerAppMessages{}, err
	}
	for _, p := range people {
		out.People = append(out.People, appposts.AppPostReader{ID: p.ID, Name: p.Name, On: slices.Contains(readers, p.ID)})
	}
	if out.Messages, err = d.wayOf(ctx, app, appposts.Message, app.Messages); err != nil {
		return appposts.ServerAppMessages{}, err
	}
	if out.Mail, err = d.wayOf(ctx, app, appposts.Mail, app.Mail); err != nil {
		return appposts.ServerAppMessages{}, err
	}
	if app.Here && !app.Pack {
		out.Hand = &appposts.AppPostHand{
			Messages: "http://" + spec.MessagesAt(), Token: id, Priority: byHand, MailHost: spec.PopcanHost, MailPort: spec.MailPort, MailTo: appposts.OwnerMail,
		}
	}
	return out, nil
}

// byHand is an ordinary message. Some apps call each one urgent unless they are told a number.
const byHand = 5

func (d *Desk) wayOf(ctx context.Context, app appposts.App, kind appposts.Kind, offer appposts.Offer) (appposts.AppPostWay, error) {
	if !app.Here {
		return appposts.AppPostWay{State: appposts.Elsewhere}, nil
	}
	w, err := d.Way(ctx, app.ID, kind)
	if err != nil {
		return appposts.AppPostWay{}, err
	}
	out := appposts.AppPostWay{State: w.State, Why: w.Why, Tests: offer.Tests && w.State != appposts.Yours}
	if !w.Came.IsZero() {
		out.Came = w.Came.Unix()
	}
	if !w.Tried.IsZero() {
		out.Tried = w.Tried.Unix()
	}
	switch {
	case w.State == appposts.Wanted:
		out.State = appposts.Begun
	case w.State == appposts.New && app.Pack && !offer.Sets:
		out.State, out.Tests = appposts.None, false
	}
	return out, nil
}

// peopleOf are those who may use the app, by name.
func (d *Desk) peopleOf(ctx context.Context, app string) ([]db.Person, error) {
	may, err := d.o.Store.Q.PersonsOfApp(ctx, app)
	if err != nil {
		return nil, err
	}
	all, err := d.o.Store.Q.PersonList(ctx)
	return slices.DeleteFunc(all, func(p db.Person) bool { return !slices.Contains(may, p.ID) }), err
}

func (d *Desk) Change(ctx context.Context, id string, in appposts.ServerAppMessagesChange) (appposts.ServerAppMessages, error) {
	if _, err := d.o.Apps.App(ctx, id); err != nil {
		return appposts.ServerAppMessages{}, err
	}
	if in.Place != "" && in.Place != appposts.Phone && in.Place != appposts.Inbox && in.Place != appposts.Off {
		return appposts.ServerAppMessages{}, appposts.ErrInvalid
	}
	err := d.o.Store.Tx(ctx, func(q *db.Queries) error {
		place, readers, err := chosen(ctx, q, id)
		if err != nil {
			return err
		}
		if in.People != nil {
			may, err := q.PersonsOfApp(ctx, id)
			if err != nil {
				return err
			}
			readers = *in.People
			if slices.ContainsFunc(readers, func(who string) bool { return who != appposts.Owner && !slices.Contains(may, who) }) {
				return appposts.ErrInvalid
			}
		}
		if in.Place != "" {
			place = in.Place
		}
		return choose(ctx, q, id, place, readers)
	})
	if err != nil {
		return appposts.ServerAppMessages{}, err
	}
	return d.Page(ctx, id)
}

func choose(ctx context.Context, q *db.Queries, app string, place appposts.Place, readers []string) error {
	if err := errors.Join(q.AppPostPlacePut(ctx, db.AppPostPlacePutParams{App: app, Place: string(place)}), q.AppPostReadersClear(ctx, app)); err != nil {
		return err
	}
	for _, who := range readers {
		if err := q.AppPostReaderAdd(ctx, db.AppPostReaderAddParams{App: app, Person: who}); err != nil {
			return err
		}
	}
	return nil
}

func (d *Desk) Setup(ctx context.Context, id string) (appposts.AppPostJob, error) {
	app, err := d.o.Apps.App(ctx, id)
	switch {
	case err != nil:
		return appposts.AppPostJob{}, err
	case !app.Here:
		return appposts.AppPostJob{}, appposts.ErrElsewhere
	case app.Pack && !app.Messages.Sets && !app.Mail.Sets:
		return appposts.AppPostJob{}, appposts.ErrNothing
	}
	job, err := d.o.Apps.Setup(ctx, id)
	return appposts.AppPostJob{Job: job}, err
}

func (d *Desk) Try(ctx context.Context, id string) (appposts.AppPostJob, error) {
	p, err := d.Page(ctx, id)
	switch {
	case err != nil:
		return appposts.AppPostJob{}, err
	case p.Mail.State == appposts.Elsewhere:
		return appposts.AppPostJob{}, appposts.ErrElsewhere
	case !p.Messages.Tests && !p.Mail.Tests:
		return appposts.AppPostJob{}, appposts.ErrNothing
	}
	job, err := d.o.Apps.Try(ctx, id)
	return appposts.AppPostJob{Job: job}, err
}

func (d *Desk) List(ctx context.Context, in appposts.Query) (appposts.AppPostList, error) {
	c, ok := page.Parse(in.Cursor)
	if !ok {
		return appposts.AppPostList{}, appposts.ErrInvalid
	}
	q, limit := d.o.Store.Q, page.Limit(in.Limit)
	ask := db.AppPostsForOwnerParams{App: in.App, Kind: string(in.Kind), UntilAt: math.MaxInt64, BeforeAt: c.At, BeforeID: c.ID, Lim: int64(limit) + 1}
	count := db.AppPostCountedRow{}
	if in.Day != "" {
		from, until, err := d.dayNamed(ctx, in.Day)
		if err != nil {
			return appposts.AppPostList{}, err
		}
		ask.FromAt, ask.UntilAt = from.Unix(), until.Unix()
		if in.App != "" {
			if count, err = q.AppPostCounted(ctx, db.AppPostCountedParams{App: in.App, FromHour: hourOf(from), UntilHour: hourOf(until)}); err != nil {
				return appposts.AppPostList{}, err
			}
		}
	}
	rows, err := q.AppPostsForOwner(ctx, ask)
	if err != nil {
		return appposts.AppPostList{}, err
	}
	out, err := d.listed(ctx, rows, limit, d.owners)
	out.Count, out.LeftOut = count.Kept+count.LeftOut, count.LeftOut
	return out, err
}

func (d *Desk) dayNamed(ctx context.Context, name string) (from, until time.Time, err error) {
	t, err := time.ParseInLocation(time.DateOnly, name, d.o.Zone(ctx))
	if err != nil {
		return from, until, appposts.ErrInvalid
	}
	_, from, until = d.day(ctx, t.Add(12*time.Hour))
	return from, until, nil
}

func (d *Desk) listed(ctx context.Context, rows []db.AppPost, limit int, as view) (appposts.AppPostList, error) {
	out := appposts.AppPostList{Items: []appposts.AppPost{}}
	if len(rows) > limit {
		rows = rows[:limit]
		out.Next = page.Cursor{At: rows[limit-1].At, ID: rows[limit-1].ID}.String()
	}
	k := d.known()
	for _, r := range rows {
		p, err := as(ctx, k, r)
		if err != nil {
			return appposts.AppPostList{}, err
		}
		out.Items = append(out.Items, p)
	}
	return out, nil
}

// known remembers the apps and names of one answer.
type known struct {
	d     *Desk
	apps  map[string]appposts.App
	names map[string]string
}

func (d *Desk) known() *known { return &known{d, map[string]appposts.App{}, map[string]string{}} }

func (k *known) app(ctx context.Context, id string) (appposts.App, error) {
	if a, ok := k.apps[id]; ok {
		return a, nil
	}
	a, err := k.d.o.Apps.App(ctx, id)
	if errors.Is(err, appposts.ErrNoApp) {
		a, err = appposts.App{ID: id, Title: id}, nil
	}
	k.apps[id] = a
	return a, err
}

func (k *known) name(ctx context.Context, person string) (string, error) {
	if n, ok := k.names[person]; ok {
		return n, nil
	}
	p, err := k.d.o.Store.Q.PersonGet(ctx, person)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	k.names[person] = p.Name
	return p.Name, err
}

// view is how somebody sees a row.
type view func(ctx context.Context, k *known, r db.AppPost) (appposts.AppPost, error)

// whole has everything a row says. Nobody but its recipient gets it, unless the owner asked to be shown.
func (d *Desk) whole(ctx context.Context, k *known, r db.AppPost) (appposts.AppPost, error) {
	app, err := k.app(ctx, r.App)
	if err != nil {
		return appposts.AppPost{}, err
	}
	p := appposts.AppPost{
		ID: r.ID, App: r.App, AppTitle: app.Title, IconPath: app.IconPath, Kind: appposts.Kind(r.Kind), For: appposts.AppPostFor{Who: appposts.You}, At: r.At,
		Shown: r.ShownAt, Until: r.At + int64(keepFor/time.Second), Unread: r.ReadAt == 0, Important: r.Important == 1, Times: r.Times,
		Title: r.Title, Text: r.Body, Code: r.Code,
	}
	if r.Link != "" {
		p.Link, p.Risk = &appposts.AppPostLink{URL: r.Link, Host: hostOf(r.Link), Kind: r.LinkKind, Own: leadsTo(r.Link, app.Own)}, r.Risk
	}
	return p, nil
}

// shown is whole with whom it is for.
func (d *Desk) shown(ctx context.Context, k *known, r db.AppPost) (appposts.AppPost, error) {
	p, err := d.whole(ctx, k, r)
	if err != nil || r.Person == appposts.Owner {
		return p, err
	}
	p.Unread = false
	if r.Person == appposts.Unknown {
		p.For, p.Until = appposts.AppPostFor{Who: appposts.Nobodys, Address: r.Address}, r.At+int64(keepStrangers/time.Second)
		return p, nil
	}
	name, err := k.name(ctx, r.Person)
	p.For = appposts.AppPostFor{Who: appposts.Person, Person: r.Person, Name: name}
	return p, err
}

func (d *Desk) owners(ctx context.Context, k *known, r db.AppPost) (appposts.AppPost, error) {
	p, err := d.shown(ctx, k, r)
	if err != nil || r.Person != appposts.Owner {
		p = p.Hide()
	}
	return p, err
}

func found(r db.AppPost, err error) (db.AppPost, error) {
	if errors.Is(err, sql.ErrNoRows) {
		err = appposts.ErrNotFound
	}
	return r, err
}

func (d *Desk) Get(ctx context.Context, id string) (appposts.AppPost, error) {
	r, err := found(d.o.Store.Q.AppPostForOwner(ctx, id))
	if err != nil {
		return appposts.AppPost{}, err
	}
	return d.owners(ctx, d.known(), r)
}

func (d *Desk) Read(ctx context.Context, id string) error {
	r, err := found(d.o.Store.Q.AppPostForOwner(ctx, id))
	if err == nil && r.Person != appposts.Owner {
		err = appposts.ErrNotFound
	}
	if err != nil {
		return err
	}
	day, from, until := d.day(ctx, time.Unix(r.At, 0))
	err = d.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.AppPostRead(ctx, db.AppPostReadParams{Now: d.o.Now().Unix(), ID: id, Person: appposts.Owner}); err != nil {
			return err
		}
		if err := d.o.Inbox.PostsRead(ctx, q, r.App, id); err != nil {
			return err
		}
		left, err := q.AppPostsUnread(ctx, db.AppPostsUnreadParams{App: r.App, FromAt: from.Unix(), UntilAt: until.Unix()})
		if err != nil || left > 0 {
			return err
		}
		return d.o.Inbox.PostsRead(ctx, q, r.App, day)
	})
	if err == nil {
		d.o.Inbox.PostsChanged(ctx)
	}
	return err
}

func (d *Desk) Delete(ctx context.Context, id string) error {
	r, err := found(d.o.Store.Q.AppPostForOwner(ctx, id))
	if err != nil {
		return err
	}
	return d.delete(ctx, r)
}

func (d *Desk) delete(ctx context.Context, r db.AppPost) error {
	err := d.o.Store.Tx(ctx, func(q *db.Queries) error {
		if n, err := q.AppPostDelete(ctx, r.ID); err != nil || n == 0 {
			return errors.Join(err, appposts.ErrNotFound)
		}
		return d.o.Inbox.PostGone(ctx, q, r.App, r.ID)
	})
	if err == nil {
		d.o.Inbox.PostsChanged(ctx)
	}
	return err
}

func (d *Desk) Show(ctx context.Context, id string) (appposts.AppPost, error) {
	q := d.o.Store.Q
	if _, err := q.AppPostShown(ctx, db.AppPostShownParams{Now: d.o.Now().Unix(), ID: id}); err != nil {
		return appposts.AppPost{}, err
	}
	r, err := found(q.AppPostForOwner(ctx, id))
	if err != nil {
		return appposts.AppPost{}, err
	}
	return d.shown(ctx, d.known(), r)
}

func (d *Desk) Whose(ctx context.Context, id, person string) (appposts.AppPost, error) {
	r, err := found(d.o.Store.Q.AppPostForOwner(ctx, id))
	if err != nil {
		return appposts.AppPost{}, err
	}
	err = d.o.Store.Tx(ctx, func(q *db.Queries) error {
		may, err := q.PersonsOfApp(ctx, r.App)
		if err != nil {
			return err
		}
		if r.Person != appposts.Unknown || person != appposts.Owner && !slices.Contains(may, person) {
			return appposts.ErrInvalid
		}
		all, err := q.AppPostsOfStranger(ctx, db.AppPostsOfStrangerParams{App: r.App, Address: r.Address})
		if err != nil {
			return err
		}
		if err := q.AppPostAddressPut(ctx, db.AppPostAddressPutParams{App: r.App, Address: r.Address, Person: person}); err != nil {
			return err
		}
		if _, err := q.AppPostsWhose(ctx, db.AppPostsWhoseParams{Person: person, App: r.App, Address: r.Address}); err != nil {
			return err
		}
		for _, x := range all {
			if err := d.o.Inbox.PostGone(ctx, q, r.App, x); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return appposts.AppPost{}, err
	}
	d.o.Inbox.PostsChanged(ctx)
	return d.Get(ctx, id)
}

func aPerson(id string) bool { return id != appposts.Owner && id != appposts.Unknown }

func (d *Desk) Mine(ctx context.Context, person, cursor string, limit int) (appposts.AppPostList, error) {
	c, ok := page.Parse(cursor)
	if !ok {
		return appposts.AppPostList{}, appposts.ErrInvalid
	}
	if !aPerson(person) {
		return appposts.AppPostList{}, appposts.ErrNotFound
	}
	limit = page.Limit(limit)
	rows, err := d.o.Store.Q.AppPostsForPerson(ctx, db.AppPostsForPersonParams{Person: person, BeforeAt: c.At, BeforeID: c.ID, Lim: int64(limit) + 1})
	if err != nil {
		return appposts.AppPostList{}, err
	}
	return d.listed(ctx, rows, limit, d.whole)
}

func (d *Desk) mine(ctx context.Context, person, id string) (db.AppPost, error) {
	if !aPerson(person) {
		return db.AppPost{}, appposts.ErrNotFound
	}
	return found(d.o.Store.Q.AppPostForPerson(ctx, db.AppPostForPersonParams{ID: id, Person: person}))
}

func (d *Desk) GetMine(ctx context.Context, person, id string) (appposts.AppPost, error) {
	r, err := d.mine(ctx, person, id)
	if err != nil {
		return appposts.AppPost{}, err
	}
	return d.whole(ctx, d.known(), r)
}

func (d *Desk) ReadMine(ctx context.Context, person, id string) error {
	if _, err := d.mine(ctx, person, id); err != nil {
		return err
	}
	_, err := d.o.Store.Q.AppPostRead(ctx, db.AppPostReadParams{Now: d.o.Now().Unix(), ID: id, Person: person})
	return err
}

func (d *Desk) DeleteMine(ctx context.Context, person, id string) error {
	r, err := d.mine(ctx, person, id)
	if err != nil {
		return err
	}
	return d.delete(ctx, r)
}

// SeenPosts is a row of the Inbox the owner read.
func (d *Desk) SeenPosts(ctx context.Context, p inbox.InboxPosts) error {
	now := d.o.Now().Unix()
	if p.Post != "" {
		_, err := d.o.Store.Q.AppPostRead(ctx, db.AppPostReadParams{Now: now, ID: p.Post, Person: appposts.Owner})
		return err
	}
	from, until, err := d.dayNamed(ctx, p.Day)
	if err != nil {
		return err
	}
	_, err = d.o.Store.Q.AppPostsRead(ctx, db.AppPostsReadParams{Now: now, App: p.App, FromAt: from.Unix(), UntilAt: until.Unix()})
	return err
}

func (d *Desk) MutePosts(ctx context.Context, app string) error {
	return d.o.Store.Tx(ctx, func(q *db.Queries) error {
		_, readers, err := chosen(ctx, q, app)
		if err != nil {
			return err
		}
		return choose(ctx, q, app, appposts.Off, readers)
	})
}

// Run deletes what is too old, now and then.
func (d *Desk) Run(ctx context.Context) {
	t := time.NewTicker(tidyEvery)
	defer t.Stop()
	for {
		if err := d.Tidy(ctx); err != nil && ctx.Err() == nil {
			d.o.Log.Warn("old messages of apps are still there", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (d *Desk) Tidy(ctx context.Context) error {
	now := d.o.Now()
	all, strangers := now.Add(-keepFor), now.Add(-keepStrangers)
	return d.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.AppPostsOld(ctx, db.AppPostsOldParams{Before: all.Unix(), UnknownBefore: strangers.Unix()}); err != nil {
			return err
		}
		if _, err := q.AppPostCountsOld(ctx, hourOf(all)); err != nil {
			return err
		}
		return d.o.Inbox.PostsOld(ctx, q, all, strangers)
	})
}
