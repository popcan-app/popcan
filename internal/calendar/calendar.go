package calendar

import (
	"context"
	"database/sql"
	"errors"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ical"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound    = errors.New("calendar: not found")
	ErrInvalid     = errors.New("calendar: invalid event")
	ErrFull        = errors.New("calendar: too many events")
	ErrUnavailable = errors.New("calendar: phone sync is not available")
	ErrNotOnDevice = errors.New("calendar: the event is not on the phone")
	ErrAsleep      = errors.New("calendar: the phone is not running")
	ErrNoApp       = errors.New("calendar: the phone has no calendar app")
	ErrOpenFailed  = errors.New("calendar: the phone could not open the event")
)

const (
	MaxEvents    = 50000
	MaxRange     = 400 * 24 * time.Hour
	maxOccur     = 2000
	maxRecurring = 1000
	idPrefix     = "ev_"
	defaultCal   = "Popcan"
	bookedUID    = "booking:"
)

var tones = []string{"primary", "agent", "ok", "warn", "brand", "danger"}

func toneOf(name string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return tones[h.Sum32()%uint32(len(tones))]
}

type CalendarInput struct {
	Calendar string `json:"calendar,omitempty" maxLength:"100"`
	Title    string `json:"title" maxLength:"500"`
	Location string `json:"location,omitempty" maxLength:"500"`
	Note     string `json:"note,omitempty" maxLength:"4000"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	AllDay   bool   `json:"allDay,omitempty"`
	RRule    string `json:"rrule,omitempty" maxLength:"300"`
	Zone     string `json:"zone,omitempty" maxLength:"64" doc:"IANA time zone in which a repeating event keeps its time of day; UTC when missing"`
}

type CalendarEventItem struct {
	ID       string `json:"id"`
	EventID  string `json:"eventId"`
	Calendar string `json:"calendar"`
	Tone     string `json:"tone"`
	Title    string `json:"title"`
	Location string `json:"location,omitempty"`
	Note     string `json:"note,omitempty"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	AllDay   bool   `json:"allDay"`
	RRule    string `json:"rrule,omitempty"`
	Zone     string `json:"zone,omitempty"`
	Source   string `json:"source" enum:"local,import,device"`
	Booked   bool   `json:"booked,omitempty" doc:"Somebody booked this time; its texts may be a stranger's"`
	OnDevice bool   `json:"onDevice"`
}

type CalendarRange struct {
	Events    []CalendarEventItem `json:"events"`
	Truncated bool                `json:"truncated"`
}

type CalendarSource struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
	Tone   string `json:"tone"`
	Count  int    `json:"count"`
}

type CalendarImportResult struct {
	Calendar string `json:"calendar"`
	Added    int    `json:"added"`
	Updated  int    `json:"updated"`
}

type CalendarSyncResult struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
}

type DeviceEvent struct {
	ical.Event
	LocalID string
}

type DeviceCalendar struct {
	Name   string
	Events []DeviceEvent
}

type Sync interface {
	Pull(ctx context.Context) ([]DeviceCalendar, error)
}

type Opener interface {
	Open(ctx context.Context, localID string) error
}

type Service struct {
	st     *store.Store
	now    func() time.Time
	zones  ical.Zones
	sync   Sync
	opener Opener
	// reading holds one place, so that callers that come together share a read of the phone.
	reading chan struct{}
	reads   atomic.Uint64
}

func New(st *store.Store, now func() time.Time, zones ical.Zones) *Service {
	return &Service{st: st, now: now, zones: zones, reading: make(chan struct{}, 1)}
}

// Reader is a Sync that tells a phone whose calendar could not be read from one with nothing in it.
type Reader interface {
	Read(ctx context.Context) ([]DeviceCalendar, error)
}

func (s *Service) SetSync(sy Sync) { s.sync = sy }

func (s *Service) SetOpener(o Opener) { s.opener = o }

// location is where an event keeps its time of day. Days have no zone.
func (s *Service) location(name string, allDay bool) *time.Location {
	if name == "" || name == "Local" || allDay || s.zones == nil {
		return time.UTC
	}
	z, err := s.zones(name)
	if err != nil {
		return time.UTC
	}
	return z
}

func (s *Service) clean(in CalendarInput) (CalendarInput, error) {
	in.Calendar = textcap.Line(in.Calendar, 100)
	if in.Calendar == "" {
		in.Calendar = defaultCal
	}
	in.Title = textcap.Line(in.Title, 500)
	in.Location = textcap.Line(in.Location, 500)
	in.Note = textcap.Clean(in.Note, 4000)
	in.RRule = strings.ToUpper(strings.TrimSpace(in.RRule))
	if in.Title == "" || in.End < in.Start || time.Duration(in.End-in.Start)*time.Second > MaxRange || in.Start < -2208988800 || in.Start > 7258118400 {
		return in, ErrInvalid
	}
	if in.RRule != "" {
		if _, err := ical.ParseRule(in.RRule); err != nil {
			return in, ErrInvalid
		}
	}
	in.Zone = textcap.Line(in.Zone, 64)
	if in.AllDay || in.Zone != "" && s.location(in.Zone, false) == time.UTC {
		in.Zone = ""
	}
	return in, nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func toItem(r db.CalendarEvent) CalendarEventItem {
	return CalendarEventItem{ID: r.ID, EventID: r.ID, Calendar: r.Calendar, Tone: toneOf(r.Calendar), Title: r.Title, Location: r.Location, Note: r.Note, Start: r.StartsAt, End: r.EndsAt, AllDay: r.AllDay == 1, RRule: r.Rrule, Zone: r.Zone, Source: r.Source, Booked: r.Source == "local" && strings.HasPrefix(r.Uid, bookedUID), OnDevice: r.Source == "device" && r.LocalID != ""}
}

func (s *Service) insert(ctx context.Context, q *db.Queries, in CalendarInput, uid, source, device string) (string, error) {
	n, err := q.EventCount(ctx)
	if err != nil {
		return "", err
	}
	if n >= MaxEvents {
		return "", ErrFull
	}
	id := ids.New(idPrefix)
	at := s.now().Unix()
	return id, q.EventInsert(ctx, db.EventInsertParams{ID: id, Calendar: in.Calendar, Title: in.Title, Location: in.Location, Note: in.Note, StartsAt: in.Start, EndsAt: in.End, AllDay: b2i(in.AllDay), Rrule: in.RRule, Zone: in.Zone, Uid: uid, Source: source, Device: device, CreatedAt: at, UpdatedAt: at})
}

func (s *Service) update(ctx context.Context, q *db.Queries, id string, in CalendarInput) error {
	return q.EventUpdate(ctx, db.EventUpdateParams{Calendar: in.Calendar, Title: in.Title, Location: in.Location, Note: in.Note, StartsAt: in.Start, EndsAt: in.End, AllDay: b2i(in.AllDay), Rrule: in.RRule, Zone: in.Zone, UpdatedAt: s.now().Unix(), ID: id})
}

func (s *Service) Create(ctx context.Context, in CalendarInput) (CalendarEventItem, error) {
	in, err := s.clean(in)
	if err != nil {
		return CalendarEventItem{}, err
	}
	id, err := s.insert(ctx, s.st.Q, in, "", "local", "")
	if err != nil {
		return CalendarEventItem{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) Get(ctx context.Context, id string) (CalendarEventItem, error) {
	if !ids.Valid(id, idPrefix) {
		return CalendarEventItem{}, ErrNotFound
	}
	r, err := s.st.Q.EventGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return CalendarEventItem{}, ErrNotFound
	}
	if err != nil {
		return CalendarEventItem{}, err
	}
	return toItem(r), nil
}

func (s *Service) Update(ctx context.Context, id string, in CalendarInput) (CalendarEventItem, error) {
	cur, err := s.Get(ctx, id)
	if err != nil {
		return CalendarEventItem{}, err
	}
	if cur.Source == "device" {
		return CalendarEventItem{}, ErrInvalid
	}
	in, err = s.clean(in)
	if err != nil {
		return CalendarEventItem{}, err
	}
	if err := s.update(ctx, s.st.Q, id, in); err != nil {
		return CalendarEventItem{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	return s.st.Q.EventDelete(ctx, id)
}

func (s *Service) Range(ctx context.Context, from, to int64) (CalendarRange, error) {
	return s.rangeOf(ctx, s.st.Q, from, to)
}

func (s *Service) rangeOf(ctx context.Context, q *db.Queries, from, to int64) (CalendarRange, error) {
	if to <= from || time.Duration(to-from)*time.Second > MaxRange {
		return CalendarRange{}, ErrInvalid
	}
	res := CalendarRange{Events: []CalendarEventItem{}}
	rows, err := q.EventRange(ctx, db.EventRangeParams{Until: to, Since: from, Lim: maxOccur + 1})
	if err != nil {
		return CalendarRange{}, err
	}
	for _, r := range rows {
		res.Events = append(res.Events, toItem(r))
	}
	rec, err := q.EventRecurring(ctx, db.EventRecurringParams{Until: to, Lim: maxRecurring + 1})
	if err != nil {
		return CalendarRange{}, err
	}
	if len(rows) > maxOccur || len(rec) > maxRecurring {
		res.Truncated = true
	}
	fromT, toT := time.Unix(from, 0).UTC(), time.Unix(to, 0).UTC()
	for _, r := range rec[:min(len(rec), maxRecurring)] {
		rule, err := ical.ParseRule(r.Rrule)
		if err != nil {
			continue
		}
		base := toItem(r)
		dur := time.Duration(r.EndsAt-r.StartsAt) * time.Second
		for _, o := range rule.Occurrences(time.Unix(r.StartsAt, 0).In(s.location(r.Zone, r.AllDay == 1)), fromT, toT, dur, maxOccur) {
			it := base
			it.Start = o.Unix()
			it.End = o.Add(dur).Unix()
			it.ID = r.ID + "@" + strconv.FormatInt(it.Start, 10)
			res.Events = append(res.Events, it)
		}
	}
	slices.SortFunc(res.Events, func(a, b CalendarEventItem) int {
		if a.Start != b.Start {
			return int(a.Start - b.Start)
		}
		return strings.Compare(a.ID, b.ID)
	})
	if len(res.Events) > maxOccur {
		res.Events = res.Events[:maxOccur]
		res.Truncated = true
	}
	return res, nil
}

func (s *Service) Sources(ctx context.Context) ([]CalendarSource, error) {
	rows, err := s.st.Q.EventCalendars(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CalendarSource, 0, len(rows))
	for _, r := range rows {
		out = append(out, CalendarSource{ID: r.Source + ":" + r.Calendar, Name: r.Calendar, Source: r.Source, Tone: toneOf(r.Calendar), Count: int(r.N)})
	}
	return out, nil
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if s.sync != nil {
				_, _ = s.SyncNow(ctx)
			}
		}
	}
}

func (s *Service) Count(ctx context.Context) int {
	n, _ := s.st.Q.EventCount(ctx)
	return int(n)
}

func fromEvent(e ical.Event, calendar string) CalendarInput {
	return CalendarInput{Calendar: calendar, Title: e.Title, Location: e.Location, Note: e.Note, Start: e.Start.Unix(), End: e.End.Unix(), AllDay: e.AllDay, RRule: e.RRule, Zone: e.Zone}
}

func eventUID(e ical.Event) string {
	if e.UID != "" {
		return e.UID
	}
	return "t:" + strconv.FormatInt(e.Start.Unix(), 10) + ":" + textcap.Line(e.Title, 100)
}

func same(r db.CalendarEvent, in CalendarInput) bool {
	return in == CalendarInput{Calendar: r.Calendar, Title: r.Title, Location: r.Location, Note: r.Note, Start: r.StartsAt, End: r.EndsAt, AllDay: r.AllDay == 1, RRule: r.Rrule, Zone: r.Zone}
}

func (s *Service) upsert(ctx context.Context, q *db.Queries, e ical.Event, calendar, source, device string) (string, bool, error) {
	in, cerr := s.clean(fromEvent(e, calendar))
	if cerr != nil {
		return "", false, nil //nolint:nilerr // an invalid entry is skipped, not an error
	}
	uid := eventUID(e)
	cur, err := q.EventByUID(ctx, db.EventByUIDParams{Source: source, Device: device, Uid: uid})
	if err == nil {
		return cur.ID, false, s.update(ctx, q, cur.ID, in)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	id, err := s.insert(ctx, q, in, uid, source, device)
	return id, true, err
}

func (s *Service) Import(ctx context.Context, ics []byte, calendar string) (CalendarImportResult, error) {
	cal, err := ical.Parse(ics, s.zones)
	if err != nil {
		return CalendarImportResult{}, err
	}
	name := textcap.Line(calendar, 100)
	if name == "" {
		name = cal.Name
	}
	if name == "" {
		name = "Imported"
	}
	res := CalendarImportResult{Calendar: name}
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		for _, e := range cal.Events {
			id, added, err := s.upsert(ctx, q, e, name, "import", "")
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
	return res, err
}

func (s *Service) Export(ctx context.Context) ([]byte, error) {
	rows, err := s.st.Q.EventAll(ctx, MaxEvents)
	if err != nil {
		return nil, err
	}
	cal := ical.Calendar{Name: "Popcan"}
	for _, r := range rows {
		cal.Events = append(cal.Events, ical.Event{UID: r.ID + "@popcan", Title: r.Title, Location: r.Location, Note: r.Note, Start: time.Unix(r.StartsAt, 0).UTC(), End: time.Unix(r.EndsAt, 0).UTC(), AllDay: r.AllDay == 1, RRule: r.Rrule, Zone: r.Zone})
	}
	return ical.Encode(cal, s.zones), nil
}

func (s *Service) SyncNow(ctx context.Context) (CalendarSyncResult, error) {
	if s.sync == nil {
		return CalendarSyncResult{}, ErrUnavailable
	}
	leave, err := s.enter(ctx)
	if err != nil {
		return CalendarSyncResult{}, err
	}
	defer leave()
	cals, err := s.sync.Pull(ctx)
	if err != nil {
		return CalendarSyncResult{}, ErrUnavailable
	}
	return s.mirror(ctx, cals)
}

func (s *Service) mirror(ctx context.Context, cals []DeviceCalendar) (CalendarSyncResult, error) {
	if len(cals) == 0 {
		return CalendarSyncResult{}, nil
	}
	slices.SortFunc(cals, func(a, b DeviceCalendar) int {
		return strings.Compare(a.Name, b.Name)
	})
	var res CalendarSyncResult
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		old, err := q.EventsOfDevice(ctx, fleet.PhoneID)
		if err != nil {
			return err
		}
		have := make(map[string]db.CalendarEvent, len(old))
		for _, r := range old {
			have[r.Uid] = r
		}
		seen := map[string]bool{}
		for _, c := range cals {
			name := textcap.Line(c.Name, 100)
			if name == "" {
				name = "Phone"
			}
			for _, e := range c.Events[:min(len(c.Events), MaxEvents)] {
				in, cerr := s.clean(keepable(fromEvent(e.Event, name)))
				if cerr != nil {
					continue
				}
				uid, ref := eventUID(e.Event), localRef(e.LocalID)
				if seen[uid] {
					continue
				}
				seen[uid] = true
				cur, known := have[uid]
				if known && same(cur, in) && cur.LocalID == ref {
					continue
				}
				id := cur.ID
				if known {
					err = s.update(ctx, q, id, in)
					res.Updated++
				} else {
					id, err = s.insert(ctx, q, in, uid, "device", fleet.PhoneID)
					res.Added++
				}
				if err != nil {
					return err
				}
				if err := q.EventSetDeviceRef(ctx, db.EventSetDeviceRefParams{DeviceName: "", LocalID: ref, ID: id}); err != nil {
					return err
				}
			}
		}
		for _, r := range old {
			if !seen[r.Uid] {
				if err := q.EventDelete(ctx, r.ID); err != nil {
					return err
				}
				res.Removed++
			}
		}
		return nil
	})
	return res, err
}

// keepable keeps the time of an event taken whose title or, for a whole day, end is missing, or whose rule Popcan cannot expand; of the latter only the first time.
func keepable(in CalendarInput) CalendarInput {
	if textcap.Line(in.Title, 500) == "" {
		in.Title = "Event"
	}
	if in.AllDay && in.End == in.Start {
		in.End += 24 * 3600
	}
	if _, err := ical.ParseRule(in.RRule); err != nil {
		in.RRule = ""
	}
	return in
}

func localRef(id string) string {
	if id == "" || len(id) > 19 {
		return ""
	}
	if _, err := strconv.ParseUint(id, 10, 63); err != nil {
		return ""
	}
	return id
}

func (s *Service) OpenOnDevice(ctx context.Context, id string) error {
	if base, _, ok := strings.Cut(id, "@"); ok {
		id = base
	}
	if !ids.Valid(id, idPrefix) {
		return ErrNotFound
	}
	r, err := s.st.Q.EventGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if r.Source != "device" || localRef(r.LocalID) == "" {
		return ErrNotOnDevice
	}
	if s.opener == nil {
		return ErrUnavailable
	}
	return s.opener.Open(ctx, r.LocalID)
}
