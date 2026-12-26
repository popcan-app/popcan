package service

import (
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/apptest"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
)

// says lends sockets that say one word and end.
type says struct {
	word   string
	starts atomic.Int32
	silent atomic.Bool
}

func (s *says) dial(ctx context.Context) (net.Conn, error) {
	if s.silent.Load() {
		return nil, run.ErrUnavailable
	}
	a, b := net.Pipe()
	go func() { _, _ = io.WriteString(b, s.word); _ = b.Close() }()
	return a, ctx.Err()
}

func (s *says) start() run.Dial {
	s.starts.Add(1)
	s.silent.Store(false)
	return s.dial
}

type farSide struct {
	*apptest.Fake
	*says
}

func (f farSide) StartCarry(ctx context.Context, app string, placement int64, c run.Carry) (run.Dial, error) {
	if _, err := f.Fake.StartCarry(ctx, app, placement, c); err != nil {
		return nil, err
	}
	return f.start(), nil
}

type hereSide struct {
	*runtest.Fake
	*says
}

func (f hereSide) StartCarry(ctx context.Context, app string, placement int64, c run.Carry) (run.Dial, error) {
	if _, err := f.Fake.StartCarry(ctx, app, placement, c); err != nil {
		return nil, err
	}
	return f.start(), nil
}

func word(t *testing.T, dial carry.Dial) string {
	t.Helper()
	var out string
	until(t, "a connection of the copy", func() bool {
		c, err := dial(t.Context())
		if err != nil {
			return false
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		b, _ := io.ReadAll(c)
		out = string(b)
		return out != ""
	})
	return out
}

func TestACopyOfAnAppGoesThroughTheTunnel(t *testing.T) {
	t.Parallel()
	n := machinetest.NewNet(51)
	p := begin(t, n, mainAt, t.TempDir(), machinetest.NewClock())
	far, here := farSide{&apptest.Fake{Fake: runtest.NewFake(time.Now)}, &says{word: "far"}}, hereSide{runtest.NewFake(time.Now), &says{word: "here"}}
	m := newMachine(t, n)
	m.apps = far
	if _, err := m.join(p.code().Command); err != nil {
		t.Fatal(err)
	}
	m.run()
	until(t, "the machine works", func() bool { return p.server(m.id).State == "works" })
	if p.allow(m.id, wire.PortCopies) {
		t.Fatal("the port of copies is open without one")
	}
	o := p.Carrier(func(context.Context) (run.Runtime, error) { return here, nil })
	j := carry.Job{ID: "sjob_aaaaaaaaaaaaaaaa", App: "notes", From: carry.Slot{Placement: 1}, To: carry.Slot{Machine: m.id, Placement: 2}, Parts: []carry.Part{{Deep: []string{"pg"}}, {Shared: true, Made: 1}}}
	c, err := o.Open(t.Context(), j)
	if err != nil {
		t.Fatal(err)
	}
	if !p.allow(m.id, wire.PortCopies) {
		t.Fatal("the port of copies is closed for a machine of the job")
	}
	parts := c.(*carrying).parts
	if len(parts) != 2 {
		t.Fatal(len(parts))
	}
	for _, x := range parts {
		if a, b := word(t, x.From), word(t, x.To); a != "here" || b != "far" {
			t.Fatalf("%q %q", a, b)
		}
	}
	here.silent.Store(true)
	starts := here.starts.Load()
	if word(t, parts[0].From) != "here" || here.starts.Load() == starts {
		t.Fatal("a side that ended was not started again")
	}
	if err := m.end(); err != nil {
		t.Fatal(err)
	}
	m.run()
	starts = far.starts.Load()
	for _, x := range parts {
		if word(t, x.To) != "far" {
			t.Fatal("the helper that began again lends nothing")
		}
	}
	if far.starts.Load() == starts {
		t.Fatal("the helper that began again was not asked")
	}
	if s := far.Sides(); len(s) != 2 || s["notes "+carry.PartOf(j.ID, 0)].Deep[0] != "pg" {
		t.Fatalf("%+v", s)
	}
	if err := errors.Join(c.Close(), o.End(t.Context(), j)); err != nil {
		t.Fatal(err)
	}
	if p.allow(m.id, wire.PortCopies) || len(far.Sides()) != 0 || len(here.Sides()) != 0 {
		t.Fatal("something of the copy is left", far.Sides(), here.Sides())
	}
	if n := p.LineSpeed(t.Context(), "", m.id); n < 0 || p.LineSpeed(t.Context(), "", "nowhere") != 0 {
		t.Fatal(n)
	}
}
