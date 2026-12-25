// Package bookings finds free times in the owner's calendar, claims them for visitors and skills, and serves the page of one booking.
package bookings

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrInvalid  = errors.New("bookings")
	ErrNotFound = errors.New("bookings: not found")
	ErrPast     = errors.New("bookings: it has begun already")
)

const (
	Booked    = "booked"
	Requested = "requested"
	Taken     = "taken"

	declined  = "declined"
	cancelled = "cancelled"

	// Asker is the name of these requests in the Inbox.
	Asker = "bookings"

	// MaxWaiting is how many bookings of one page or skill wait for the owner at once, MaxWaitingAll how many of all together.
	MaxWaiting    = 10
	MaxWaitingAll = 40
	// MaxMade is how many bookings one page or skill makes in 24 hours, those that ended counted too.
	MaxMade = 40
	// MaxWait is how long the owner has to answer. Then the time is free again.
	MaxWait = 24 * time.Hour

	maxName   = 80
	maxNote   = 500
	keep      = 30 * 24 * time.Hour
	quiet     = time.Hour
	shortRead = 8 * time.Second
	longRead  = 20 * time.Second
	theirs    = "Bookings"
)

type Input struct {
	Start int64  `json:"start"`
	Name  string `json:"name"`
	Note  string `json:"note"`
}

type Result struct {
	Status string `json:"status"`
	// Link opens the page of this booking. Whoever has it can see its time and cancel it.
	Link string `json:"link,omitempty"`
}

// Request is a booking as the owner sees it. Name and Note are a stranger's words.
type Request struct {
	ID, Owner, Title, Name, Note, When string
	TTL                                time.Duration
	// Unread says that the phone's calendars could not be read after the owner's yes, which is asked for once more.
	Unread bool
}

// Desk is where the owner answers and reads.
type Desk interface {
	Ask(ctx context.Context, r Request) (item string, err error)
	Withdraw(ctx context.Context, item string)
	Tell(ctx context.Context, r Request, title string)
}

type Store interface {
	Tx(ctx context.Context, fn func(q *db.Queries) error) error
}

type Deps struct {
	Q        *db.Queries
	Store    Store
	Calendar *calendar.Service
	Desk     Desk
	// Title is what the page or skill calls itself.
	Title func(ctx context.Context, owner string) string
	// Origin is the address of published pages without a slash at its end, empty while there is none.
	Origin func(ctx context.Context) string
	// LinkAt is the same for the link that a skill or page gets, empty when it may give out none.
	LinkAt func(ctx context.Context, owner string) string
	Now    func() time.Time
}

type Service struct {
	d Deps

	mu   sync.Mutex
	told map[string]time.Time
}

func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d, told: map[string]time.Time{}}
}

func hashOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func newKey() (key, hash string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	key = base64.RawURLEncoding.EncodeToString(b)
	return key, hashOf(key)
}

// Events are the owner's own events, with everything that is in them.
func (s *Service) Events(ctx context.Context, from, to int64) (calendar.CalendarRange, error) {
	return s.d.Calendar.Range(ctx, from, to)
}

type state struct {
	free []int64
	// gap is why the phone's calendars are not known in full. Then nothing is free.
	gap   string
	known time.Time
}

func (s *Service) look(ctx context.Context, q *db.Queries, owner string, p plan, now time.Time) (state, error) {
	gap, known, err := s.d.Calendar.Gap(ctx, q)
	if err != nil {
		return state{}, err
	}
	if gap != "" {
		return state{free: []int64{}, gap: gap, known: known}, nil
	}
	from, to := p.span(now)
	busy, err := s.d.Calendar.BusyIn(ctx, q, from, to)
	switch {
	case errors.Is(err, calendar.ErrFull):
		s.d.Calendar.Crowded(owner, to-now.Unix())
		return state{}, err
	case err != nil:
		return state{}, err
	}
	s.d.Calendar.Crowded(owner, 0)
	waiting, err := q.BookingsWaiting(ctx, now.Unix())
	if err != nil {
		return state{}, err
	}
	mine, err := q.BookedStarts(ctx, db.BookedStartsParams{Owner: owner, Since: from, Until: to})
	if err != nil {
		return state{}, err
	}
	made, err := q.CountBookingsMade(ctx, db.CountBookingsMadeParams{Owner: owner, Since: now.Add(-24 * time.Hour).Unix()})
	if err != nil {
		return state{}, err
	}
	own := 0
	for _, w := range waiting {
		busy = append(busy, calendar.Busy{Start: w.StartsAt, End: w.EndsAt})
		if w.Owner == owner {
			own++
			mine = append(mine, w.StartsAt)
		}
	}
	if own >= MaxWaiting || len(waiting) >= MaxWaitingAll || made >= MaxMade {
		return state{free: []int64{}}, nil
	}
	return state{free: p.free(now, busy, mine)}, nil
}

// Free lists the starts that can be booked and says nothing about why others cannot.
func (s *Service) Free(ctx context.Context, owner string, o Options) ([]int64, error) {
	p, err := o.plan(s.d.Calendar.Zone)
	if err != nil {
		return nil, err
	}
	st, err := s.look(ctx, s.d.Q, owner, p, s.d.Now())
	if errors.Is(err, calendar.ErrFull) {
		st.gap = calendar.GapFull
	}
	s.explain(ctx, owner, st)
	return st.free, err
}

var gaps = map[string]string{
	calendar.GapUpdate:    "the phone needs an update before Popcan can read all its calendars",
	calendar.GapUnread:    "the phone's calendars cannot be read",
	calendar.GapFull:      "there are more calendars or more events than Popcan can read",
	calendar.GapCalendars: "a calendar on the phone cannot be read in full. Calendar shows which one, and there you can leave it out",
}

// explain tells the owner once a day why visitors see no free times. A phone that was away for less than quiet needs no words.
func (s *Service) explain(ctx context.Context, owner string, st state) {
	now := s.d.Now()
	if st.gap == "" || st.gap == calendar.GapUnread && now.Sub(st.known) < quiet {
		return
	}
	s.mu.Lock()
	key := owner + " " + st.gap
	last, before := s.told[key]
	again := before && now.Sub(last) < 24*time.Hour
	if !again {
		s.told[key] = now
	}
	s.mu.Unlock()
	if again {
		return
	}
	ctx = context.WithoutCancel(ctx)
	s.d.Desk.Tell(ctx, Request{Owner: owner, Title: textcap.Line(s.d.Title(ctx, owner), 200)}, "No times can be booked: "+gaps[st.gap])
}

// Book claims a time in one transaction: whoever comes second gets Taken. Unless the options say confirm: false, the claim
// waits for the owner; it also does when the phone's calendars cannot be read right now.
func (s *Service) Book(ctx context.Context, owner string, o Options, in Input) (Result, error) {
	p, err := o.plan(s.d.Calendar.Zone)
	if err != nil {
		return Result{}, err
	}
	name := textcap.Line(in.Name, maxName)
	if name == "" {
		return Result{}, invalid("a booking needs a name")
	}
	status := Requested
	if !p.confirm && s.refresh(ctx, shortRead) == nil {
		status = Booked
	}
	now := s.d.Now()
	start := time.Unix(in.Start, 0)
	end := start.Add(time.Duration(p.Minutes) * time.Minute)
	key, hash := newKey()
	row := db.AddBookingParams{
		ID: ids.New("bk_"), Owner: owner, Title: textcap.Line(s.d.Title(ctx, owner), 200), Name: name, Note: textcap.Clean(in.Note, maxNote), Zone: p.Zone,
		StartsAt: in.Start, EndsAt: end.Unix(), Gap: int64(p.GapMinutes) * 60, Status: status, KeyHash: hash, CreatedAt: now.Unix(),
		ExpiresAt: min(now.Add(MaxWait).Unix(), in.Start),
	}
	if p.AllDayFree {
		row.AllDayFree = 1
	}
	if row.Title == "" {
		row.Title = "Booking"
	}
	taken := false
	var st state
	err = s.d.Store.Tx(ctx, func(q *db.Queries) error {
		var err error
		if st, err = s.look(ctx, q, owner, p, now); err != nil {
			return err
		}
		if _, ok := slices.BinarySearch(st.free, in.Start); !ok {
			taken = true
			return nil
		}
		if err := q.DropOldBookings(ctx, now.Add(-keep).Unix()); err != nil {
			return err
		}
		if err := q.AddBooking(ctx, row); err != nil || status != Booked {
			return err
		}
		b, err := q.GetBooking(ctx, row.ID)
		if err != nil {
			return err
		}
		return s.enter(ctx, q, b, Booked)
	})
	if errors.Is(err, calendar.ErrFull) {
		s.explain(ctx, owner, state{gap: calendar.GapFull})
	}
	if err != nil {
		return Result{}, err
	}
	if taken {
		s.explain(ctx, owner, st)
		return Result{Status: Taken}, nil
	}
	// The claim stands from here on, whether or not the visitor still waits.
	ctx = context.WithoutCancel(ctx)
	req := Request{ID: row.ID, Owner: owner, Title: row.Title, Name: row.Name, Note: row.Note, When: when(start, end, p.zone), TTL: time.Unix(row.ExpiresAt, 0).Sub(now)}
	if status == Booked {
		s.d.Desk.Tell(ctx, req, "Booked: "+req.When)
	} else {
		item, err := s.d.Desk.Ask(ctx, req)
		if err != nil {
			_, err = s.d.Q.SettleBooking(ctx, db.SettleBookingParams{ID: row.ID, Status: cancelled, Was: Requested})
			return Result{Status: Taken}, err
		}
		_ = s.d.Q.SetBookingItem(ctx, db.SetBookingItemParams{ItemID: item, ID: row.ID})
	}
	res := Result{Status: status}
	if origin := s.d.LinkAt(ctx, owner); origin != "" {
		res.Link = origin + "/" + Root + "/" + key + "/"
	}
	return res, nil
}

func (s *Service) refresh(ctx context.Context, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return s.d.Calendar.Refresh(ctx)
}

// enter writes a booking into the calendar.
func (s *Service) enter(ctx context.Context, q *db.Queries, b db.CalendarBooking, was string) error {
	event, err := s.d.Calendar.AddBooked(ctx, q, b.ID, calendar.CalendarInput{Calendar: theirs, Title: b.Name + " - " + b.Title, Note: b.Note, Start: b.StartsAt, End: b.EndsAt})
	if err != nil {
		return err
	}
	n, err := q.SettleBooking(ctx, db.SettleBookingParams{Status: Booked, EventID: event, ID: b.ID, Was: was})
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// clashes says whether the calendar took the time after it was claimed.
func (s *Service) clashes(ctx context.Context, q *db.Queries, b db.CalendarBooking) (bool, error) {
	zone, err := s.d.Calendar.Zone(b.Zone)
	if err != nil {
		return false, err
	}
	const edge = 2 * 24 * 3600
	busy, err := s.d.Calendar.BusyIn(ctx, q, b.StartsAt-edge, b.EndsAt+edge)
	if err != nil {
		return false, err
	}
	p := plan{AllDayFree: b.AllDayFree == 1, zone: zone}
	return slices.ContainsFunc(p.local(busy), func(x calendar.Busy) bool { return overlaps(b.StartsAt, b.EndsAt, b.Gap, x) }), nil
}

// Answer is the owner's word about a waiting booking. The phone's calendar is read again before a yes counts. When that fails the owner is
// asked once more, and their second yes counts with what was known last.
func (s *Service) Answer(ctx context.Context, id string, yes bool) error {
	ctx = context.WithoutCancel(ctx)
	if !yes {
		_, err := s.d.Q.SettleBooking(ctx, db.SettleBookingParams{Status: declined, ID: id, Was: Requested})
		return err
	}
	stale := s.refresh(ctx, longRead) != nil
	var b db.CalendarBooking
	why, again := "", false
	err := s.d.Store.Tx(ctx, func(q *db.Queries) error {
		var err error
		b, err = q.GetBooking(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if b.Status != Requested {
			return ErrNotFound
		}
		clash, err := s.clashes(ctx, q, b)
		if err != nil {
			return err
		}
		if b.StartsAt <= s.d.Now().Unix() {
			why = "Not booked, the time has passed: "
		} else if clash {
			why = "Not booked, your calendar has something else: "
		}
		if why == "" && stale && b.AskedAgain == 0 {
			again = true
			n, err := q.AskBookingAgain(ctx, id)
			if err == nil && n == 0 {
				return ErrNotFound
			}
			return err
		}
		if why == "" {
			return s.enter(ctx, q, b, Requested)
		}
		_, err = q.SettleBooking(ctx, db.SettleBookingParams{Status: declined, ID: id, Was: Requested})
		return err
	})
	if errors.Is(err, ErrNotFound) || b.ID == "" {
		return err
	}
	if err != nil {
		_, serr := s.d.Q.SettleBooking(ctx, db.SettleBookingParams{Status: declined, ID: id, Was: Requested})
		req := s.request(b)
		s.d.Desk.Tell(ctx, req, "Not booked, your calendar could not be read or changed: "+req.When)
		return errors.Join(err, serr)
	}
	switch req := s.request(b); {
	case again:
		return s.askAgain(ctx, b, req)
	case why != "":
		s.d.Desk.Tell(ctx, req, why+req.When)
	case stale:
		s.d.Desk.Tell(ctx, req, "Booked, but the phone's calendars could not be read in full just now: "+req.When)
	}
	return nil
}

func (s *Service) askAgain(ctx context.Context, b db.CalendarBooking, req Request) error {
	req.Unread, req.TTL = true, time.Unix(b.ExpiresAt, 0).Sub(s.d.Now())
	if req.TTL > 0 {
		item, err := s.d.Desk.Ask(ctx, req)
		if err == nil {
			return s.d.Q.SetBookingItem(ctx, db.SetBookingItemParams{ItemID: item, ID: b.ID})
		}
	}
	_, err := s.d.Q.SettleBooking(ctx, db.SettleBookingParams{Status: declined, ID: b.ID, Was: Requested})
	s.d.Desk.Tell(ctx, req, "Not booked, the phone's calendars could not be read: "+req.When)
	return err
}

func (s *Service) request(b db.CalendarBooking) Request {
	zone, err := s.d.Calendar.Zone(b.Zone)
	if err != nil {
		zone = time.UTC
	}
	return Request{ID: b.ID, Owner: b.Owner, Title: b.Title, Name: b.Name, Note: b.Note, When: when(time.Unix(b.StartsAt, 0), time.Unix(b.EndsAt, 0), zone)}
}

func when(start, end time.Time, zone *time.Location) string {
	start, end = start.In(zone), end.In(zone)
	const day, hour = "Monday, 2 January 2006, ", "15:04"
	last := hour
	if start.Format(time.DateOnly) != end.Format(time.DateOnly) {
		last = day + hour
	}
	return start.Format(day+hour) + " to " + end.Format(last) + " (" + zone.String() + ")"
}

// view is what the link of a booking shows: a time and what became of it.
type view struct {
	row        db.CalendarBooking
	Status     string
	Title      string
	start, end time.Time
	zone       *time.Location
}

func (s *Service) at(ctx context.Context, q *db.Queries, key string) (view, error) {
	if len(key) != 43 {
		return view{}, ErrNotFound
	}
	b, err := q.BookingAtKey(ctx, hashOf(key))
	if errors.Is(err, sql.ErrNoRows) {
		return view{}, ErrNotFound
	}
	if err != nil {
		return view{}, err
	}
	now := s.d.Now().Unix()
	v := view{row: b, Status: b.Status, Title: b.Title}
	from, to := b.StartsAt, b.EndsAt
	switch b.Status {
	case Requested:
		if b.ExpiresAt <= now {
			v.Status = declined
		}
	case Booked:
		// The owner may have moved or deleted the event.
		switch e, err := q.EventGet(ctx, b.EventID); {
		case errors.Is(err, sql.ErrNoRows):
			v.Status = cancelled
		case err != nil:
			return view{}, err
		default:
			from, to = e.StartsAt, e.EndsAt
		}
	}
	if to <= now {
		return view{}, ErrNotFound
	}
	if v.zone, err = s.d.Calendar.Zone(b.Zone); err != nil {
		v.zone = time.UTC
	}
	v.start, v.end = time.Unix(from, 0), time.Unix(to, 0)
	return v, nil
}

func (s *Service) cancel(ctx context.Context, key string) error {
	var v view
	err := s.d.Store.Tx(ctx, func(q *db.Queries) error {
		var err error
		if v, err = s.at(ctx, q, key); err != nil {
			return err
		}
		if v.Status != Requested && v.Status != Booked {
			return nil
		}
		if !v.start.After(s.d.Now()) {
			return ErrPast
		}
		if v.Status == Booked {
			if err := q.EventDelete(ctx, v.row.EventID); err != nil {
				return err
			}
		}
		_, err = q.SettleBooking(ctx, db.SettleBookingParams{Status: cancelled, EventID: v.row.EventID, ID: v.row.ID, Was: v.Status})
		return err
	})
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	switch v.Status {
	case Requested:
		s.d.Desk.Withdraw(ctx, v.row.ItemID)
	case Booked:
		req := s.request(v.row)
		req.When = when(v.start, v.end, v.zone)
		s.d.Desk.Tell(ctx, req, "Cancelled: "+req.When)
	}
	return nil
}
