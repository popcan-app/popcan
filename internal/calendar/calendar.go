package calendar

import (
	"context"
	"database/sql"
	"errors"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"time"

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
	ErrUnavailable = errors.New("calendar: device sync is not available")
	ErrNotOnDevice = errors.New("calendar: the event is not on a device")
	ErrAsleep      = errors.New("calendar: the device is not running")
	ErrNoApp       = errors.New("calendar: the device has no calendar app")
	ErrOpenFailed  = errors.New("calendar: the device could not open the event")
)

const (
	MaxEvents    = 50000
	MaxRange     = 400 * 24 * time.Hour
	maxOccur     = 2000
	maxRecurring = 1000
	idPrefix     = "ev_"
	defaultCal   = "Popcan"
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
}

type CalendarEventItem struct {
	ID         string `json:"id"`
	EventID    string `json:"eventId"`
	Calendar   string `json:"calendar"`
	Tone       string `json:"tone"`
	Title      string `json:"title"`
	Location   string `json:"location,omitempty"`
	Note       string `json:"note,omitempty"`
	Start      int64  `json:"start"`
	End        int64  `json:"end"`
	AllDay     bool   `json:"allDay"`
	RRule      string `json:"rrule,omitempty"`
	Source     string `json:"source" enum:"local,import,device"`
	Device     string `json:"device,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	OnDevice   bool   `json:"onDevice"`
}

type CalendarRange struct {
	Events    []CalendarEventItem `json:"events"`
	Truncated bool                `json:"truncated"`
}

type CalendarSource struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Source     string `json:"source"`
	Device     string `json:"device,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	Tone       string `json:"tone"`
	Count      int    `json:"count"`
}

type CalendarImportResult struct {
	Calendar string `json:"calendar"`
	Added    int    `json:"added"`
	Updated  int    `json:"updated"`
}

type CalendarSyncResult struct {
	Devices int `json:"devices"`
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
}

type DeviceEvent struct {
	ical.Event
	LocalID string
}

type DeviceCalendar struct {
	Device     string
	DeviceName string
	Name       string
	Events     []DeviceEvent
}

type Sync interface {
	Pull(ctx context.Context) ([]DeviceCalendar, error)
}

type Opener interface {
	Open(ctx context.Context, device, localID string) error
}

type Service struct {
	st     *store.Store
	now    func() time.Time
	zones  ical.Zones
	sync   Sync
	opener Opener
}

func New(st *store.Store, now func() time.Time, zones ical.Zones) *Service {
	return &Service{st: st, now: now, zones: zones}
}

func (s *Service) SetSync(sy Sync) { s.sync = sy }

func (s *Service) SetOpener(o Opener) { s.opener = o }

func clean(in CalendarInput) (CalendarInput, error) {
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
	return in, nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func toItem(r db.CalendarEvent) CalendarEventItem {
	return CalendarEventItem{ID: r.ID, EventID: r.ID, Calendar: r.Calendar, Tone: toneOf(r.Calendar), Title: r.Title, Location: r.Location, Note: r.Note, Start: r.StartsAt, End: r.EndsAt, AllDay: r.AllDay == 1, RRule: r.Rrule, Source: r.Source, Device: r.Device, DeviceName: r.DeviceName, OnDevice: r.Source == "device" && r.LocalID != ""}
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
	return id, q.EventInsert(ctx, db.EventInsertParams{ID: id, Calendar: in.Calendar, Title: in.Title, Location: in.Location, Note: in.Note, StartsAt: in.Start, EndsAt: in.End, AllDay: b2i(in.AllDay), Rrule: in.RRule, Uid: uid, Source: source, Device: device, CreatedAt: at, UpdatedAt: at})
}

func (s *Service) update(ctx context.Context, q *db.Queries, id string, in CalendarInput) error {
	return q.EventUpdate(ctx, db.EventUpdateParams{Calendar: in.Calendar, Title: in.Title, Location: in.Location, Note: in.Note, StartsAt: in.Start, EndsAt: in.End, AllDay: b2i(in.AllDay), Rrule: in.RRule, UpdatedAt: s.now().Unix(), ID: id})
}

func (s *Service) Create(ctx context.Context, in CalendarInput) (CalendarEventItem, error) {
	in, err := clean(in)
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
	in, err = clean(in)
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
	if to <= from || time.Duration(to-from)*time.Second > MaxRange {
		return CalendarRange{}, ErrInvalid
	}
	res := CalendarRange{Events: []CalendarEventItem{}}
	rows, err := s.st.Q.EventRange(ctx, db.EventRangeParams{Until: to, Since: from, Lim: maxOccur + 1})
	if err != nil {
		return CalendarRange{}, err
	}
	for _, r := range rows {
		res.Events = append(res.Events, toItem(r))
	}
	rec, err := s.st.Q.EventRecurring(ctx, db.EventRecurringParams{Until: to, Lim: maxRecurring + 1})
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
		for _, o := range rule.Occurrences(time.Unix(r.StartsAt, 0).UTC(), fromT, toT, dur, maxOccur) {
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
		out = append(out, CalendarSource{ID: r.Source + ":" + r.Device + ":" + r.Calendar, Name: r.Calendar, Source: r.Source, Device: r.Device, DeviceName: r.DeviceName, Tone: toneOf(r.Calendar), Count: int(r.N)})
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
	return CalendarInput{Calendar: calendar, Title: e.Title, Location: e.Location, Note: e.Note, Start: e.Start.Unix(), End: e.End.Unix(), AllDay: e.AllDay, RRule: e.RRule}
}

func eventUID(e ical.Event) string {
	if e.UID != "" {
		return e.UID
	}
	return "t:" + strconv.FormatInt(e.Start.Unix(), 10) + ":" + textcap.Line(e.Title, 100)
}

func (s *Service) upsert(ctx context.Context, q *db.Queries, e ical.Event, calendar, source, device string) (string, bool, error) {
	in, cerr := clean(fromEvent(e, calendar))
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
		cal.Events = append(cal.Events, ical.Event{UID: r.ID + "@popcan", Title: r.Title, Location: r.Location, Note: r.Note, Start: time.Unix(r.StartsAt, 0).UTC(), End: time.Unix(r.EndsAt, 0).UTC(), AllDay: r.AllDay == 1, RRule: r.Rrule})
	}
	return ical.Encode(cal), nil
}

func (s *Service) SyncNow(ctx context.Context) (CalendarSyncResult, error) {
	if s.sync == nil {
		return CalendarSyncResult{}, ErrUnavailable
	}
	cals, err := s.sync.Pull(ctx)
	if err != nil {
		return CalendarSyncResult{}, ErrUnavailable
	}
	slices.SortFunc(cals, func(a, b DeviceCalendar) int {
		if c := strings.Compare(a.Device, b.Device); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	var res CalendarSyncResult
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		seen := map[string]map[string]bool{}
		for _, c := range cals {
			device := textcap.Line(c.Device, 100)
			if device == "" {
				continue
			}
			if seen[device] == nil {
				seen[device] = map[string]bool{}
				res.Devices++
			}
			deviceName := textcap.Line(c.DeviceName, 100)
			name := textcap.Line(c.Name, 100)
			if name == "" {
				name = device
			}
			for i, e := range c.Events {
				if i >= MaxEvents {
					break
				}
				id, added, err := s.upsert(ctx, q, e.Event, name, "device", device)
				if err != nil {
					return err
				}
				if id == "" {
					continue
				}
				if err := q.EventSetDeviceRef(ctx, db.EventSetDeviceRefParams{DeviceName: deviceName, LocalID: localRef(e.LocalID), ID: id}); err != nil {
					return err
				}
				seen[device][id] = true
				if added {
					res.Added++
				} else {
					res.Updated++
				}
			}
		}
		devices := make([]string, 0, len(seen))
		for d := range seen {
			devices = append(devices, d)
		}
		slices.Sort(devices)
		for _, d := range devices {
			old, err := q.EventDeviceIDs(ctx, d)
			if err != nil {
				return err
			}
			for _, o := range old {
				if !seen[d][o.ID] {
					if err := q.EventDelete(ctx, o.ID); err != nil {
						return err
					}
					res.Removed++
				}
			}
		}
		return nil
	})
	return res, err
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
	if r.Source != "device" || r.Device == "" || localRef(r.LocalID) == "" {
		return ErrNotOnDevice
	}
	if s.opener == nil {
		return ErrUnavailable
	}
	return s.opener.Open(ctx, r.Device, r.LocalID)
}
