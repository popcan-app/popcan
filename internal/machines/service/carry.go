package service

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

const (
	// lentWithin is less than a round waits for a connection, reviveWithin how long a side may take to come up again.
	lentWithin   = 12 * time.Second
	reviveWithin = 2 * time.Minute
)

// Carrier copies the data of an app or of the phone between two machines. here answers what runs the apps of this one.
func (s *Service) Carrier(here func(ctx context.Context) (run.Runtime, error)) carry.Opener {
	return &carrier{s: s, here: here}
}

type carrier struct {
	s    *Service
	here func(ctx context.Context) (run.Runtime, error)
}

// side is one end of one folder of a copy.
type side struct {
	start func(ctx context.Context) (carry.Dial, error)
	end   func(ctx context.Context) error
	// at is the machine that lends its connections, not valid for this one.
	at netip.Addr
	// close lets go of what the two need, nil for nothing.
	close func() error
}

func (c *carrier) side(ctx context.Context, j carry.Job, slot carry.Slot, d devices.Carry) (side, error) {
	at := netip.Addr{}
	if slot.Machine != "" {
		row, err := c.s.one(ctx, slot.Machine)
		if err != nil {
			return side{}, err
		}
		if at, err = netip.ParseAddr(row.Address); err != nil {
			return side{}, err
		}
	}
	if j.App == "" {
		return c.phone(ctx, slot, d, at)
	}
	if slot.Machine != "" {
		a, err := c.s.apps(ctx, slot.Machine)
		if err != nil {
			return side{}, err
		}
		return side{
			at: at,
			start: func(ctx context.Context) (carry.Dial, error) {
				return nil, a.StartCarry(ctx, j.App, slot.Placement, wire.Carry(d))
			},
			end: func(ctx context.Context) error { return a.EndCarry(ctx, j.App, slot.Placement, d) },
		}, nil
	}
	rt, err := c.here(ctx)
	if err != nil {
		return side{}, err
	}
	r, err := run.CarriesOf(rt)
	return side{
		start: func(ctx context.Context) (carry.Dial, error) {
			to, err := r.StartCarry(ctx, j.App, slot.Placement, d)
			return carry.Dial(to), err
		},
		end: func(ctx context.Context) error { return r.EndCarry(ctx, j.App, slot.Placement, d) },
	}, err
}

func (c *carrier) phone(ctx context.Context, slot carry.Slot, d devices.Carry, at netip.Addr) (side, error) {
	id := c.s.o.Phone
	if slot.Machine != "" {
		p, shut, err := c.s.PhoneAt(ctx, slot.Machine, slot.Placement)
		if err != nil {
			return side{}, err
		}
		far, ok := p.(*remote.Provider)
		if !ok {
			return side{}, errors.Join(errors.ErrUnsupported, shut())
		}
		return side{
			at: at, close: shut,
			start: func(ctx context.Context) (carry.Dial, error) {
				return nil, far.StartCarry(ctx, id, wire.Carry(d))
			},
			end: func(ctx context.Context) error { return far.EndCarry(ctx, id, wire.Carry(d)) },
		}, nil
	}
	if c.s.carrier == nil {
		return side{}, errors.ErrUnsupported
	}
	return side{
		start: func(ctx context.Context) (carry.Dial, error) {
			to, err := c.s.carrier.StartCarry(ctx, id, d)
			return carry.Dial(to), err
		},
		end: func(ctx context.Context) error { return c.s.carrier.EndCarry(ctx, id, d.Job) },
	}, nil
}

func parts(j carry.Job) []carry.Part {
	if j.App == "" {
		return []carry.Part{{Deep: j.Deep}}
	}
	return j.Parts
}

func words(d []string) []string {
	if d == nil {
		return []string{}
	}
	return d
}

func (c *carrier) Open(ctx context.Context, j carry.Job) (carry.Carrying, error) {
	life, stop := context.WithCancel(c.s.ctx)
	out := &carrying{stop: stop}
	for i, x := range parts(j) {
		p := &carry.Carrier{Streams: link.CopyStreams, Over: j.Over, Log: c.s.o.Log}
		for _, y := range []struct {
			does devices.Side
			slot carry.Slot
			to   *carry.Dial
		}{{devices.Take, j.To, &p.To}, {devices.Give, j.From, &p.From}} {
			e, err := c.side(ctx, j, y.slot, devices.Carry{Job: j.ID, Side: y.does, Deep: words(x.Deep), Part: i, Drop: []string{}})
			if err == nil {
				*y.to, err = c.bring(ctx, life, out, carry.PartOf(j.ID, i), e)
			}
			if err != nil {
				_ = out.Close()
				return nil, err
			}
		}
		out.parts = append(out.parts, p)
		out.about = append(out.about, x)
	}
	return out, nil
}

// bring starts a side and answers how to reach it. One that is not reached is started again: its machine may have.
func (c *carrier) bring(ctx, life context.Context, out *carrying, name string, e side) (carry.Dial, error) {
	r := &reached{side: e, life: life}
	if e.close != nil {
		out.ends = append(out.ends, func() { _ = e.close() })
	}
	if e.at.IsValid() {
		lent, end := c.s.copies.Open(name, e.at)
		out.ends = append(out.ends, end)
		r.dial = func(ctx context.Context) (net.Conn, error) {
			ctx, stop := context.WithTimeout(ctx, lentWithin)
			defer stop()
			return lent(ctx)
		}
	}
	return r.open, r.begin(ctx)
}

type reached struct {
	side
	life context.Context

	mu     sync.Mutex
	dial   carry.Dial
	coming bool
	full   bool
}

func (r *reached) begin(ctx context.Context) error {
	to, err := r.start(ctx)
	if err == nil && to != nil {
		r.mu.Lock()
		r.dial = to
		r.mu.Unlock()
	}
	return err
}

func (r *reached) open(ctx context.Context) (net.Conn, error) {
	r.mu.Lock()
	dial := r.dial
	r.mu.Unlock()
	c, err := dial(ctx)
	if err == nil || r.life.Err() != nil {
		return c, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.full {
		return nil, carry.ErrRoom
	}
	if !r.coming {
		r.coming = true
		go func() {
			ctx, stop := context.WithTimeout(r.life, reviveWithin)
			defer stop()
			err := r.begin(ctx)
			r.mu.Lock()
			defer r.mu.Unlock()
			r.coming, r.full = false, errors.Is(err, run.ErrDisk)
		}()
	}
	return nil, err
}

// End ends every side it can reach and says what went wrong first.
func (c *carrier) End(ctx context.Context, j carry.Job) error {
	errs := make([]error, 2*len(parts(j)))
	var wg sync.WaitGroup
	for i := range parts(j) {
		for k, x := range []struct {
			does devices.Side
			slot carry.Slot
		}{{devices.Take, j.To}, {devices.Give, j.From}} {
			// A side that says nothing does not keep the other one waiting.
			wg.Go(func() {
				d := devices.Carry{Job: j.ID, Side: x.does, Deep: []string{}, Part: i, Drop: []string{}}
				e, err := c.side(ctx, j, x.slot, d)
				if err == nil {
					err = e.end(ctx)
				}
				if e.close != nil {
					err = errors.Join(err, e.close())
				}
				errs[2*i+k] = err
			})
		}
	}
	wg.Wait()
	return errors.Join(errs...)
}

// carrying is all folders of one job, one after another.
type carrying struct {
	parts []*carry.Carrier
	about []carry.Part
	ends  []func()
	stop  func()
}

func (c *carrying) Close() error {
	c.stop()
	for _, end := range c.ends {
		end()
	}
	return nil
}

func (c *carrying) Moved() (n int64) {
	for _, p := range c.parts {
		n += p.Moved()
	}
	return n
}

func (c *carrying) Sizes(ctx context.Context) (from, to carry.Size, err error) {
	for i, p := range c.parts {
		a, b, err := p.Sizes(ctx)
		if err != nil {
			return from, to, err
		}
		b.Taken = c.about[i].Shared && b.Files > c.about[i].Made
		if i == 0 {
			from, to = a, b
			continue
		}
		from, to = add(from, a), add(to, b)
	}
	return from, to, nil
}

func add(a, b carry.Size) carry.Size {
	return carry.Size{Files: a.Files + b.Files, Disk: a.Disk + b.Disk, Free: min(a.Free, b.Free), Inodes: min(a.Inodes, b.Inodes), Now: min(a.Now, b.Now), Taken: a.Taken || b.Taken}
}

func (c *carrying) Warm(ctx context.Context) error {
	from, to, err := c.Sizes(ctx)
	if err != nil {
		return err
	}
	if err := carry.Fits(from, to); err != nil {
		return err
	}
	for _, p := range c.parts {
		if err := p.Warm(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (c *carrying) each(do func(i int, p *carry.Carrier) (carry.Report, error)) (carry.Report, error) {
	var all carry.Report
	for i, p := range c.parts {
		r, err := do(i, p)
		all.Files, all.Bytes, all.Different, all.LeftOut = all.Files+r.Files, all.Bytes+r.Bytes, all.Different+r.Different, all.LeftOut+r.LeftOut
		all.Deep, all.Differences = all.Deep || r.Deep, append(all.Differences, r.Differences...)
		if err != nil {
			return all, err
		}
	}
	return all, nil
}

func (c *carrying) Last(ctx context.Context, since int64) (carry.Report, error) {
	return c.each(func(_ int, p *carry.Carrier) (carry.Report, error) { return p.Last(ctx, since) })
}

func (c *carrying) Compare(ctx context.Context) (carry.Report, error) {
	return c.each(func(i int, p *carry.Carrier) (carry.Report, error) { return p.Compare(ctx, len(c.about[i].Deep) > 0) })
}

// LineSpeed is what a copy between two machines can have, in bits a second: it goes through this one, so the slower line
// counts. 0 is a line that was never measured.
func (s *Service) LineSpeed(ctx context.Context, from, to string) int64 {
	least := int64(0)
	for _, id := range []string{from, to} {
		if id == "" {
			continue
		}
		row, err := s.one(ctx, id)
		if err != nil {
			return 0
		}
		f, err := s.farOf(row)
		if err != nil {
			return 0
		}
		f.mu.Lock()
		speed := f.said.Speed
		f.mu.Unlock()
		if speed == 0 {
			return 0
		}
		if least == 0 || speed < least {
			least = speed
		}
	}
	return least
}
