package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/store/db"
)

// unfinished says that the data at a machine is a copy that did not come to its end. The machine itself knows it, since
// everything here can be of an older time.
func unfinished(ctx context.Context, p devices.Provider) (bool, error) {
	mark, err := markOf(ctx, p)
	return mark.Half, err
}

func markOf(ctx context.Context, p devices.Provider) (devices.Mark, error) {
	c, ok := devices.As[devices.CopyMarker](p)
	if !ok {
		return devices.Mark{}, nil
	}
	return c.Mark(ctx, PhoneID)
}

func (t *trip) complete(ctx context.Context) error {
	c, ok := devices.As[devices.CopyMarker](t.to)
	if !ok {
		return errors.ErrUnsupported
	}
	return c.Whole(ctx, PhoneID, t.id)
}

func refuseHalf(ctx context.Context, p devices.Provider) error {
	half, err := unfinished(ctx, p)
	if err == nil && half {
		err = moveFails{code: codeUnfinished}
	}
	return err
}

func (m *Mover) halfAt(ctx context.Context, key string) (bool, error) {
	p, free, err := m.o.Ground.PhoneAt(ctx, key, 1)
	if err != nil {
		return false, err
	}
	defer func() { _ = free() }()
	short, stop := context.WithTimeout(ctx, offAsk)
	defer stop()
	return unfinished(short, p)
}

type facts interface {
	Facts(ctx context.Context) (wire.Facts, error)
}

// named is the highest number a machine knows of the phone, also when none lies there, 0 when it does not say. This server
// may have forgotten numbers it gave, and never gives one of them again.
func (m *Mover) named(ctx context.Context, p devices.Provider) int64 {
	n := int64(0)
	if x, ok := p.(facts); ok {
		if f, err := x.Facts(ctx); err == nil {
			n = f.Placed
		}
	}
	if mark, err := markOf(ctx, p); err == nil {
		n = max(n, mark.Number)
	}
	if n <= 0 {
		return 0
	}
	if err := m.o.Store.Q.PhonePlacementRaise(ctx, db.PhonePlacementRaiseParams{Placement: n, ID: PhoneID}); err != nil {
		m.o.Log.Warn("the number a machine has for the phone was not kept", "error", err)
		return 0
	}
	return n
}

// learn comes before a new number is given to the phone at a machine.
func (m *Mover) learn(ctx context.Context, key string) {
	p, free, err := m.o.Ground.PhoneAt(ctx, key, 1)
	if err != nil {
		return
	}
	defer func() { _ = free() }()
	short, stop := context.WithTimeout(ctx, offAsk)
	defer stop()
	m.named(short, p)
}

// endLost ends the containers of a copy whose job this server does not know, once for each machine it meets.
func (m *Mover) endLost(ctx context.Context, key string, p devices.Provider) error {
	c, ok := devices.As[devices.CopyMarker](p)
	if !ok || m.met[key] {
		return nil
	}
	err := c.DropCarry(ctx, PhoneID)
	if err == nil {
		m.met[key] = true
	}
	return err
}

// guard ends the start of an old side when the machine that was said to be off answers after all.
func (t *trip) guard(ctx context.Context) (context.Context, func()) {
	if t.kind != machines.PhoneReclaims || !t.d.Off {
		return ctx, func() {}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(t.each):
			}
			short, stop := context.WithTimeout(wire.Anew(ctx), offNow)
			_, err := t.from.Get(short, PhoneID)
			stop()
			if err == nil || errors.Is(err, devices.ErrNotFound) {
				cancel(moveFails{code: codeReturned})
				return
			}
		}
	}()
	return ctx, func() { cancel(nil); <-done }
}

// hush stops the phone of a machine that was said to be off and comes back right after another one was started. An order
// with the number of that time does nothing once the phone moved there again.
func (m *Mover) hush(ctx context.Context, at carry.Slot) {
	m.hushes.Go(func() {
		ctx, stop := context.WithTimeout(wire.Anew(ctx), m.minute)
		defer stop()
		for !m.off(ctx, at) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(m.each):
			}
		}
	})
}

func (m *Mover) off(ctx context.Context, at carry.Slot) bool {
	p, free, err := m.o.Ground.PhoneAt(ctx, at.Machine, at.Placement)
	if err != nil {
		return errors.Is(err, machines.ErrNotFound)
	}
	defer func() { _ = free() }()
	d, err := p.Get(ctx, PhoneID)
	if err == nil && d.State != devices.Stopped && d.State != devices.Failed {
		m.o.Log.Warn("a machine that was said to be off is on, and its phone is stopped", "machine", at.Machine)
		err = p.Stop(ctx, PhoneID)
	}
	return err == nil || errors.Is(err, devices.ErrNotFound) || dismissed(err)
}

// Look is for a machine that came back: what lies there is looked at now and not within a minute.
func (m *Mover) Look() { m.kick() }

// copiedAt is what the last whole copy between two machines went with, in bytes a second. A measured line says less: other
// work shares it, and rsync has its own pace.
func copiedAt(jobs []db.ServerJob, from, to string) int64 {
	for _, j := range jobs {
		var d moveData
		if json.Unmarshal([]byte(j.Data), &d) != nil || d.Based || d.WarmFor <= 0 || d.Warmed < copyTells || 2*d.Warmed < d.All {
			continue
		}
		if a, b := d.From.Machine, d.To.Machine; a == from && b == to || a == to && b == from {
			return max(1, d.Warmed*1000/d.WarmFor)
		}
	}
	return 0
}
