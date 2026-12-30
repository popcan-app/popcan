package tickets

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/contracts/bundle"
	wire "github.com/popcan-app/contracts/tickets"

	"github.com/popcan-app/popcan/internal/store/db"
)

// all is everything this server holds for its ID, read in one transaction.
type all struct {
	box      db.TicketBox
	threads  []db.TicketThread
	letters  []db.TicketLetter
	messages []db.TicketMessageListRow
	help     *bundle.Help
	on       bool
	deleting bool
	waiting  bool
}

func (s *Service) all(ctx context.Context, f func(*db.Queries, all) error) (all, error) {
	a := all{help: s.o.Link.Help(ctx), on: s.o.Link.On(ctx)}
	_, a.waiting = s.o.Link.Waiting(ctx)
	err := s.mine(ctx, func(q *db.Queries, b *db.TicketBox) error {
		var err error
		if a.threads, err = q.TicketThreadList(ctx); err != nil {
			return err
		}
		if a.letters, err = q.TicketLetterList(ctx); err != nil {
			return err
		}
		if a.messages, err = q.TicketMessageList(ctx); err != nil {
			return err
		}
		if a.deleting, err = deleting(ctx, q, b.PopID); err != nil {
			return err
		}
		a.box = *b
		if f == nil {
			return nil
		}
		return f(q, a)
	})
	return a, err
}

func (a all) thread(ticket string) (db.TicketThread, bool) {
	i := slices.IndexFunc(a.threads, func(t db.TicketThread) bool { return t.Ticket == ticket })
	if i < 0 {
		return db.TicketThread{}, false
	}
	return a.threads[i], true
}

// alive says that a letter was taken or still can be.
func alive(l db.TicketLetter, now time.Time) bool {
	return l.Why == "" && (l.Listed == 1 || onItsWay(l, now))
}

func onItsWay(l db.TicketLetter, now time.Time) bool {
	return l.Why == "" && l.Listed == 0 && !time.Unix(l.At, 0).Before(now.Add(-wire.LetterLifetime))
}

func (a all) texts(ticket string) []db.TicketLetter {
	return slices.DeleteFunc(slices.Clone(a.letters), func(l db.TicketLetter) bool { return l.Ticket != ticket || l.Kind != wire.KindText })
}

func (a all) any(ticket string, f func(db.TicketLetter) bool) bool {
	return slices.ContainsFunc(a.texts(ticket), f)
}

func (a all) closing(ticket string, now time.Time) bool {
	var closed, text int64 = -1, -1
	for _, l := range a.letters {
		switch {
		case l.Ticket != ticket:
		case l.Kind == wire.KindText:
			text = max(text, l.At)
		case l.Kind == wire.KindClose && onItsWay(l, now):
			closed = max(closed, l.At)
		}
	}
	return closed >= 0 && closed >= text
}

// standing counts what the limits and modes of popcan.app go by, as far as this server knows it.
func (a all) standing(now time.Time) bundle.Standing {
	s := bundle.Standing{Open: false, Unread: a.waiting}
	for _, t := range a.threads {
		onWay := t.State == sending && a.any(t.Ticket, func(l db.TicketLetter) bool { return onItsWay(l, now) })
		if isOpen(t.State) || onWay {
			s.Open = true
			if t.Ours == 0 {
				s.Active++
			}
		}
		if closed := time.Unix(t.ClosedAt, 0); t.State == wire.StateClosed && t.ClosedAt > 0 && closed.After(s.LastClosed) {
			s.LastClosed = closed
		}
		if t.Ours == 1 {
			continue
		}
		texts := slices.DeleteFunc(a.texts(t.Ticket), func(l db.TicketLetter) bool { return !alive(l, now) })
		if len(texts) > 0 && time.Unix(texts[0].At, 0).After(now.Add(-day)) {
			s.Today++
		}
	}
	s.Unread = s.Unread || slices.ContainsFunc(a.messages, func(m db.TicketMessageListRow) bool { return m.Seen == 0 })
	return s
}

// blocked is why nothing at all can be written.
func (a all) blocked() string {
	switch {
	case !a.on:
		return WhyOff
	case a.box.PopID == "":
		return WhyNoID
	case a.deleting:
		return WhyDeleting
	case a.box.Stopped == stoppedMerged:
		return WhyMerged
	case a.box.Stopped == stoppedDeleted:
		return WhyRemoved
	case a.help == nil:
		return wire.WhyMode
	case a.help.Key == nil:
		return WhyNoKey
	case a.help.Key.Suite == "":
		return WhyUpdate
	}
	return ""
}

func (a all) mayOpen(topic string, now time.Time) string {
	if why := a.blocked(); why != "" {
		return why
	}
	_, why := a.help.MayOpen(now, topic, a.standing(now))
	return why
}

func (a all) mayWrite(t db.TicketThread, now time.Time) string {
	if why := a.blocked(); why != "" {
		return why
	}
	switch t.State {
	case wire.StateDeleted:
		return wire.WhyDeleted
	case wire.StateClosed:
		if t.ClosedBy == lost {
			return a.mayOpen(t.Topic, now)
		}
		if now.Unix() > t.ReopenUntil {
			return wire.WhyClosed
		}
	case sending:
		if !a.any(t.Ticket, func(l db.TicketLetter) bool { return alive(l, now) }) {
			return a.mayOpen(t.Topic, now)
		}
	}
	if t.Ours == 0 && a.unanswered(t.Ticket, now) >= a.help.Limits.Unanswered {
		return wire.WhyUnanswered
	}
	return ""
}

func (a all) unanswered(ticket string, now time.Time) int {
	var last int64
	for _, m := range a.messages {
		if m.Ticket == ticket {
			last = max(last, m.At)
		}
	}
	n := 0
	for _, l := range a.texts(ticket) {
		if alive(l, now) && l.At > last {
			n++
		}
	}
	return n
}
