package helper

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	apprun "github.com/popcan-app/popcan/internal/serverapps/run"
)

// lendsMost is longer than any copy may take, for a main machine that forgot one.
const lendsMost = 26 * time.Hour

// lending is one socket of a copy that is lent to the main machine.
type lending struct {
	stop  context.CancelFunc
	phone bool
}

// carryPhone and carryApp bring one side of a copy up and lend its socket to the main machine, or end that.
func (h *Helper) carryPhone(ctx context.Context, e *entry, a wire.Phone) error {
	p, ok := devices.As[devices.DataCarrier](h.o.Phone)
	if !ok {
		return errors.ErrUnsupported
	}
	name := carry.PartOf(a.Carry.Job, 0)
	if e.Order.Kind == wire.PhoneCarryEnd {
		h.unlend(name)
		return p.EndCarry(ctx, a.ID, a.Carry.Job)
	}
	dial, err := p.StartCarry(ctx, a.ID, devices.Carry(*a.Carry))
	if err != nil {
		return err
	}
	return h.lend(name, dial, true)
}

// copied is what follows a copy: it is whole, it is in use, or nobody knows its job any more.
func (h *Helper) copied(ctx context.Context, e *entry, a wire.Phone) error {
	m, ok := devices.As[devices.CopyMarker](h.o.Phone)
	if !ok {
		return errors.ErrUnsupported
	}
	if e.Order.Kind == wire.PhoneWhole {
		return m.Whole(ctx, a.ID, a.Carry.Job)
	}
	if e.Order.Kind == wire.PhoneUsed {
		return m.Used(ctx, a.ID, e.Order.Placement)
	}
	h.mu.Lock()
	for name, l := range h.lends {
		if l.phone {
			l.stop()
			delete(h.lends, name)
		}
	}
	h.mu.Unlock()
	return m.DropCarry(ctx, a.ID)
}

func (h *Helper) carryApp(ctx context.Context, e *entry, a wire.App) error {
	r, err := apprun.CarriesOf(h.o.Apps)
	if err != nil {
		return err
	}
	name := carry.PartOf(a.Carry.Job, a.Carry.Part)
	if e.Order.Kind == wire.AppCarryEnd {
		h.unlend(name)
		return r.EndCarry(ctx, a.App, e.Order.Placement, devices.Carry(*a.Carry))
	}
	dial, err := r.StartCarry(ctx, a.App, e.Order.Placement, devices.Carry(*a.Carry))
	if err != nil {
		return err
	}
	return h.lend(name, dial, false)
}

func (h *Helper) unlend(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if l := h.lends[name]; l != nil {
		l.stop()
		delete(h.lends, name)
	}
}

// lend keeps connections to a socket here ready at the main machine until that says that the job is over. One that is
// lent already goes on.
func (h *Helper) lend(name string, socket devices.Dial, phone bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.base.Err() != nil {
		return devices.ErrUnavailable
	}
	if h.lends[name] != nil {
		return nil
	}
	ctx, stop := context.WithTimeout(h.base, lendsMost)
	l := &lending{stop, phone}
	if h.lends == nil {
		h.lends = map[string]*lending{}
	}
	h.lends[name] = l
	h.works.Go(func() {
		defer stop()
		err := carry.Lend(ctx, name, func(ctx context.Context) (net.Conn, error) {
			return h.dial(ctx, netip.AddrPortFrom(wire.Main, wire.PortCopies).String())
		}, carry.Dial(socket))
		if ctx.Err() == nil {
			h.o.Log.Info("a copy between machines is over", "copy", name, "why", err)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.lends[name] == l {
			delete(h.lends, name)
		}
	})
	return nil
}
