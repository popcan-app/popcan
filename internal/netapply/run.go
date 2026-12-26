package netapply

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

func (a *Applier) schedule(ctx context.Context) {
	d := &a.d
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
			_ = a.Apply(ctx)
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
	scan := time.NewTicker(cmp.Or(a.o.Scan, ScanEvery))
	poll := time.NewTicker(PollEvery)
	defer scan.Stop()
	defer poll.Stop()
	defer a.stopWatch()
	changed := a.changed()
	a.noteAway(ctx)
	_ = a.ApplyExits(ctx)
	a.scan(ctx)
	for {
		select {
		case <-ctx.Done():
			_ = a.o.Network.Flush(context.WithoutCancel(ctx))
			return
		case <-a.signal:
			if a.takeKick() {
				a.noteAway(ctx)
				_ = a.ApplyExits(ctx)
				if a.isWatched() {
					a.schedule(ctx)
				}
			}
		case <-changed:
			changed = a.changed()
			a.noteAway(ctx)
			a.back()
		case <-scan.C:
			a.scan(ctx)
			a.retry(ctx)
			if a.online() {
				a.resume(ctx)
			}
		case <-poll.C:
			a.poll(ctx)
			_ = a.o.Network.Flush(ctx)
		}
	}
}

func (a *Applier) isWatched() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.watched
}

func (a *Applier) online() bool {
	a.d.dmu.Lock()
	defer a.d.dmu.Unlock()
	return a.d.connected
}

func (a *Applier) stopWatch() {
	a.mu.Lock()
	cancel := a.watchCancel
	a.watched = false
	a.watchCancel = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *Applier) scan(ctx context.Context) {
	fd, err := a.o.Fleet.Get(ctx)
	if err != nil {
		return
	}
	d := &a.d
	if (fd.Connected && !has(fd.Features, "net")) || (!fd.Connected && fd.State != devices.Running) {
		// Nothing is applied to such a phone, however long its machine answers.
		a.setWaited("")
		if !fd.Connected {
			d.dmu.Lock()
			d.connected = false
			d.dmu.Unlock()
		}
		return
	}
	d.dmu.Lock()
	was := d.connected
	d.connected = fd.Connected
	d.dmu.Unlock()
	a.mu.Lock()
	ok := a.watched
	var wctx context.Context
	if !ok {
		var cancel context.CancelFunc
		wctx, cancel = context.WithCancel(ctx)
		a.watched = true
		a.watchCancel = cancel
	}
	a.mu.Unlock()
	if !ok {
		go a.watch(wctx, fd.Connected)
	} else if fd.Connected && !was {
		a.Connected()
	}
}

func (a *Applier) hello(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, HelloWait)
	defer cancel()
	var features []string
	err := a.o.Fleet.Do(ctx, func(c *deviceapi.Client) error {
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

func (a *Applier) answered(ctx context.Context) bool {
	for {
		features, err := a.hello(ctx)
		if err == nil {
			if !has(features, "net") {
				return false
			}
			a.d.setEarly(features)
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

func (a *Applier) watch(ctx context.Context, connected bool) {
	defer a.stopWatch()
	d := &a.d
	defer d.setEarly(nil)
	if !connected {
		if !a.answered(ctx) {
			return
		}
		a.Connected()
		a.schedule(ctx)
	}
	ch, cancel, err := a.o.Fleet.Subscribe(ctx)
	if err != nil {
		return
	}
	defer cancel()
	d.dmu.Lock()
	d.connected, d.early = true, nil
	d.dmu.Unlock()
	a.Connected()
	a.schedule(ctx)
	go a.events(ctx)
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
				a.UIDs(ev.Data)
			case deviceapi.EventNetChanged:
				a.Available(ev.Data)
				continue
			case deviceapi.EventDeviceReady, fleet.EventReconnected:
				a.Connected()
			case deviceapi.EventNetHelper:
				if up, err := deviceapi.DecodeNetHelper(ev.Data); err == nil && up {
					a.Connected()
				}
			default:
				continue
			}
			a.schedule(ctx)
		}
	}
}

func (a *Applier) events(ctx context.Context) {
	if a.o.Sidecar == nil {
		return
	}
	wait := time.Second
	for ctx.Err() == nil {
		if c, err := a.sidecar(ctx); err == nil {
			a.PollOne(ctx)
			opened := a.o.Now()
			_ = c.NetEvents(ctx, a.Ingest)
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
	if !a.isWatched() {
		return
	}
	now := a.o.Now()
	d := &a.d
	d.dmu.Lock()
	due := d.failures > 0 && !d.retryAt.After(now) && !d.running
	d.dmu.Unlock()
	if due {
		a.schedule(ctx)
	}
}

func (a *Applier) poll(ctx context.Context) {
	if a.o.Sidecar == nil || !a.isWatched() {
		return
	}
	d := &a.d
	d.dmu.Lock()
	busy := d.polling
	d.polling = true
	d.dmu.Unlock()
	if busy {
		return
	}
	go func() {
		defer func() {
			d.dmu.Lock()
			d.polling = false
			d.dmu.Unlock()
		}()
		a.PollOne(ctx)
	}()
}

func (a *Applier) PollOne(ctx context.Context) {
	c, err := a.sidecar(ctx)
	if err != nil {
		return
	}
	st, err := c.NetState(ctx)
	if err != nil {
		return
	}
	rec, err := a.o.Network.NetRecord(ctx)
	if err != nil {
		return
	}
	if st.Generation == 0 || st.Generation != rec.Applied {
		a.Force()
		a.schedule(ctx)
	}
}
