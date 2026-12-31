package calendar

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ical"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// Why what the phone's calendars hold is not known in full.
const (
	// GapUpdate is a phone that cannot list all its calendars yet, GapUnread one that did not answer lately, GapFull one with more than
	// Popcan keeps, and GapCalendars one with a calendar that has a gap of its own.
	GapUpdate    = "update"
	GapUnread    = "unread"
	GapFull      = "full"
	GapCalendars = "calendars"
	// GapOff is a calendar whose events the phone does not keep, GapEvents one with an event whose times Popcan cannot tell.
	GapOff    = "off"
	GapEvents = "events"

	// CopyLasts is how long a copy of the phone's calendars counts while the phone does not answer.
	CopyLasts = 15 * time.Minute

	retryEvery = 30 * time.Second
	readWait   = 20 * time.Second
	soon       = 400 * 24 * time.Hour
	maxSkips   = 1000
)

type DeviceEvent struct {
	ical.Event
	LocalID string
	// Dates are further days of the event as the phone writes them, which Popcan does not expand.
	Dates string
	// Except are the starts of a series at which it does not take place, because one was cancelled or moved.
	Except []time.Time
	NoEnd  bool
	// Free does not take its time.
	Free bool
}

type DeviceCalendar struct {
	Key, Name, Account string
	// Gap is GapOff or GapUnread. The events of an unread one stay as they were.
	Gap     string
	LeftOut bool
	Events  []DeviceEvent
}

// Sync reads the phone. It fails with ErrAsleep, ErrOldPhone, ErrFull or ErrUnavailable and never answers with a part in silence.
type Sync interface {
	Read(ctx context.Context, leftOut map[string]bool) ([]DeviceCalendar, error)
}

type PhoneCalendar struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Account string `json:"account,omitempty"`
	Gap     string `json:"gap,omitempty" enum:"unread,off,events" doc:"Why its times are not known in full"`
	LeftOut bool   `json:"leftOut" doc:"Popcan keeps none of its events, and bookings do not look at it"`
}

type PhoneCalendars struct {
	Gap string `json:"gap,omitempty" enum:"update,unread,full,calendars" doc:"Why bookings offer no times"`
	// Crowded is empty when the phone itself holds too much, which closes everybody's times.
	Crowded   []string        `json:"crowded,omitempty" doc:"With the gap full: the pages (page:<name>) and skills (skill:<name>) whose days hold too many events; without it no one has times"`
	ReadAt    int64           `json:"readAt,omitempty"`
	Calendars []PhoneCalendar `json:"calendars"`
}

func (s *Service) SetSync(sy Sync) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sync, s.began = sy, s.now()
}

func (s *Service) phone() Sync {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sync
}

func (s *Service) note(gap string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phoneGap = gap; gap == "" {
		s.readAt = at
	}
}

// Gap says why the calendar does not know all that is taken, and when it last did or began to look. Without a phone there is none.
func (s *Service) Gap(ctx context.Context, q *db.Queries) (string, time.Time, error) {
	s.mu.Lock()
	sy, gap, at, began := s.sync, s.phoneGap, s.readAt, s.began
	s.mu.Unlock()
	if sy == nil {
		return "", began, nil
	}
	if at.IsZero() {
		at = began
		if gap == "" {
			gap = GapUnread
		}
	}
	if gap == "" && s.now().Sub(at) > CopyLasts {
		gap = GapUnread
	}
	if gap != "" {
		return gap, at, nil
	}
	rows, err := q.PhoneCalendars(ctx)
	if err != nil {
		return "", at, err
	}
	if slices.ContainsFunc(rows, func(r db.PhoneCalendar) bool { return r.LeftOut == 0 && r.Gap != "" }) {
		gap = GapCalendars
	}
	return gap, at, nil
}

func (s *Service) PhoneCalendars(ctx context.Context) (PhoneCalendars, error) {
	gap, _, err := s.Gap(ctx, s.st.Q)
	if err != nil {
		return PhoneCalendars{}, err
	}
	rows, err := s.st.Q.PhoneCalendars(ctx)
	if err != nil {
		return PhoneCalendars{}, err
	}
	var crowded []string
	if gap == "" {
		if crowded, err = s.stillCrowded(ctx); err != nil {
			return PhoneCalendars{}, err
		}
		if len(crowded) > 0 {
			gap = GapFull
		}
	}
	out := PhoneCalendars{Gap: gap, Crowded: crowded, Calendars: make([]PhoneCalendar, 0, len(rows))}
	s.mu.Lock()
	if !s.readAt.IsZero() {
		out.ReadAt = s.readAt.Unix()
	}
	s.mu.Unlock()
	for _, r := range rows {
		out.Calendars = append(out.Calendars, PhoneCalendar{Key: r.Key, Name: r.Name, Account: r.Account, Gap: r.Gap, LeftOut: r.LeftOut == 1})
	}
	return out, nil
}

// LeaveOut takes a calendar of the phone and its events out of Popcan, or in again. One taken in counts as unread until the phone was read.
func (s *Service) LeaveOut(ctx context.Context, key string, out bool) (PhoneCalendars, error) {
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		rows, err := q.PhoneCalendars(ctx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(rows, func(r db.PhoneCalendar) bool { return r.Key == key })
		if i < 0 {
			return ErrNotFound
		}
		r := rows[i]
		if (r.LeftOut == 1) == out {
			return nil
		}
		r.LeftOut, r.Gap = b2i(out), ""
		if out {
			if err := q.EventsDropPhoneCalendar(ctx, key); err != nil {
				return err
			}
		} else {
			r.Gap = GapUnread
		}
		return q.PhoneCalendarPut(ctx, db.PhoneCalendarPutParams(r))
	})
	if err != nil {
		return PhoneCalendars{}, err
	}
	if !out {
		rctx, cancel := context.WithTimeout(ctx, readWait)
		_ = s.Refresh(rctx)
		cancel()
	}
	return s.PhoneCalendars(ctx)
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			next := every
			if s.phone() != nil {
				if _, err := s.read(ctx); errors.Is(err, ErrAsleep) || errors.Is(err, ErrUnavailable) {
					next = min(every, retryEvery)
				}
			}
			t.Reset(next)
		}
	}
}

// enter lets one read of the phone in at a time, so that an older one never overwrites what a newer one found.
func (s *Service) enter(ctx context.Context) (leave func(), err error) {
	select {
	case s.reading <- struct{}{}:
		return func() { <-s.reading }, nil
	case <-ctx.Done():
		return nil, ErrUnavailable
	}
}

func (s *Service) read(ctx context.Context) (CalendarSyncResult, error) {
	leave, err := s.enter(ctx)
	if err != nil {
		return CalendarSyncResult{}, err
	}
	defer leave()
	return s.readNow(ctx)
}

func (s *Service) readNow(ctx context.Context) (CalendarSyncResult, error) {
	rows, err := s.st.Q.PhoneCalendars(ctx)
	if err != nil {
		return CalendarSyncResult{}, err
	}
	leftOut := map[string]bool{}
	for _, r := range rows {
		leftOut[r.Key] = r.LeftOut == 1
	}
	began := s.now()
	cals, err := s.phone().Read(ctx, leftOut)
	var res CalendarSyncResult
	if err == nil {
		res, err = s.mirror(ctx, cals)
	}
	switch {
	case err == nil:
		s.note("", began)
	case errors.Is(err, ErrOldPhone):
		s.note(GapUpdate, began)
	case errors.Is(err, ErrFull):
		s.note(GapFull, began)
	case !errors.Is(err, ErrAsleep):
		err = ErrUnavailable
	}
	return res, err
}

func (s *Service) SyncNow(ctx context.Context) (CalendarSyncResult, error) {
	if s.phone() == nil {
		return CalendarSyncResult{}, ErrUnavailable
	}
	res, err := s.read(ctx)
	if errors.Is(err, ErrAsleep) || errors.Is(err, ErrUnavailable) {
		return CalendarSyncResult{}, nil
	}
	return res, err
}

// Refresh reads the phone's calendars now and fails unless all that is taken is known. Callers that come together share a read that began
// after each of them came.
func (s *Service) Refresh(ctx context.Context) error {
	if s.phone() == nil {
		return nil
	}
	came := s.reads.Load()
	leave, err := s.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	if s.reads.Load() < came+2 {
		if _, err := s.readNow(ctx); err != nil {
			return ErrUnavailable
		}
		s.reads.Add(1)
	}
	if gap, _, err := s.Gap(ctx, s.st.Q); err != nil || gap != "" {
		return errors.Join(ErrUnavailable, err)
	}
	return nil
}

func (s *Service) mirror(ctx context.Context, cals []DeviceCalendar) (CalendarSyncResult, error) {
	var res CalendarSyncResult
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		res = CalendarSyncResult{}
		rows, err := q.PhoneCalendars(ctx)
		if err != nil {
			return err
		}
		known := make(map[string]db.PhoneCalendar, len(rows))
		for _, r := range rows {
			known[r.Key] = r
		}
		old, err := q.EventsOfDevice(ctx, fleet.PhoneID)
		if err != nil {
			return err
		}
		have := make(map[string]db.CalendarEvent, len(old))
		for _, r := range old {
			have[r.Uid] = r
		}
		full, err := s.room(ctx, q)
		if err != nil {
			return err
		}
		seen, unread := map[string]bool{}, map[string]bool{}
		for _, c := range cals {
			was, listed := known[c.Key]
			delete(known, c.Key)
			row := db.PhoneCalendar{Key: c.Key, Name: textcap.Line(c.Name, 100), Account: textcap.Line(c.Account, 200), Gap: c.Gap, LeftOut: was.LeftOut}
			if row.Name == "" {
				row.Name = "Phone"
			}
			switch {
			case was.LeftOut == 1:
				row.Gap = ""
			case c.LeftOut || c.Gap == GapUnread:
				row.Gap, unread[c.Key] = GapUnread, true
			default:
				odd, err := s.mirrorEvents(ctx, q, c, row.Name, have, seen, full, &res)
				if err != nil {
					return err
				}
				if odd && row.Gap == "" {
					row.Gap = GapEvents
				}
			}
			if !listed || row != was {
				if err := q.PhoneCalendarPut(ctx, db.PhoneCalendarPutParams(row)); err != nil {
					return err
				}
			}
		}
		for key := range known {
			if err := q.PhoneCalendarDelete(ctx, key); err != nil {
				return err
			}
		}
		for _, r := range old {
			if !seen[r.Uid] && !unread[r.PhoneCalendar] {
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

func (s *Service) mirrorEvents(ctx context.Context, q *db.Queries, c DeviceCalendar, name string, have map[string]db.CalendarEvent, seen map[string]bool, full *room, res *CalendarSyncResult) (odd bool, err error) {
	for _, e := range c.Events {
		raw := fromEvent(e.Event, name)
		in, cerr := s.clean(keepable(raw))
		if !e.Free && (cerr != nil || s.unsure(raw, e)) && s.matters(raw, e) {
			odd = true
		}
		uid, ref := eventUID(e.Event), localRef(e.LocalID)
		if cerr != nil || seen[uid] {
			continue
		}
		seen[uid] = true
		cur, known := have[uid]
		skips := ""
		if in.RRule != "" {
			skips = skipsText(e.Except)
		}
		if known && same(cur, in) && (cur.OverAt != 0 || s.overAt(in) == 0) && cur.LocalID == ref && cur.PhoneCalendar == c.Key && cur.Free == b2i(e.Free) && cur.Skips == skips {
			continue
		}
		id := cur.ID
		k := kept{in: in, free: e.Free, skips: skips}
		if known {
			err = s.update(ctx, q, cur, k, full)
			res.Updated++
		} else {
			id, err = s.insert(ctx, q, k, uid, "device", fleet.PhoneID, full)
			res.Added++
		}
		if err != nil {
			return odd, err
		}
		if err := q.EventSetDeviceRef(ctx, db.EventSetDeviceRefParams{LocalID: ref, PhoneCalendar: c.Key, ID: id}); err != nil {
			return odd, err
		}
	}
	return odd, nil
}

// skipsText keeps the latest starts, since the others are the first that nobody asks for any more.
func skipsText(at []time.Time) string {
	all := make([]int64, 0, len(at))
	for _, t := range at {
		all = append(all, t.Unix())
	}
	slices.Sort(all)
	all = slices.Compact(all)
	var b strings.Builder
	for i, t := range all[max(0, len(all)-maxSkips):] {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(strconv.FormatInt(t, 10))
	}
	return b.String()
}

func skipsOf(text string) map[int64]bool {
	out := map[int64]bool{}
	for f := range strings.FieldsSeq(text) {
		if t, err := strconv.ParseInt(f, 10, 64); err == nil {
			out[t] = true
		}
	}
	return out
}

// unsure says that an event takes other times than Popcan can tell.
func (s *Service) unsure(in CalendarInput, e DeviceEvent) bool {
	if e.NoEnd || e.Dates != "" {
		return true
	}
	if in.RRule == "" {
		return false
	}
	if _, err := ical.ParseRule(in.RRule); err != nil {
		return true
	}
	if in.AllDay || in.Zone == "" || s.zones == nil {
		return false
	}
	_, err := s.zones(in.Zone)
	return err != nil
}

var days = regexp.MustCompile(`[0-9]{8}`)

// matters says that an event Popcan cannot place may still take time in the days that bookings look at.
func (s *Service) matters(in CalendarInput, e DeviceEvent) bool {
	now := s.now()
	if in.Start > now.Add(soon).Unix() || in.End <= in.Start && !in.AllDay && !e.NoEnd {
		return false
	}
	last := in.End
	if e.NoEnd {
		last = max(last, in.Start+int64(MaxRange/time.Second))
	}
	for _, x := range []struct {
		text  string
		dated bool
	}{{in.RRule, strings.Contains(in.RRule, "UNTIL=")}, {e.Dates, true}} {
		if x.text == "" {
			continue
		}
		found := days.FindAllString(x.text, -1)
		if !x.dated || len(found) == 0 {
			return true
		}
		for _, d := range found {
			t, err := time.Parse("20060102", d)
			if err != nil {
				return true
			}
			last = max(last, t.Unix()+2*24*3600+in.End-in.Start)
		}
	}
	return last > now.Unix()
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
