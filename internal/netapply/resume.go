package netapply

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
)

// resumePause keeps an exit that comes and goes from using up the few tries Android gives a download.
const resumePause = time.Minute

// barred is which apps the rules or a lost exit let nowhere. The phone sees only that they stay on the route.
type barred struct {
	ix    *netplan.Index
	uids  []int
	now   map[int]bool
	asked map[int]time.Time
}

func ledUIDs(p netplan.Plan) []int {
	own := map[int]bool{}
	for _, c := range p.Apps {
		if c.Route != nil {
			own[c.UID] = routed(c)
		}
	}
	out := []int{}
	for _, u := range p.Sidecar.UIDs {
		led, ok := own[u.UID]
		if led || !ok && p.Default != routing.ExitDirect {
			out = append(out, u.UID)
		}
	}
	return out
}

func (a *Applier) bars(s *netplan.Sidecar, uids []int) {
	a.bmu.Lock()
	defer a.bmu.Unlock()
	a.barred.ix, a.barred.uids = netplan.NewIndex(s), uids
}

// resume starts the waiting downloads of the apps that may reach the network again.
func (a *Applier) resume(ctx context.Context) {
	lost := map[string]bool{}
	for _, h := range a.Health() {
		lost[h.ID] = h.State == exits.Down || h.State == exits.Connecting
	}
	at := a.o.Now()
	a.bmu.Lock()
	b := &a.barred
	if b.ix == nil {
		a.bmu.Unlock()
		return
	}
	now, free := map[int]bool{}, []int{}
	for _, uid := range b.uids {
		d := b.ix.Decide(netplan.Conn{UID: uid, Time: at})
		exit := d.Exit
		if lost[exit] {
			exit = b.ix.Refused(d, netplan.ReasonDown)
		}
		switch {
		case exit == routing.ExitBlock:
			now[uid] = true
		case b.now[uid] && at.Sub(b.asked[uid]) < resumePause:
			now[uid] = true
		case b.now[uid]:
			free = append(free, uid)
		}
	}
	b.now = now
	if b.asked == nil {
		b.asked = map[int]time.Time{}
	}
	for _, uid := range free {
		b.asked[uid] = at
	}
	a.bmu.Unlock()
	if len(free) > 0 {
		go a.retryDownloads(ctx, free)
	}
}

func (a *Applier) retryDownloads(ctx context.Context, uids []int) {
	ctx, cancel := context.WithTimeout(ctx, DeviceWait)
	defer cancel()
	err := a.o.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		if !has(c.Hello().Features, deviceapi.FeatureDownloadsRetry) {
			return nil
		}
		for part := range slices.Chunk(uids, deviceapi.MaxDownloadsRetry) {
			if _, err := c.NetDownloadsRetry(ctx, part); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.o.Log.Debug("waiting downloads were not started", "err", err)
	}
}
