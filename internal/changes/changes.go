package changes

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// Contacts is the collection of the address book.
	Contacts = "contacts"
	// Keep is how long a deleted object is remembered.
	Keep = 90 * 24 * time.Hour
	// MaxGone is how many deleted objects are remembered.
	MaxGone  = 100_000
	MaxBatch = 1000
)

// ErrStale is a state so old that not all changes since are known. Whoever has it reads everything again, from 0.
var ErrStale = errors.New("changes: not known that far back")

// Calendar is the collection of a calendar.
func Calendar(source, name string) string { return "calendar:" + source + ":" + name }

type Object struct {
	ID   string
	Gone bool
}

type Page struct {
	// State is what to ask with the next time.
	State   int64
	More    bool
	Objects []Object
}

// State is the counter of a collection. It grows with every change and is 0 for one that never had an object.
func State(ctx context.Context, q *db.Queries, collection string) (int64, error) {
	c, err := q.CollectionGet(ctx, collection)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return c.Rev, err
}

// Since lists what changed after a state, each object once and the latest change last. After 0 it lists all that is there.
func Since(ctx context.Context, q *db.Queries, collection string, state int64, limit int) (Page, error) {
	c, err := q.CollectionGet(ctx, collection)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Page{}, err
	}
	if state < 0 || state > c.Rev || state > 0 && state < c.Since {
		return Page{}, ErrStale
	}
	limit = min(max(limit, 1), MaxBatch)
	p := Page{State: c.Rev, Objects: []Object{}}
	add := func(id string, rev, gone int64) {
		if len(p.Objects) == limit {
			p.More = true
			return
		}
		p.Objects = append(p.Objects, Object{ID: id, Gone: gone == 1})
		if len(p.Objects) == limit {
			p.State = rev
		}
	}
	if state == 0 {
		rows, err := q.CollectionPresent(ctx, db.CollectionPresentParams{Collection: collection, Limit: int64(limit) + 1})
		if err != nil {
			return Page{}, err
		}
		for _, r := range rows {
			add(r.Object, r.Rev, r.Gone)
		}
	} else {
		rows, err := q.CollectionChanges(ctx, db.CollectionChangesParams{Collection: collection, Rev: state, Limit: int64(limit) + 1})
		if err != nil {
			return Page{}, err
		}
		for _, r := range rows {
			add(r.Object, r.Rev, r.Gone)
		}
	}
	if !p.More {
		p.State = c.Rev
	}
	return p, nil
}

// Prune forgets objects deleted long ago, and the oldest of too many.
func Prune(ctx context.Context, q *db.Queries, now time.Time) error {
	old, err := q.CollectionForgetUpTo(ctx, now.Add(-Keep).Unix())
	if err != nil {
		return err
	}
	crowd, err := q.CollectionCrowd(ctx, MaxGone)
	if err != nil {
		return err
	}
	upTo := max(old, crowd)
	if upTo == 0 {
		return nil
	}
	// First the mark, so that nobody is told that nothing was deleted when it was forgotten.
	if err := q.CollectionSince(ctx, upTo); err != nil {
		return err
	}
	if err := q.CollectionForget(ctx, upTo); err != nil {
		return err
	}
	return q.CollectionsEmptied(ctx)
}
