// Package sendlimits counts the SMS and mail that go out without the owner's yes and says when the next one has to wait.
package sendlimits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrInvalid = errors.New("sendlimits: invalid")
	ErrStorage = errors.New("sendlimits: could not be counted")
)

const (
	SMS  = askform.ChannelSMS
	Mail = askform.ChannelMail
	// Max is the highest limit that can be set.
	Max = 100_000

	day = 24 * time.Hour
	// keep outlives the longest window, so a limit set later still finds what was sent.
	keep = 31 * day
)

// The longest window comes first: while it is used up, a shorter one that frees up lets nothing go.
var periods = []struct {
	name string
	span time.Duration
}{{askform.PeriodMonth, 30 * day}, {askform.PeriodWeek, 7 * day}, {askform.PeriodDay, day}}

// SendLimits are the most messages in any 24 hours, 7 days and 30 days. A missing one is no limit, 0 always asks.
type SendLimits struct {
	Day   *int `json:"day,omitempty" minimum:"0" maximum:"100000"`
	Week  *int `json:"week,omitempty" minimum:"0" maximum:"100000"`
	Month *int `json:"month,omitempty" minimum:"0" maximum:"100000"`
}

func (l SendLimits) of(period string) *int {
	switch period {
	case askform.PeriodDay:
		return l.Day
	case askform.PeriodWeek:
		return l.Week
	}
	return l.Month
}

// SendLimitSet are the limits of both channels. A mail counts its recipients.
type SendLimitSet struct {
	SMS  SendLimits `json:"sms"`
	Mail SendLimits `json:"mail"`
}

func (s SendLimitSet) of(channel string) SendLimits {
	if channel == SMS {
		return s.SMS
	}
	return s.Mail
}

func (s SendLimitSet) each(f func(channel, period string, v *int)) {
	for _, ch := range []string{SMS, Mail} {
		for _, p := range periods {
			f(ch, p.name, s.of(ch).of(p.name))
		}
	}
}

func (s SendLimitSet) Empty() bool {
	empty := true
	s.each(func(_, _ string, v *int) { empty = empty && v == nil })
	return empty
}

func (s SendLimitSet) Valid() bool {
	ok := true
	s.each(func(_, _ string, v *int) { ok = ok && (v == nil || *v >= 0 && *v <= Max) })
	return ok
}

func (s SendLimitSet) Equal(o SendLimitSet) bool { return !s.Raises(o) && !o.Raises(s) }

// Raises says whether next lets more go than s does in any window.
func (s SendLimitSet) Raises(next SendLimitSet) bool {
	raises := false
	s.each(func(ch, p string, v *int) {
		n := next.of(ch).of(p)
		raises = raises || v != nil && (n == nil || *n > *v)
	})
	return raises
}

// Parse reads a limit kept as a setting: empty is no limit.
func Parse(v string) (*int, error) {
	if v == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > Max || strconv.Itoa(n) != v {
		return nil, ErrInvalid
	}
	return &n, nil
}

// Key is the setting that holds one limit of the whole server, such as approvals.smsDay.
func Key(channel, period string) string {
	return "approvals." + channel + strings.ToUpper(period[:1]) + period[1:]
}

// FromSettings reads the limits of the whole server. A value that cannot be read always asks.
func FromSettings(get func(key string) string) SendLimitSet {
	read := func(ch string) SendLimits {
		one := func(p string) *int {
			v, err := Parse(get(Key(ch, p)))
			if err != nil {
				return new(int)
			}
			return v
		}
		return SendLimits{Day: one(askform.PeriodDay), Week: one(askform.PeriodWeek), Month: one(askform.PeriodMonth)}
	}
	return SendLimitSet{SMS: read(SMS), Mail: read(Mail)}
}

type Service struct {
	q      *db.Queries
	global func(ctx context.Context) SendLimitSet
	now    func() time.Time
	// mu makes checking and taking a place one step.
	mu sync.Mutex
}

func New(q *db.Queries, global func(ctx context.Context) SendLimitSet, now func() time.Time) *Service {
	return &Service{q: q, global: global, now: now}
}

// Take counts a message of n before it leaves, against the limits of the server and of the task it is sent for.
// When it does not fit it answers the limit that stops it and counts nothing.
func (s *Service) Take(ctx context.Context, channel string, n int, task string) (place string, stop *askform.AskLimit, err error) {
	if n < 1 || channel != SMS && channel != Mail {
		return "", nil, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	own, name, err := s.task(ctx, task)
	if err != nil {
		return "", nil, err
	}
	if s.q.SendClockBack(ctx, now.Unix()) != nil {
		return "", nil, ErrStorage
	}
	all := s.global(ctx)
	// A limit of 0 is named first: raising a used-up one next to it would let nothing go.
	for _, zero := range []bool{true, false} {
		for _, p := range periods {
			for _, l := range []struct {
				max        *int
				task, name string
			}{{all.of(channel).of(p.name), "", ""}, {own.of(channel).of(p.name), task, name}} {
				if l.max == nil || (*l.max == 0) != zero {
					continue
				}
				used, err := s.used(ctx, channel, l.task, now, p.span)
				if err != nil {
					return "", nil, err
				}
				if n > *l.max-used {
					return "", &askform.AskLimit{Channel: channel, Period: p.name, Used: used, Limit: *l.max, Count: n, Task: l.task, Name: l.name}, nil
				}
			}
		}
	}
	id := ids.New("snd_")
	if s.q.SendInsert(ctx, db.SendInsertParams{ID: id, Channel: channel, N: int64(n), Task: task, At: now.Unix()}) != nil {
		return "", nil, ErrStorage
	}
	_ = s.q.SendPrune(ctx, now.Add(-keep).Unix())
	_ = s.q.SendTaskPrune(ctx, now.Add(-keep).Unix())
	return id, nil, nil
}

// Release gives the place of a message back that certainly never left.
func (s *Service) Release(ctx context.Context, place string) error {
	if place == "" {
		return nil
	}
	if s.q.SendDelete(context.WithoutCancel(ctx), place) != nil {
		return ErrStorage
	}
	return nil
}

func (s *Service) used(ctx context.Context, channel, task string, now time.Time, span time.Duration) (int, error) {
	n, err := s.q.SendCount(ctx, db.SendCountParams{Channel: channel, Since: now.Add(-span).Unix(), Now: now.Unix(), Task: task})
	if err != nil {
		return 0, ErrStorage
	}
	return int(n), nil
}

func (s *Service) task(ctx context.Context, id string) (SendLimitSet, string, error) {
	if id == "" {
		return SendLimitSet{}, "", nil
	}
	r, err := s.q.SendTaskGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return SendLimitSet{}, "", nil
	}
	var out SendLimitSet
	if err != nil || json.Unmarshal([]byte(r.Limits), &out) != nil {
		return SendLimitSet{}, "", ErrStorage
	}
	return out, r.Name, nil
}

// Task answers the limits of one task.
func (s *Service) Task(ctx context.Context, id string) (SendLimitSet, error) {
	l, _, err := s.task(ctx, id)
	return l, err
}

// Tasks answers the limits of every task that has some.
func (s *Service) Tasks(ctx context.Context) (map[string]SendLimitSet, error) {
	rows, err := s.q.SendTaskList(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := make(map[string]SendLimitSet, len(rows))
	for _, r := range rows {
		var l SendLimitSet
		if json.Unmarshal([]byte(r.Limits), &l) != nil {
			return nil, ErrStorage
		}
		out[r.Task] = l
	}
	return out, nil
}

func (s *Service) SetTask(ctx context.Context, id string, l SendLimitSet) error {
	if id == "" || !l.Valid() {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	if l.Empty() {
		err = s.q.SendTaskDelete(ctx, id)
	} else {
		b, _ := json.Marshal(l)
		err = s.q.SendTaskPut(ctx, db.SendTaskPutParams{Task: id, Limits: string(b)})
	}
	if err != nil {
		return ErrStorage
	}
	return nil
}

// TaskGone keeps the limits of a deleted task for as long as a window: a run or chat of it may still be sending.
func (s *Service) TaskGone(ctx context.Context, id string) error {
	if s.q.SendTaskGone(ctx, db.SendTaskGoneParams{GoneAt: s.now().Unix(), Task: id}) != nil {
		return ErrStorage
	}
	return nil
}

type SendUse struct {
	Used  int  `json:"used"`
	Limit *int `json:"limit,omitempty" doc:"Missing means no limit"`
}

type SendUses struct {
	Day   SendUse `json:"day"`
	Week  SendUse `json:"week"`
	Month SendUse `json:"month"`
}

type SendWaiting struct {
	Item  string           `json:"item" doc:"The Inbox item that asks the owner"`
	Limit askform.AskLimit `json:"limit"`
	At    int64            `json:"at"`
}

// SendUsage is how much went out without asking in the last 24 hours, 7 days and 30 days, of the server or of one task.
type SendUsage struct {
	SMS     SendUses      `json:"sms"`
	Mail    SendUses      `json:"mail"`
	Waiting []SendWaiting `json:"waiting" doc:"Messages of the task that wait for the owner because of a limit"`
}

func (s *Service) Usage(ctx context.Context, task string) (SendUsage, error) {
	limits := s.global(ctx)
	out := SendUsage{Waiting: []SendWaiting{}}
	if task != "" {
		var err error
		if limits, err = s.Task(ctx, task); err != nil {
			return out, err
		}
		rows, err := s.q.SendWaiting(ctx, task)
		if err != nil {
			return out, ErrStorage
		}
		for _, r := range rows {
			var p struct {
				Limit *askform.AskLimit `json:"limit"`
			}
			if json.Unmarshal([]byte(r.Ask), &p) == nil && p.Limit != nil {
				out.Waiting = append(out.Waiting, SendWaiting{Item: r.ID, Limit: *p.Limit, At: r.CreatedAt})
			}
		}
	}
	now := s.now()
	for _, c := range []struct {
		channel string
		to      *SendUses
	}{{SMS, &out.SMS}, {Mail, &out.Mail}} {
		for _, p := range periods {
			n, err := s.used(ctx, c.channel, task, now, p.span)
			if err != nil {
				return out, err
			}
			u := SendUse{Used: n, Limit: limits.of(c.channel).of(p.name)}
			switch p.name {
			case askform.PeriodDay:
				c.to.Day = u
			case askform.PeriodWeek:
				c.to.Week = u
			default:
				c.to.Month = u
			}
		}
	}
	return out, nil
}
