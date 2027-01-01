package desk

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/store/db"
)

var kept = []appposts.State{appposts.Wanted, appposts.Begun, appposts.Waiting, appposts.Failed, appposts.Yours, appposts.Hand}

func (d *Desk) Way(ctx context.Context, app string, kind appposts.Kind) (appposts.Way, error) {
	r, err := d.o.Store.Q.AppPostWayGet(ctx, db.AppPostWayGetParams{App: app, Kind: string(kind)})
	if errors.Is(err, sql.ErrNoRows) {
		return appposts.Way{State: appposts.New}, nil
	}
	if err != nil {
		return appposts.Way{}, err
	}
	at := func(n int64) time.Time {
		if n == 0 {
			return time.Time{}
		}
		return time.Unix(n, 0)
	}
	return appposts.Way{State: appposts.State(r.State), Why: appposts.Why(r.Why), Tried: at(r.TriedAt), Came: at(r.CameAt)}, nil
}

func (d *Desk) SetWay(ctx context.Context, app string, kind appposts.Kind, state appposts.State, why appposts.Why) error {
	good := why == ""
	if state == appposts.Failed {
		good = why == appposts.WhySilent || why == appposts.WhyRefused
	}
	if !good || !slices.Contains(kept, state) || kind != appposts.Message && kind != appposts.Mail {
		return appposts.ErrInvalid
	}
	if _, err := d.o.Store.Q.ServerAppGet(ctx, app); errors.Is(err, sql.ErrNoRows) {
		return appposts.ErrNoApp
	}
	tried := int64(0)
	if state == appposts.Failed {
		tried = d.o.Now().Unix()
	}
	return d.o.Store.Q.AppPostWayPut(ctx, db.AppPostWayPutParams{App: app, Kind: string(kind), State: string(state), Why: string(why), TriedAt: tried})
}

func (d *Desk) Prove(ctx context.Context, app string, kind appposts.Kind, try func(context.Context) error) (bool, error) {
	came := make(chan struct{}, 1)
	at := way{app, kind}
	d.mu.Lock()
	d.proofs[at] = append(d.proofs[at], came)
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.proofs[at] = slices.DeleteFunc(d.proofs[at], func(c chan struct{}) bool { return c == came }); len(d.proofs[at]) == 0 {
			delete(d.proofs, at)
		}
	}()
	if err := try(ctx); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, errors.Join(err, d.SetWay(ctx, app, kind, appposts.Failed, appposts.WhyRefused))
	}
	t := time.NewTimer(d.wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-t.C:
		return false, d.SetWay(ctx, app, kind, appposts.Failed, appposts.WhySilent)
	case <-came:
		return true, d.o.Store.Q.AppPostWayTried(ctx, db.AppPostWayTriedParams{TriedAt: d.o.Now().Unix(), App: app, Kind: string(kind)})
	}
}

func (d *Desk) proving(at way) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.proofs[at]) > 0
}

func (d *Desk) proved(at way) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.proofs[at] {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}
