package calendar

import (
	"context"
	"errors"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/ical"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound    = errors.New("calendar: not found")
	ErrInvalid     = errors.New("calendar: invalid event")
	ErrFull        = errors.New("calendar: too many events")
	ErrChanged     = errors.New("calendar: the event was changed meanwhile")
	ErrUnavailable = errors.New("calendar: phone sync is not available")
	ErrNotOnDevice = errors.New("calendar: the event is not on the phone")
	ErrAsleep      = errors.New("calendar: the phone is not running")
	ErrNoApp       = errors.New("calendar: the phone has no calendar app")
	ErrOldPhone    = errors.New("calendar: the phone cannot list its calendars")
	ErrOpenFailed  = errors.New("calendar: the phone could not open the event")
)

const (
	MaxEvents = 50000
	// MaxBytes is what all events may take together as they were written, MaxTimes how many single times their series may have.
	MaxBytes     = 64 << 20
	MaxTimes     = 100_000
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

type CalendarAlarm struct {
	At      int64 `json:"at,omitempty" doc:"The moment, when it is not told from the event"`
	Before  int64 `json:"before,omitempty" doc:"Seconds before the start, less than 0 after it"`
	FromEnd bool  `json:"fromEnd,omitempty" doc:"Counted from the end instead of the start"`
	Email   bool  `json:"email,omitempty"`
}

type CalendarPerson struct {
	Name      string `json:"name,omitempty"`
	Address   string `json:"address,omitempty"`
	Organizer bool   `json:"organizer,omitempty"`
	Optional  bool   `json:"optional,omitempty"`
	Answer    string `json:"answer,omitempty" enum:"yes,no,maybe,waiting"`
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
	Free     bool   `json:"free,omitempty" doc:"It does not take its time"`
	Booked   bool   `json:"booked,omitempty" doc:"Somebody booked this time; its texts may be a stranger's"`
	OnDevice bool   `json:"onDevice"`
	Repeats  bool   `json:"repeats,omitempty" doc:"There are more times of it; id is this one and eventId all of them"`
	Changed  bool   `json:"changed,omitempty" doc:"This one time differs from the others"`
	Odd      bool   `json:"odd,omitempty" doc:"It repeats in a way Popcan cannot work out; only the times it knows are here"`
	ETag     string `json:"etag,omitempty" doc:"Another one after every change of the event; the same for all its times"`
	// The rest is only in the answer about one event.
	Cancelled  bool             `json:"cancelled,omitempty"`
	Alarms     []CalendarAlarm  `json:"alarms,omitempty" doc:"Only when one event is asked for"`
	People     []CalendarPerson `json:"people,omitempty" doc:"Only when one event is asked for"`
	MorePeople int              `json:"morePeople,omitempty"`
}

// CalendarChange is what an event becomes.
type CalendarChange struct {
	CalendarInput
	ETag string `json:"etag,omitempty" maxLength:"100" doc:"The change is refused when the event has another one by now"`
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
	Skipped  int    `json:"skipped" doc:"Entries that could not be taken, such as tasks or events without a start"`
}

type CalendarSyncResult struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
}

type Opener interface {
	Open(ctx context.Context, localID string) error
}

type Service struct {
	st     *store.Store
	now    func() time.Time
	zones  ical.Zones
	opener Opener

	mu    sync.Mutex
	sync  Sync
	began time.Time
	// phoneGap is why the last read failed for good, readAt when the last good one began.
	phoneGap string
	readAt   time.Time
	// crowded holds how many seconds ahead whoever offers times wanted to look when that was more than one look can hold.
	crowded map[string]int64

	// reading holds one place, so that callers that come together share a read of the phone.
	reading chan struct{}
	reads   atomic.Uint64
}

func New(st *store.Store, now func() time.Time, zones ical.Zones) *Service {
	return &Service{st: st, now: now, zones: zones, reading: make(chan struct{}, 1), crowded: map[string]int64{}}
}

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
	return CalendarEventItem{ID: r.ID, EventID: r.ID, Calendar: r.Calendar, Tone: toneOf(r.Calendar), Title: r.Title, Location: r.Location, Note: r.Note, Start: r.StartsAt, End: r.EndsAt, AllDay: r.AllDay == 1, RRule: r.Rrule, Zone: r.Zone, Source: r.Source, Free: r.Free == 1, Booked: r.Source == "local" && strings.HasPrefix(r.Uid, bookedUID), OnDevice: r.Source == "device" && r.LocalID != "", Repeats: r.Rrule != "" || r.Listed == 1, Odd: r.Odd == 1, ETag: r.Etag}
}

// overAt is a moment by which a series has ended, or 0 when that is not known.
func (s *Service) overAt(in CalendarInput) int64 {
	rule, err := ical.ParseRule(in.RRule)
	if in.RRule == "" || err != nil {
		return 0
	}
	end, ok := rule.Ends(time.Unix(in.Start, 0).In(s.location(in.Zone, in.AllDay)), time.Duration(in.End-in.Start)*time.Second)
	if !ok {
		return 0
	}
	return max(end.Unix(), 1)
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
	single, err := q.EventTimesRange(ctx, db.EventTimesRangeParams{Until: to, Since: from, Lim: maxOccur + 1})
	if err != nil {
		return CalendarRange{}, err
	}
	for _, r := range single {
		res.Events = append(res.Events, timeItem(r.CalendarEvent, r.CalendarTime))
	}
	rec, err := q.EventRecurring(ctx, db.EventRecurringParams{Until: to, Since: from, Lim: maxRecurring + 1})
	if err != nil {
		return CalendarRange{}, err
	}
	if len(rows) > maxOccur || len(single) > maxOccur || len(rec) > maxRecurring {
		res.Truncated = true
	}
	fromT, toT := time.Unix(from, 0).UTC(), time.Unix(to, 0).UTC()
	for _, r := range rec[:min(len(rec), maxRecurring)] {
		rule, err := ical.ParseRule(r.Rrule)
		if err != nil {
			continue
		}
		base := toItem(r)
		skips := skipsOf(r.Skips)
		dur := time.Duration(r.EndsAt-r.StartsAt) * time.Second
		for _, o := range rule.Occurrences(time.Unix(r.StartsAt, 0).In(s.location(r.Zone, r.AllDay == 1)), fromT, toT, dur, maxOccur) {
			it := base
			if it.Start = o.Unix(); skips[it.Start] {
				continue
			}
			it.End = o.Add(dur).Unix()
			it.ID = timeID(r.ID, it.Start)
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
	r, _, err := row(ctx, s.st.Q, id)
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
