package calendar

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ical"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const ownUID = "@popcan"

// kept is an event as it goes into the store: its fields, and the object they were read from.
type kept struct {
	in          CalendarInput
	free        bool
	skips       string
	listed, odd bool
	// empty says that none of its times is left.
	empty bool
	times []ical.Time
	// raw is empty for an event of the phone, which has no object of its own.
	raw []byte
}

func (k kept) etag() string {
	b := k.raw
	if len(b) == 0 {
		b, _ = json.Marshal([]any{k.in, k.free, k.skips})
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

func (s *Service) keep(in CalendarInput, o *ical.Object) (kept, error) {
	k := kept{in: in, raw: o.Bytes()}
	if len(k.raw) > ical.MaxObject {
		return kept{}, ErrInvalid
	}
	// What cannot be read again would be lost, and stand in the way of every export.
	if o, err := ical.Open(k.raw, s.zones); err != nil || o.UID() == "" {
		return kept{}, ErrInvalid
	}
	series, err := o.Series()
	if err != nil {
		return kept{}, ErrInvalid
	}
	k.empty = series.Empty()
	k.free, k.skips, k.listed, k.odd, k.times = series.Free || series.Cancelled, skipsText(series.Skips), series.Listed, series.Odd, series.Times
	return k, nil
}

// room is what is left of the limits. It is read once for all that is written in one transaction.
type room struct{ events, bytes, times int64 }

func (s *Service) room(ctx context.Context, q *db.Queries) (*room, error) {
	var r room
	var err error
	if r.events, err = q.EventCount(ctx); err != nil {
		return nil, err
	}
	if r.bytes, err = q.EventObjectBytes(ctx); err != nil {
		return nil, err
	}
	r.times, err = q.EventTimesCount(ctx)
	return &r, err
}

func (r *room) take(events, bytes, times int) error {
	r.events, r.bytes, r.times = r.events+int64(events), r.bytes+int64(bytes), r.times+int64(times)
	if events > 0 && r.events > MaxEvents || bytes > 0 && r.bytes > MaxBytes || times > 0 && r.times > MaxTimes {
		return ErrFull
	}
	return nil
}

func eventOf(in CalendarInput, uid string, changed time.Time) ical.Event {
	return ical.Event{
		UID: uid, Title: in.Title, Location: in.Location, Note: in.Note, Start: time.Unix(in.Start, 0).UTC(), End: time.Unix(in.End, 0).UTC(),
		AllDay: in.AllDay, RRule: in.RRule, Zone: in.Zone, Changed: changed,
	}
}

func inputOf(r db.CalendarEvent) CalendarInput {
	return CalendarInput{Calendar: r.Calendar, Title: r.Title, Location: r.Location, Note: r.Note, Start: r.StartsAt, End: r.EndsAt, AllDay: r.AllDay == 1, RRule: r.Rrule, Zone: r.Zone}
}

func same(r db.CalendarEvent, in CalendarInput) bool { return in == inputOf(r) }

func (s *Service) insert(ctx context.Context, q *db.Queries, k kept, uid, source, device string, full *room) (string, error) {
	return s.insertAs(ctx, q, ids.New(idPrefix), k, uid, source, device, full)
}

func (s *Service) insertAs(ctx context.Context, q *db.Queries, id string, k kept, uid, source, device string, full *room) (string, error) {
	if err := full.take(1, len(k.raw), len(k.times)); err != nil {
		return "", err
	}
	in, at := k.in, s.now().Unix()
	err := q.EventInsert(ctx, db.EventInsertParams{
		ID: id, Calendar: in.Calendar, Title: in.Title, Location: in.Location, Note: in.Note, StartsAt: in.Start, EndsAt: in.End, AllDay: b2i(in.AllDay),
		Rrule: in.RRule, Zone: in.Zone, Uid: uid, Source: source, Device: device, CreatedAt: at, UpdatedAt: at, OverAt: s.overAt(in),
		Free: b2i(k.free), Skips: k.skips, Listed: b2i(k.listed), Odd: b2i(k.odd), Etag: k.etag(),
	})
	if err != nil {
		return "", err
	}
	return id, putObject(ctx, q, id, k)
}

func (s *Service) update(ctx context.Context, q *db.Queries, cur db.CalendarEvent, k kept, full *room) error {
	had, times := 0, int64(0)
	if len(k.raw) > 0 {
		old, err := q.EventObject(ctx, cur.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		had = len(old)
		if times, err = q.EventTimesClear(ctx, cur.ID); err != nil {
			return err
		}
	}
	if err := full.take(0, len(k.raw)-had, len(k.times)-int(times)); err != nil {
		return err
	}
	in := k.in
	err := q.EventUpdate(ctx, db.EventUpdateParams{
		Calendar: in.Calendar, Title: in.Title, Location: in.Location, Note: in.Note, StartsAt: in.Start, EndsAt: in.End, AllDay: b2i(in.AllDay),
		Rrule: in.RRule, Zone: in.Zone, UpdatedAt: s.now().Unix(), OverAt: s.overAt(in),
		Free: b2i(k.free), Skips: k.skips, Listed: b2i(k.listed), Odd: b2i(k.odd), Etag: k.etag(), ID: cur.ID,
	})
	if err != nil {
		return err
	}
	return putObject(ctx, q, cur.ID, k)
}

func putObject(ctx context.Context, q *db.Queries, id string, k kept) error {
	if len(k.raw) == 0 {
		return nil
	}
	if err := q.EventObjectPut(ctx, db.EventObjectPutParams{EventID: id, Raw: k.raw}); err != nil {
		return err
	}
	for _, t := range k.times {
		p := db.EventTimeAddParams{EventID: id, At: t.At.Unix(), StartsAt: t.Start.Unix(), EndsAt: t.End.Unix(), AllDay: b2i(t.AllDay), Free: b2i(t.Free), Changed: b2i(t.Changed)}
		if t.Changed {
			p.Title, p.Location, p.Note = t.Title, t.Location, t.Note
		}
		if err := q.EventTimeAdd(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// add writes an event Popcan makes itself.
func (s *Service) add(ctx context.Context, q *db.Queries, in CalendarInput, uid string, full *room) (string, error) {
	id := ids.New(idPrefix)
	k, err := s.keep(in, ical.New(eventOf(in, id+ownUID, s.now()), nil, s.zones))
	if err != nil {
		return "", err
	}
	return s.insertAs(ctx, q, id, k, uid, "local", "", full)
}

func (s *Service) Create(ctx context.Context, in CalendarInput) (CalendarEventItem, error) {
	in, err := s.clean(in)
	if err != nil {
		return CalendarEventItem{}, err
	}
	var id string
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		full, err := s.room(ctx, q)
		if err != nil {
			return err
		}
		id, err = s.add(ctx, q, in, "", full)
		return err
	})
	if err != nil {
		return CalendarEventItem{}, err
	}
	return s.Get(ctx, id)
}

func timeID(id string, at int64) string { return id + "@" + strconv.FormatInt(at, 10) }

// row finds an event by its id or by that of one of its times, which is then named by at.
func row(ctx context.Context, q *db.Queries, id string) (r db.CalendarEvent, at *int64, err error) {
	base, one, single := strings.Cut(id, "@")
	if !ids.Valid(base, idPrefix) {
		return r, nil, ErrNotFound
	}
	if single {
		n, err := strconv.ParseInt(one, 10, 64)
		if err != nil {
			return r, nil, ErrNotFound
		}
		at = &n
	}
	r, err = q.EventGet(ctx, base)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil, ErrNotFound
	}
	return r, at, err
}

func timeItem(r db.CalendarEvent, t db.CalendarTime) CalendarEventItem {
	it := toItem(r)
	it.ID, it.Start, it.End, it.AllDay, it.Free, it.Changed = timeID(r.ID, t.At), t.StartsAt, t.EndsAt, t.AllDay == 1, t.Free == 1, t.Changed == 1
	if it.Changed {
		it.Title, it.Location, it.Note = t.Title, t.Location, t.Note
	}
	return it
}

// oneTime is one time of a series, or ErrNotFound when the series does not have it.
func (s *Service) oneTime(ctx context.Context, q *db.Queries, r db.CalendarEvent, at int64) (CalendarEventItem, error) {
	t, err := q.EventTimeGet(ctx, db.EventTimeGetParams{EventID: r.ID, At: at})
	if err == nil {
		return timeItem(r, t), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CalendarEventItem{}, err
	}
	rule, err := ical.ParseRule(r.Rrule)
	if err != nil || at < r.StartsAt || skipsOf(r.Skips)[at] {
		return CalendarEventItem{}, ErrNotFound
	}
	start, when := time.Unix(r.StartsAt, 0).In(s.location(r.Zone, r.AllDay == 1)), time.Unix(at, 0).UTC()
	if len(rule.Occurrences(start, when.Add(-time.Second), when.Add(time.Second), 0, 1)) == 0 {
		return CalendarEventItem{}, ErrNotFound
	}
	it := toItem(r)
	it.ID, it.Start, it.End = timeID(r.ID, at), at, at+r.EndsAt-r.StartsAt
	return it, nil
}

func (s *Service) object(ctx context.Context, q *db.Queries, r db.CalendarEvent) (*ical.Object, error) {
	raw, err := q.EventObject(ctx, r.ID)
	if errors.Is(err, sql.ErrNoRows) {
		e := eventOf(inputOf(r), r.ID+ownUID, time.Unix(r.UpdatedAt, 0))
		e.Free = r.Free == 1
		var except []time.Time
		for at := range strings.FieldsSeq(r.Skips) {
			if n, err := strconv.ParseInt(at, 10, 64); err == nil {
				except = append(except, time.Unix(n, 0).UTC())
			}
		}
		return ical.New(e, except, s.zones), nil
	}
	if err != nil {
		return nil, err
	}
	o, err := ical.Open(raw, s.zones)
	if err != nil {
		return nil, fmt.Errorf("calendar: the object of %s: %w", r.ID, err)
	}
	return o, nil
}

// Object is an event with everything that came with it, as an iCalendar file of its own, and its ETag.
func (s *Service) Object(ctx context.Context, id string) (raw []byte, etag string, err error) {
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		r, at, err := row(ctx, q, id)
		if err != nil {
			return err
		}
		if at != nil {
			return ErrNotFound
		}
		o, err := s.object(ctx, q, r)
		if err != nil {
			return err
		}
		raw, etag = o.Bytes(), r.Etag
		if etag == "" {
			etag = kept{raw: raw}.etag()
		}
		return nil
	})
	return raw, etag, err
}

func (s *Service) Get(ctx context.Context, id string) (CalendarEventItem, error) {
	return s.get(ctx, s.st.Q, id)
}

func (s *Service) get(ctx context.Context, q *db.Queries, id string) (CalendarEventItem, error) {
	r, at, err := row(ctx, q, id)
	if err != nil {
		return CalendarEventItem{}, err
	}
	it := toItem(r)
	if at != nil {
		if it, err = s.oneTime(ctx, q, r, *at); err != nil {
			return CalendarEventItem{}, err
		}
	}
	if r.Source == "device" {
		return it, nil
	}
	o, err := s.object(ctx, q, r)
	if err != nil {
		return CalendarEventItem{}, err
	}
	var when *time.Time
	if at != nil {
		t := time.Unix(*at, 0)
		when = &t
	}
	d := o.Detail(when)
	it.Cancelled, it.MorePeople = d.Cancelled, d.More
	for _, a := range d.Alarms {
		c := CalendarAlarm{Before: int64(a.Before / time.Second), FromEnd: a.FromEnd, Email: a.Email}
		if !a.At.IsZero() {
			c.At = a.At.Unix()
		}
		it.Alarms = append(it.Alarms, c)
	}
	for _, p := range d.People {
		it.People = append(it.People, CalendarPerson(p))
	}
	return it, nil
}

// Update changes an event with every time it repeats, or one time of it when id names one.
func (s *Service) Update(ctx context.Context, id string, c CalendarChange) (CalendarEventItem, error) {
	in, err := s.clean(c.CalendarInput)
	if err != nil {
		return CalendarEventItem{}, err
	}
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		r, at, err := row(ctx, q, id)
		if err != nil {
			return err
		}
		if r.Source == "device" {
			return ErrInvalid
		}
		if c.ETag != "" && c.ETag != r.Etag {
			return ErrChanged
		}
		o, err := s.object(ctx, q, r)
		if err != nil {
			return err
		}
		old := inputOf(r)
		if at == nil {
			if in.RRule == old.RRule {
				in.RRule = ical.MoveEnd(in.RRule, time.Duration(in.Start-old.Start)*time.Second)
			}
			err = o.Set(eventOf(old, "", time.Time{}), eventOf(in, "", time.Time{}), s.now())
		} else {
			var one CalendarEventItem
			if one, err = s.oneTime(ctx, q, r, *at); err != nil {
				return err
			}
			if c.Calendar != "" && in.Calendar != r.Calendar || c.RRule != "" && in.RRule != r.Rrule {
				return ErrInvalid
			}
			was := CalendarInput{Title: one.Title, Location: one.Location, Note: one.Note, Start: one.Start, End: one.End, AllDay: one.AllDay}
			if !one.AllDay {
				was.Zone = r.Zone
			}
			if in.RRule = ""; in.Zone == "" && !in.AllDay {
				in.Zone = was.Zone
			}
			err = o.SetOne(time.Unix(*at, 0).UTC(), eventOf(was, "", time.Time{}), eventOf(in, "", time.Time{}), s.now())
			in = old
		}
		if err != nil {
			return ErrInvalid
		}
		k, err := s.keep(in, o)
		if err != nil {
			return err
		}
		return s.write(ctx, q, r, k)
	})
	if err != nil {
		return CalendarEventItem{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) write(ctx context.Context, q *db.Queries, r db.CalendarEvent, k kept) error {
	full, err := s.room(ctx, q)
	if err != nil {
		return err
	}
	return s.update(ctx, q, r, k, full)
}

// Delete takes an event away with every time it repeats, or one time of it when id names one.
func (s *Service) Delete(ctx context.Context, id string) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		r, at, err := row(ctx, q, id)
		if err != nil {
			return err
		}
		if at == nil {
			return q.EventDelete(ctx, r.ID)
		}
		if r.Source == "device" {
			return ErrInvalid
		}
		if _, err := s.oneTime(ctx, q, r, *at); err != nil {
			return err
		}
		o, err := s.object(ctx, q, r)
		if err != nil {
			return err
		}
		if !o.Cut(time.Unix(*at, 0).UTC(), s.now()) {
			return q.EventDelete(ctx, r.ID)
		}
		k, err := s.keep(inputOf(r), o)
		if err != nil {
			return err
		}
		if k.empty {
			return q.EventDelete(ctx, r.ID)
		}
		return s.write(ctx, q, r, k)
	})
}

// known finds the event an imported one replaces: the same one imported before, or an event of Popcan that comes back from a file.
func (s *Service) known(ctx context.Context, q *db.Queries, uid string) (db.CalendarEvent, error) {
	if id, own := strings.CutSuffix(uid, ownUID); own && ids.Valid(id, idPrefix) {
		if r, err := q.EventGet(ctx, id); !errors.Is(err, sql.ErrNoRows) && (err != nil || r.Source == "local") {
			return r, err
		}
	}
	return q.EventByUID(ctx, db.EventByUIDParams{Source: "import", Device: "", Uid: uid})
}

func (s *Service) take(ctx context.Context, q *db.Queries, o *ical.Object, calendar string, full *room, res *CalendarImportResult) error {
	series, err := o.Series()
	if err != nil {
		res.Skipped++
		return nil //nolint:nilerr // an invalid entry is skipped, not an error
	}
	in, err := s.clean(fromEvent(series.Event, calendar))
	if err != nil {
		res.Skipped++
		return nil //nolint:nilerr // an invalid entry is skipped, not an error
	}
	cur, err := s.known(ctx, q, o.UID())
	found := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if found && cur.Source == "local" {
		in.Calendar = cur.Calendar
	}
	if found && o.Lone() {
		whole, err := s.object(ctx, q, cur)
		if err != nil {
			return err
		}
		if !whole.Lone() {
			whole.Add(o)
			in, o = inputOf(cur), whole
		}
	}
	k, err := s.keep(in, o)
	if err != nil {
		res.Skipped++
		return nil //nolint:nilerr // an invalid entry is skipped, not an error
	}
	if !found {
		res.Added++
		_, err = s.insert(ctx, q, k, o.UID(), "import", "", full)
		return err
	}
	res.Updated++
	if cur.Etag == k.etag() && same(cur, in) {
		return nil
	}
	return s.update(ctx, q, cur, k, full)
}

func (s *Service) Import(ctx context.Context, ics []byte, calendar string) (CalendarImportResult, error) {
	f, err := ical.Read(ics, s.zones, MaxBytes)
	if err != nil {
		return CalendarImportResult{}, err
	}
	name := textcap.Line(calendar, 100)
	if name == "" {
		name = f.Name
	}
	if name == "" {
		name = "Imported"
	}
	var res CalendarImportResult
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		res = CalendarImportResult{Calendar: name, Skipped: f.Skipped}
		full, err := s.room(ctx, q)
		if err != nil {
			return err
		}
		for _, o := range f.Objects {
			if err := s.take(ctx, q, o, name, full, &res); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

func (s *Service) Export(ctx context.Context) ([]byte, error) {
	all, err := s.st.Q.EventIDs(ctx, MaxEvents)
	if err != nil {
		return nil, err
	}
	var j ical.Join
	for _, id := range all {
		r, err := s.st.Q.EventGet(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		o, err := s.object(ctx, s.st.Q, r)
		if err != nil {
			return nil, err
		}
		j.Add(o)
	}
	return j.Bytes("Popcan"), nil
}
