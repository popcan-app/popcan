package views

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

// brokenBy are the errors of a drawing that the values it was given may have caused.
var brokenBy = []error{
	scripthost.ErrScript, scripthost.ErrCapability, scripthost.ErrTooLarge, scripthost.ErrPending,
	ErrInvalid, widgetdef.ErrInvalid, widgetdef.ErrState, pagedef.ErrInvalid,
}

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

// Drawable says whether the view that draws a widget may run as its code is now: widgets.ErrNotApproved while that waits
// for the owner, widgets.ErrNoFunction when there is no such view.
func (s *Service) Drawable(ctx context.Context, slug, id string) error {
	return s.drawable(ctx, slug, func(f skills.Function) bool {
		return f.View.Kind == scripthost.ViewWidget && skills.WidgetID(slug, f) == id
	})
}

func (s *Service) drawable(ctx context.Context, slug string, is func(skills.Function) bool) error {
	sk, err := s.Skills.Get(ctx, slug)
	if errors.Is(err, skills.ErrNotFound) {
		return widgets.ErrNoFunction
	}
	if err != nil {
		return err
	}
	i := slices.IndexFunc(sk.Functions, func(f skills.Function) bool { return f.View != nil && is(f) })
	if i < 0 {
		return widgets.ErrNoFunction
	}
	if sk.Functions[i].WaitsOwner() {
		return widgets.ErrNotApproved
	}
	return nil
}

// drawAnew draws a view with its initial values after its kept ones broke a drawing, and forgets those when it worked.
// Otherwise nothing changes: the values were not the reason.
func (s *Service) drawAnew(ctx context.Context, v view, all []view, why error) bool {
	if len(v.state) == 0 || !slices.ContainsFunc(brokenBy, func(e error) bool { return errors.Is(why, e) }) {
		return false
	}
	v.broke, v.state = v.state, nil
	data, err := s.dataVersion(ctx, v)
	if err != nil {
		return false
	}
	v.data = data
	raw, err := s.Skills.Render(ctx, v.slug, v.Name, v.params(), nil)
	if err != nil || s.publish(ctx, v, raw, all) != nil {
		return false
	}
	s.Log.Warn("a view could not be drawn with its kept values and starts anew", "skill", v.slug, "view", v.Name)
	return true
}

// ChangePage does a tap on a value a page keeps for the params of query, together with record, and has the page drawn
// again. It answers false when the value is as asked already. A page or a value that went is ErrNotFound, a step past its
// end widgetdef.ErrStateLimit, code that may not run now as Drawable says.
func (s *Service) ChangePage(ctx context.Context, slug, name, query string, t widgetdef.StateTap, record func(*db.Queries) error) (bool, error) {
	if err := s.drawable(ctx, slug, func(f skills.Function) bool { return f.View.Kind == scripthost.ViewPage && f.Name == name }); err != nil {
		return false, err
	}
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

// putPage stores a drawn page and keeps of its values those it still names, without those that broke a drawing.
func (s *Service) putPage(ctx context.Context, row db.PutRenderedViewParams, states, broke widgetdef.States) error {
	return s.Tx(ctx, func(q *db.Queries) error {
		if err := q.PutRenderedView(ctx, row); err != nil {
			return err
		}
		r, err := q.GetPageView(ctx, db.GetPageViewParams{Skill: row.Skill, Name: row.Name, Size: row.Size})
		if err != nil {
			return err
		}
		kept := widgetdef.ReadKept(r.State).Without(broke).Declare(states).Encode()
		if kept == r.State {
			return nil
		}
		return q.SetPageState(ctx, db.SetPageStateParams{State: kept, Skill: row.Skill, Name: row.Name, Size: row.Size})
	})
}
