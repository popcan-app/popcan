package serverapps

import (
	"context"
	"slices"
)

// ArrangeFrom does the steps of an arrangement from one on, as the job does them. It answers the step that did not end well.
func (m *Manager) ArrangeFrom(ctx context.Context, app string, from Step, first bool) (Step, error) {
	w := &work{m: m, app: app, kind: Arrange}
	if !first {
		w.d.Old = "before"
	}
	steps := Steps[Arrange]
	for _, s := range steps[slices.Index(steps, from):] {
		w.step = s
		if err := m.arranger.part().perform(ctx, w); err != nil {
			return s, err
		}
		if ctx.Err() != nil {
			return s, ctx.Err()
		}
	}
	return "", nil
}

func (m *Manager) OneSignIn(ctx context.Context, app string) (*ServerAppOneSignIn, error) {
	return m.arranger.state(ctx, app)
}

func (m *Manager) OpenByRound(ctx context.Context, app string, v Visit) (Entry, error) {
	return m.arranger.open(ctx, app, v)
}

func (m *Manager) ArrangementRestored(ctx context.Context, app string, copied int64) error {
	return m.arranger.restored(ctx, app, copied)
}

// LooksIn is Popcan's own look at an app. instead: it went by the password.
func (m *Manager) LooksIn(ctx context.Context, app string) (instead bool, err error) {
	e, err := m.visits(ctx, app)
	return e.instead, err
}

func (m *Manager) AsksPopcan(ctx context.Context, app string) (bool, error) {
	return m.arranger.asksPopcan(ctx, app)
}

// Unfollowed is a server that begins no arrangement by itself. It is said before Run.
func (m *Manager) Unfollowed() { m.follow = func(context.Context) {} }
