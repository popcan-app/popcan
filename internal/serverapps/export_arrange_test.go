package serverapps

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Arranges gives the manager an arranger over a provider.
func (m *Manager) Arranges(by oidc.Service) {
	m.o.OneSignIn = by
	m.arranger = newArranger(m)
}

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

func (m *Manager) AsksPopcan(ctx context.Context, app string) (bool, error) {
	return m.arranger.asksPopcan(ctx, app)
}

func ArrangeDue(p spec.Plan, row *db.ServerAppSignIn, settings []db.ServerAppSetting, address string, now time.Time) bool {
	return arrangeDue(p, row, settings, address, now)
}

var SumOfSignIn = sumOfSignIn
