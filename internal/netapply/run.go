package netapply

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/traffic"
)

func (a *Applier) schedule(ctx context.Context, id string) {
	d := a.dev(id)
	d.dmu.Lock()
	if d.running {
		d.dirty = true
		if d.stop != nil {
			d.stop()
		}
		d.dmu.Unlock()
		return
	}
	d.running = true
	d.dmu.Unlock()
	go func() {
		defer func() {
			if recover() != nil {
				d.dmu.Lock()
				d.running = false
				d.dmu.Unlock()
			}
		}()
		for {
			_ = a.Apply(ctx, id)
			d.dmu.Lock()
			if !d.dirty || ctx.Err() != nil {
				d.running = false
				d.dmu.Unlock()
				return
			}
			d.dirty = false
			d.dmu.Unlock()
		}
	}()
}

func (a *Applier) Run(ctx context.Context) {
	scan := time.NewTicker(ScanEvery)
	poll := time.NewTicker(PollEvery)
	defer scan.Stop()
	defer poll.Stop()
	defer a.stopWatches()
	_ = a.ApplyExits(ctx)
	a.scan(ctx)
	for {
		select {
		case <-ctx.Done():
			_ = a.o.Network.Flush(context.WithoutCancel(ctx))
			return
		case <-a.signal:
			global, ids := a.takeKicks()
			if global {
				_ = a.ApplyExits(ctx)
				ids = a.connectedIDs()
			}
			for _, id := range ids {
				if a.isWatched(id) {
					a.schedule(ctx, id)
				}
			}
		case <-scan.C:
			a.scan(ctx)
			a.retry(ctx)
		case <-poll.C:
			a.poll(ctx)
			_ = a.o.Network.Flush(ctx)
		}
	}
}

func (a *Applier) isWatched(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.watched[id]
	return ok
}

func (a *Applier) connectedIDs() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, 0, len(a.watched))
	for id := range a.watched {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func (a *Applier) stopWatches() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, cancel := range a.watched {
		cancel()
		delete(a.watched, id)
	}
}

func (a *Applier) scan(ctx context.Context) {
	list, err := a.o.Fleet.List(ctx)
	if err != nil {
		return
	}
	for _, fd := range list {
		if (fd.Connected && !has(fd.Features, "net")) || (!fd.Connected && fd.State != devices.Running) {
			continue
		}
		d := a.dev(fd.ID)
		d.dmu.Lock()
		was := d.connected
		d.connected = fd.Connected
		d.dmu.Unlock()
		a.mu.Lock()
		_, ok := a.watched[fd.ID]
		var wctx context.Context
		if !ok {
			var cancel context.CancelFunc
			wctx, cancel = context.WithCancel(ctx)
			a.watched[fd.ID] = cancel
		}
		a.mu.Unlock()
		if !ok {
			go a.watch(wctx, fd.ID, fd.Connected)
		} else if fd.Connected && !was {
			a.Connected(fd.ID)
		}
	}
	for _, fd := range list {
		if !fd.Connected {
			d := a.dev(fd.ID)
			d.dmu.Lock()
			d.connected = false
			d.dmu.Unlock()
		}
	}
}

func (a *Applier) unwatch(id string) {
	a.mu.Lock()
	if cancel, ok := a.watched[id]; ok {
		cancel()
		delete(a.watched, id)
	}
	a.mu.Unlock()
}

func (a *Applier) hello(ctx context.Context, id string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, HelloWait)
	defer cancel()
	var features []string
	err := a.o.Fleet.Do(ctx, id, func(c *deviceapi.Client) error {
		features = slices.Clone(c.Hello().Features)
		return nil
	})
	return features, err
}

func (d *device) setEarly(features []string) {
	d.dmu.Lock()
	d.early = features
	d.dmu.Unlock()
}

func (a *Applier) answered(ctx context.Context, id string) bool {
	for {
		features, err := a.hello(ctx, id)
		if err == nil {
			if !has(features, "net") {
				return false
			}
			a.dev(id).setEarly(features)
			return true
		}
		if errors.Is(err, fleet.ErrNotRunning) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(AnswerEvery):
		}
	}
}

func (a *Applier) watch(ctx context.Context, id string, connected bool) {
	defer a.unwatch(id)
	d := a.dev(id)
	defer d.setEarly(nil)
	if !connected {
		if !a.answered(ctx, id) {
			return
		}
		a.Connected(id)
		a.schedule(ctx, id)
	}
	ch, cancel, err := a.o.Fleet.Subscribe(ctx, id)
	if err != nil {
		return
	}
	defer cancel()
	d.dmu.Lock()
	d.connected, d.early = true, nil
	d.dmu.Unlock()
	a.Connected(id)
	a.schedule(ctx, id)
	go a.events(ctx, id)
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			switch ev.Name {
			case deviceapi.EventNetUIDs:
				a.UIDs(id, ev.Data)
			case deviceapi.EventNetChanged:
				a.Available(id, ev.Data)
				continue
			case deviceapi.EventDeviceReady, fleet.EventReconnected:
				a.Connected(id)
			case deviceapi.EventNetHelper:
				if up, err := deviceapi.DecodeNetHelper(ev.Data); err == nil && up {
					a.Connected(id)
				}
			default:
				continue
			}
			a.schedule(ctx, id)
		}
	}
}

func (a *Applier) events(ctx context.Context, id string) {
	if a.o.Sidecar == nil {
		return
	}
	wait := time.Second
	for ctx.Err() == nil {
		if c, err := a.sidecar(ctx, id); err == nil {
			a.PollOne(ctx, id)
			opened := a.o.Now()
			_ = c.NetEvents(ctx, func(ev traffic.Event) { a.Ingest(id, ev) })
			if a.o.Now().Sub(opened) >= RetryMax {
				wait = time.Second
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, RetryMax)
	}
}

func (a *Applier) retry(ctx context.Context) {
	now := a.o.Now()
	for _, id := range a.connectedIDs() {
		d := a.dev(id)
		d.dmu.Lock()
		due := d.failures > 0 && !d.retryAt.After(now) && !d.running
		d.dmu.Unlock()
		if due {
			a.schedule(ctx, id)
		}
	}
}

func (a *Applier) poll(ctx context.Context) {
	if a.o.Sidecar == nil {
		return
	}
	for _, id := range a.connectedIDs() {
		d := a.dev(id)
		d.dmu.Lock()
		busy := d.polling
		d.polling = true
		d.dmu.Unlock()
		if busy {
			continue
		}
		go func() {
			defer func() {
				d.dmu.Lock()
				d.polling = false
				d.dmu.Unlock()
			}()
			a.PollOne(ctx, id)
		}()
	}
}

func (a *Applier) PollOne(ctx context.Context, id string) {
	c, err := a.sidecar(ctx, id)
	if err != nil {
		return
	}
	st, err := c.NetState(ctx)
	if err != nil {
		return
	}
	rec, err := a.o.Network.NetRecord(ctx, id)
	if err != nil {
		return
	}
	if st.Generation == 0 || st.Generation != rec.Applied {
		a.Force(id)
		a.schedule(ctx, id)
	}
}
