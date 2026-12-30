package tickets

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/contracts/bundle"
	wire "github.com/popcan-app/contracts/tickets"

	"github.com/popcan-app/popcan/internal/store/db"
)

// Open begins a talk with a text and answers its id. Asked again with the same once, it writes nothing and answers the same.
func (s *Service) Open(ctx context.Context, once, topic, text string, about *wire.About) (string, error) {
	if !slices.Contains(bundle.Topics(), topic) {
		return "", ErrInput
	}
	ticket := wire.NewID()
	in, err := s.text(ctx, once, ticket, text, about, func(q *db.Queries, a all, now time.Time) (string, error) {
		if why := a.mayOpen(topic, now); why != "" {
			return "", &RefusedError{Why: why}
		}
		return topic, errors.Join(
			q.TicketThreadPut(ctx, db.TicketThreadPutParams{Ticket: ticket, Topic: topic, State: sending, ReadAt: now.Unix()}),
			q.TicketDraftClear(ctx),
		)
	})
	if err == nil && in != ticket {
		err = s.o.Store.Q.TicketDraftClear(ctx)
	}
	return in, err
}

// Write adds a text to a talk, once like Open.
func (s *Service) Write(ctx context.Context, once, ticket, text string, about *wire.About) error {
	in, err := s.text(ctx, once, ticket, text, about, func(q *db.Queries, a all, now time.Time) (string, error) {
		t, ok := a.thread(ticket)
		if !ok {
			return "", ErrNotFound
		}
		if why := a.mayWrite(t, now); why != "" {
			return "", &RefusedError{Why: why}
		}
		if t.ClosedBy == lost {
			t.State, t.ClosedBy, t.ClosedAt, t.ReopenUntil = sending, "", 0, 0
			return t.Topic, q.TicketThreadPut(ctx, db.TicketThreadPutParams(t))
		}
		return t.Topic, nil
	})
	if err == nil && in != ticket {
		return ErrInput
	}
	return err
}

// letterID is the same for the same once, so that a request whose answer was lost makes no second letter.
func letterID(once string) string {
	if once == "" {
		return wire.NewID()
	}
	sum := sha256.Sum256([]byte("popcan-letter-once\n" + once))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:16]))
}

func (s *Service) text(ctx context.Context, once, ticket, text string, about *wire.About, may func(*db.Queries, all, time.Time) (string, error)) (string, error) {
	if text = wire.Clean(text); text == "" {
		return "", ErrEmpty
	}
	if wire.Size(text) > wire.MaxText {
		return "", ErrTooLong
	}
	now := s.now()
	row := db.TicketLetterAddParams{ID: letterID(once), Ticket: ticket, Kind: wire.KindText, Text: text, At: now.Unix()}
	if about != nil && (about.Version != "" || len(about.Articles) > 0 || len(about.Checks) > 0) {
		raw, err := json.Marshal(about)
		if err != nil {
			return "", ErrInput
		}
		row.About = string(raw)
	}
	// The topic of the talk is known only later and changes nothing about whether the letter fits.
	before, err := s.all(ctx, nil)
	if err != nil {
		return "", err
	}
	l, err := letterOf(db.TicketLetter{ID: row.ID, Ticket: row.Ticket, Kind: row.Kind, Topic: bundle.TopicOther, Text: row.Text, About: row.About, At: row.At})
	if err != nil {
		return "", ErrInput
	}
	if popID := before.box.PopID; popID != "" {
		switch err := s.o.Link.Fits(ctx, popID, l); {
		case errors.Is(err, wire.ErrInvalid), errors.Is(err, wire.ErrTooLarge):
			return "", ErrInput
		case err != nil:
			return "", err
		}
	}
	_, err = s.all(ctx, func(q *db.Queries, a all) error {
		if a.box.PopID != before.box.PopID {
			return errOtherID
		}
		if i := slices.IndexFunc(a.letters, func(l db.TicketLetter) bool { return l.ID == row.ID }); i >= 0 {
			if a.letters[i].Text != row.Text {
				return ErrInput
			}
			ticket = a.letters[i].Ticket
			return nil
		}
		var err error
		if row.Topic, err = may(q, a, now); err != nil {
			return err
		}
		return q.TicketLetterAdd(ctx, row)
	})
	if err != nil {
		return "", err
	}
	s.o.Log.Info("a letter to support was written", "ticket", wire.Number(ticket))
	s.wake()
	return ticket, nil
}

// CloseTalk asks popcan.app to close a talk. It stays as it is until a box says that it is closed.
func (s *Service) CloseTalk(ctx context.Context, ticket string) error {
	now := s.now()
	_, err := s.all(ctx, func(q *db.Queries, a all) error {
		t, ok := a.thread(ticket)
		if !ok {
			return ErrNotFound
		}
		if t.State == wire.StateClosed || t.State == wire.StateDeleted || a.closing(ticket, now) {
			return nil
		}
		return q.TicketLetterAdd(ctx, db.TicketLetterAddParams{ID: wire.NewID(), Ticket: ticket, Kind: wire.KindClose, At: now.Unix()})
	})
	if err == nil {
		s.wake()
	}
	return err
}

// DeleteTalk erases a talk here at once and at popcan.app with a letter.
func (s *Service) DeleteTalk(ctx context.Context, ticket string) error {
	now := s.now()
	_, err := s.all(ctx, func(q *db.Queries, a all) error {
		t, ok := a.thread(ticket)
		if !ok {
			return ErrNotFound
		}
		if t.State == wire.StateDeleted && t.ClosedBy == wire.ByYou {
			return nil
		}
		t.State, t.ClosedBy, t.ClosedAt, t.ReopenUntil, t.Said = wire.StateDeleted, wire.ByYou, now.Unix(), 0, 0
		return errors.Join(
			erase(ctx, q, ticket),
			q.TicketThreadPut(ctx, db.TicketThreadPutParams(t)),
			q.TicketLetterAdd(ctx, db.TicketLetterAddParams{ID: wire.NewID(), Ticket: ticket, Kind: wire.KindDelete, At: now.Unix()}),
		)
	})
	if err == nil {
		s.tell(ctx, false)
		s.wake()
	}
	return err
}

// Draft is a letter that is not written to the end. Opened are the articles the person looked at.
type Draft struct {
	Topic  string
	Text   string
	About  *wire.About
	Opened []string
}

// MaxDraft is how many bytes a draft may take, more than a letter, so that nothing typed is lost.
const MaxDraft = 4 * wire.MaxText

func (s *Service) SaveDraft(ctx context.Context, d Draft) error {
	if d.Topic != "" && !slices.Contains(bundle.Topics(), d.Topic) || len(d.Opened) > bundle.MaxArticles {
		return ErrInput
	}
	if len(d.Text) > MaxDraft {
		return ErrTooLong
	}
	about, err := json.Marshal(d.About)
	if err != nil || len(about) > MaxDraft {
		return ErrInput
	}
	opened, err := json.Marshal(d.Opened)
	if err != nil || len(opened) > MaxDraft {
		return ErrInput
	}
	return s.mine(ctx, func(q *db.Queries, b *db.TicketBox) error {
		if b.PopID == "" {
			return &RefusedError{Why: WhyNoID}
		}
		if d.Topic == "" && d.Text == "" && d.About == nil && len(d.Opened) == 0 {
			return q.TicketDraftClear(ctx)
		}
		return q.TicketDraftPut(ctx, db.TicketDraftPutParams{Topic: d.Topic, Text: d.Text, About: string(about), Articles: string(opened)})
	})
}

func readDraft(ctx context.Context, q *db.Queries) (*Draft, error) {
	row, err := q.TicketDraftGet(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // there is no draft
	}
	if err != nil {
		return nil, err
	}
	d := &Draft{Topic: row.Topic, Text: row.Text}
	return d, errors.Join(json.Unmarshal([]byte(row.About), &d.About), json.Unmarshal([]byte(row.Articles), &d.Opened))
}
