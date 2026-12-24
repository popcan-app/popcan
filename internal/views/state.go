package views

import (
	"context"
	"database/sql"
	"errors"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

// state is what the owner's taps left of the values a view reads with useState: of its widget, or of the page with its
// params.
func (s *Service) state(ctx context.Context, v view) (widgetdef.States, error) {
	switch v.View.Kind {
	case scripthost.ViewWidget:
		return s.Widgets.States(ctx, owner(v.slug), v.id)
	case scripthost.ViewPage:
		r, _ := v.row()
		return widgetdef.ReadKept(r.State).Values, nil
	}
	return nil, nil
}

// ChangePage does a tap on a value a page keeps for the params of query, together with record, and has the page drawn
// again. It answers false when the value is as asked already. A page or a value that went is ErrNotFound, a step past its
// end widgetdef.ErrStateLimit.
func (s *Service) ChangePage(ctx context.Context, slug, name, query string, t widgetdef.StateTap, record func(*db.Queries) error) (bool, error) {
	var changed bool
	err := s.Tx(ctx, func(q *db.Queries) error {
		r, err := q.GetPageView(ctx, db.GetPageViewParams{Skill: slug, Name: name, Size: query})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		kept, moved, err := widgetdef.ReadKept(r.State).Apply(t)
		if errors.Is(err, widgetdef.ErrState) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := record(q); err != nil || !moved {
			return err
		}
		changed = true
		return q.SetPageState(ctx, db.SetPageStateParams{State: kept.Encode(), Skill: slug, Name: name, Size: query})
	})
	if err != nil {
		return false, err
	}
	if changed {
		s.Touch(slug)
	}
	return changed, nil
}

// putPage stores a drawn page and keeps of its values those it still names.
func (s *Service) putPage(ctx context.Context, row db.PutRenderedViewParams, states widgetdef.States) error {
	return s.Tx(ctx, func(q *db.Queries) error {
		if err := q.PutRenderedView(ctx, row); err != nil {
			return err
		}
		r, err := q.GetPageView(ctx, db.GetPageViewParams{Skill: row.Skill, Name: row.Name, Size: row.Size})
		if err != nil {
			return err
		}
		kept := widgetdef.ReadKept(r.State).Declare(states).Encode()
		if kept == r.State {
			return nil
		}
		return q.SetPageState(ctx, db.SetPageStateParams{State: kept, Skill: row.Skill, Name: row.Name, Size: row.Size})
	})
}
