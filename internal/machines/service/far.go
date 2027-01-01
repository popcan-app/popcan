package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	leaving = "leaving"
	removed = "removed"

	// factsEvery is how often a machine is asked how it is, hereEvery how long the same about this one is good enough.
	factsEvery = time.Minute
	hereEvery  = 30 * time.Second
	// tellAfter is how long a machine is away before the owner hears of it.
	tellAfter = 10 * time.Minute
	// updateLasts is how long an update may take. One that failed is tried again by itself after updateAgain.
	updateLasts = 15 * time.Minute
	updateAgain = 6 * time.Hour
	digestAgain = 10 * time.Minute
	orderLasts  = time.Minute
)

// said is what a machine said last, as it is kept in its row.
type said struct {
	Facts     wire.Facts `json:"facts"`
	CheckedAt int64      `json:"checkedAt"`
	Speed     int64      `json:"speed"`
}

// far is another machine while this server runs.
type far struct {
	id      string
	address netip.Addr
	phone   *remote.Provider
	maker   *maker
	busy    atomic.Bool

	mu       sync.Mutex
	said     said
	networks wire.Networks
	known    bool
	outdated bool
	lied     bool
	away     bool
	heard    time.Time
	noted    time.Time
	looked   wire.Addresses
	hasLook  bool
	wants    wire.Wants
	hasWants bool
	// starts is until when its engine for server apps is waited for.
	starts   time.Time
	updating time.Time
	tried    time.Time
	// order is the last number root there was given for its disks, and orderAt when.
	order   int64
	orderAt time.Time
}

// maker keeps a phone from being made where it is not placed any more.
type maker struct {
	devices.Full
	s  *Service
	id string
}

func (m *maker) Create(ctx context.Context, spec devices.Spec) (devices.Device, error) {
	m.s.making.RLock()
	defer m.s.making.RUnlock()
	if m.s.where().Machine != m.id {
		return devices.Device{}, wire.ErrPlacement
	}
	return m.Full.Create(ctx, spec)
}

func (m *maker) Close() error {
	if c, ok := m.Full.(interface{ Close() error }); ok {
		return c.Close()
	}
	return nil
}

func (s *Service) where() db.PhonePlacedRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.placed
}

func (s *Service) readPlace(ctx context.Context) error {
	s.place.Lock()
	defer s.place.Unlock()
	at, err := s.o.Store.Q.PhonePlaced(ctx, s.o.Phone)
	if errors.Is(err, sql.ErrNoRows) {
		at, err = db.PhonePlacedRow{Placement: 1}, nil
	}
	if err != nil {
		return err
	}
	if at.Machine != "" {
		row, err := s.o.Store.Q.MachineGet(ctx, at.Machine)
		if err == nil {
			_, err = s.farOf(row)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if err := s.keepPhone(ctx); err != nil {
		s.o.Log.Warn("the number of the phone is kept later", "error", err)
	}
	s.mu.Lock()
	s.placed = at
	s.mu.Unlock()
	s.lines.fire()
	return nil
}

// Place is where the phone is, for remote.NewPlaced. A phone elsewhere is never taken for one here, whatever the switch says.
// While it is not known which phone is the one, it is away.
func (s *Service) Place(ctx context.Context) (remote.Place, error) {
	s.mu.Lock()
	at, f := s.placed.Machine, s.far[s.placed.Machine]
	s.mu.Unlock()
	if s.Held(ctx, kindPhone, s.o.Phone) {
		return remote.Place{}, wire.ErrAway
	}
	if at == "" {
		return s.o.Here, nil
	}
	if f == nil {
		return remote.Place{}, wire.ErrAway
	}
	f.mu.Lock()
	arch := f.said.Facts.Arch
	f.mu.Unlock()
	return remote.Place{Machine: f.id, Phone: f.maker, Free: f.phone.Free, Arch: arch, Volumes: f.phone}, nil
}

func (s *Service) farOf(row db.Machine) (*far, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.far[row.ID]; f != nil {
		return f, nil
	}
	at, err := netip.ParseAddr(row.Address)
	if err != nil {
		return nil, err
	}
	f := &far{id: row.ID, address: at, away: true}
	_ = json.Unmarshal([]byte(row.Facts), &f.said)
	f.known = json.Unmarshal([]byte(row.Networks), &f.networks) == nil
	f.phone = remote.New(remote.Options{
		Net: s, Address: at, Term: func() wire.Term { return s.termFor(row.ID) }, Placement: func() int64 { return s.where().Placement }, Settings: s.o.Settings, Log: s.o.Log,
	})
	f.maker = &maker{Full: f.phone, s: s, id: row.ID}
	s.far[row.ID] = f
	return f, nil
}

func (s *Service) heard(id string) (link.State, bool) {
	l := s.line.Load()
	if l == nil {
		return link.State{}, true
	}
	st, _ := l.State(id)
	// The tunnel lives on the real clock, whatever Options.Now says.
	return st, st.Heard.IsZero() || time.Since(st.Heard) >= s.o.away
}

// Run keeps the tunnel open while the switch is on, and looks after every machine.
func (s *Service) Run(ctx context.Context) {
	stop := context.AfterFunc(ctx, s.cancel)
	defer stop()
	lent := s.follows(wire.PortCopies)
	s.works.Go(func() { _ = s.copies.Serve(s.ctx, lent) })
	t := time.NewTicker(s.o.tick)
	defer t.Stop()
	for {
		s.round(s.ctx)
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

func (s *Service) round(ctx context.Context) {
	s.rounds.Lock()
	defer s.rounds.Unlock()
	if ctx.Err() != nil {
		return
	}
	if !s.o.On(ctx) {
		s.down()
		return
	}
	if _, err := s.up(ctx); err != nil {
		if ctx.Err() == nil {
			s.o.Log.Error("the tunnel to the other machines does not open", "error", err)
		}
		return
	}
	if err := s.o.Store.Q.MachineCodesPrune(ctx, s.o.Now().Add(-24*time.Hour).Unix()); err != nil {
		s.o.Log.Warn("old codes stay", "error", err)
	}
	rows, err := s.o.Store.Q.MachineList(ctx)
	if err != nil {
		s.o.Log.Error("the machines cannot be read", "error", err)
		return
	}
	for _, row := range rows {
		if row.ID == s.me().id {
			continue
		}
		f, err := s.farOf(row)
		if err != nil || !f.busy.CompareAndSwap(false, true) {
			continue
		}
		s.works.Go(func() {
			defer f.busy.Store(false)
			s.look(ctx, row, f)
		})
	}
	s.noteAddresses(ctx)
	s.lookAtNotes(ctx)
	s.tellLost(ctx)
	s.bringNext(ctx)
	s.carryOut(ctx)
	s.tellChoices(ctx)
	s.phoneRuns(ctx)
	s.tellOther(ctx)
	s.afterTaking()
	s.tellNoCopy(ctx)
}

func (s *Service) look(ctx context.Context, row db.Machine, f *far) {
	now := s.o.Now()
	_, away := s.heard(f.id)
	f.mu.Lock()
	turned := f.away != away
	f.away = away
	if !away {
		f.heard = now
	}
	seen := !away && now.Sub(f.noted) >= factsEvery
	if seen {
		f.noted = now
	}
	starting := f.said.Facts.Apps == wire.AppsRoom{} && time.Now().Before(f.starts)
	busy := f.said.Facts.System != nil && f.said.Facts.System.Doing != "" || f.ordering(now)
	fresh := !turned && !starting && !busy && now.Unix()-f.said.CheckedAt < int64(factsEvery/time.Second)
	f.mu.Unlock()
	if turned {
		f.mu.Lock()
		f.hasWants = false
		f.mu.Unlock()
		s.lines.fire()
	}
	if away {
		if turned {
			f.phone.HangUp()
		}
		s.missed(ctx, row, f, now)
		return
	}
	if seen {
		_ = s.o.Store.Q.MachineSeen(ctx, db.MachineSeenParams{SeenAt: now.Unix(), ID: f.id})
	}
	if row.ToldAt != 0 {
		if n, err := s.o.Store.Q.MachineTold(ctx, db.MachineToldParams{ID: f.id}); err == nil && n > 0 {
			s.o.Tell(ctx, row.Name+" is back", "It answers again.")
		}
	}
	ctx, stop := context.WithTimeout(ctx, orderLasts)
	defer stop()
	if row.State == leaving && s.mayLeave(f.id) == nil && !s.found(f.id) {
		s.dismiss(ctx, f)
		return
	}
	if !fresh {
		if err := s.ask(ctx, f, false); err != nil && !errors.Is(err, wire.ErrProtocol) {
			return
		}
	}
	if s.newer.Load() || !s.admit(ctx, f) || row.State == leaving {
		return
	}
	s.turnOffLeft(ctx, f.id)
	f.mu.Lock()
	outdated := f.outdated
	f.mu.Unlock()
	if !outdated {
		s.tellAddresses(ctx, f)
		s.tellWants(ctx, row, f)
	}
	s.follow(ctx, row, f)
}

func (s *Service) missed(ctx context.Context, row db.Machine, f *far, now time.Time) {
	l := s.line.Load()
	if l == nil || row.ToldAt != 0 || row.State == leaving {
		return
	}
	since := f.since(row)
	if l.since.After(since) {
		since = l.since
	}
	if now.Sub(since) < tellAfter {
		return
	}
	if n, err := s.o.Store.Q.MachineTold(ctx, db.MachineToldParams{ToldAt: now.Unix(), ID: row.ID}); err == nil && n > 0 {
		s.o.Tell(ctx, row.Name+" does not answer", "Popcan has not reached this server for a while. What runs on it goes on there, but cannot be reached.")
	}
}

// ordering says that root there is at an order about a disk, or may still take one up. Called with the lock.
func (f *far) ordering(now time.Time) bool {
	d := f.said.Facts.Disks
	if d == nil {
		return false
	}
	return d.Number > 0 && d.Ended == "" || d.Number < f.order && now.Sub(f.orderAt) < 2*time.Minute
}

func (f *far) since(row db.Machine) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	since := time.Unix(max(row.SeenAt, row.JoinedAt), 0)
	if f.heard.After(since) {
		since = f.heard
	}
	return since
}

// ask reads the facts, and measures the line when the owner wants to know.
func (s *Service) ask(ctx context.Context, f *far, measure bool) error {
	facts, err := f.phone.Facts(ctx)
	old := errors.Is(err, wire.ErrProtocol) || err == nil && facts.Protocol != wire.Protocol
	if err != nil && !old {
		return err
	}
	f.mu.Lock()
	f.outdated = old
	if old {
		f.said.CheckedAt = s.o.Now().Unix()
		f.mu.Unlock()
		return wire.ErrProtocol
	}
	next := said{Facts: facts, CheckedAt: s.o.Now().Unix(), Speed: f.said.Speed}
	f.mu.Unlock()
	if measure {
		if speed, err := f.phone.Speed(ctx); err == nil {
			next.Speed = speed
		} else {
			s.o.Log.Info("the speed of a machine was not measured", "machine", f.id, "error", err)
		}
	}
	s.believe(ctx, f, facts.Term)
	networks := ""
	if len(facts.Networks.Guard) > 0 {
		b, err := json.Marshal(facts.Networks)
		if err != nil {
			return err
		}
		networks = string(b)
	}
	f.mu.Lock()
	f.said = next
	moved := false
	if networks != "" {
		moved = !f.known || !slices.Equal(f.networks.Guard, facts.Networks.Guard) || !slices.Equal(f.networks.Home, facts.Networks.Home)
		f.networks, f.known = facts.Networks, true
	}
	f.mu.Unlock()
	if moved {
		s.lines.fire()
	}
	next.Facts.Term, next.Facts.Networks, next.Facts.Held = wire.Term{}, wire.Networks{}, nil
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	_, err = s.o.Store.Q.MachineSaid(ctx, db.MachineSaidParams{Facts: string(b), Networks: networks, SeenAt: next.CheckedAt, ID: f.id})
	return err
}

// believe looks at the newest term a machine was given. Without a proof it is only a number.
func (s *Service) believe(ctx context.Context, f *far, t wire.Term) {
	me := s.me()
	if t.Number <= me.term.Number || me.term == (wire.Term{}) || s.newer.Load() {
		return
	}
	if !me.key.Proves(t) {
		f.mu.Lock()
		again := f.lied
		f.lied = true
		f.mu.Unlock()
		if !again {
			s.o.Log.Warn("a machine names a newer Popcan without a proof", "machine", f.id)
		}
		return
	}
	if s.askAgain(f.id) {
		s.o.Log.Warn("a machine that was not taken over yet follows another server", "machine", f.id)
		s.o.Tell(ctx, "Another server gives orders to your servers", "This server stopped giving orders. Look at the page of your servers and say again which one is the main one.")
		return
	}
	if err := s.giveUp(t, ""); err != nil {
		s.o.Log.Error("another server took over, and that could not be written down", "machine", f.id, "error", err)
	}
}

func (s *Service) tellAddresses(ctx context.Context, f *far) {
	a := s.withNext(f.id, s.addresses(ctx))
	f.mu.Lock()
	same := f.hasLook && f.looked.Panel == a.Panel && slices.Equal(f.looked.UDP, a.UDP)
	f.mu.Unlock()
	if same || a.Panel == "" && len(a.UDP) == 0 {
		return
	}
	if err := f.phone.Look(ctx, a); err != nil {
		s.o.Log.Debug("the addresses were not told", "machine", f.id, "error", err)
		return
	}
	f.mu.Lock()
	f.looked, f.hasLook = a, true
	f.mu.Unlock()
}

func (s *Service) addresses(ctx context.Context) wire.Addresses {
	a := s.o.Addresses(ctx)
	if a.UDP == nil {
		a.UDP = []string{}
	}
	return a
}

// follow brings the machines to the version of this one, one after another.
func (s *Service) follow(ctx context.Context, row db.Machine, f *far) {
	now := s.o.Now()
	f.mu.Lock()
	same, began, tried := !f.outdated && f.said.Facts.Version == s.o.Version, f.updating, f.tried
	if !began.IsZero() && (same || now.Sub(began) >= updateLasts) {
		f.updating = time.Time{}
	}
	f.mu.Unlock()
	if !began.IsZero() {
		if !same && now.Sub(began) >= updateLasts {
			s.o.Tell(ctx, row.Name+" was not updated", "This server still runs another version of Popcan. Update it again on its page.")
		}
		return
	}
	if same || s.o.Digest == nil || now.Sub(tried) < updateAgain {
		return
	}
	if err := s.upgrade(ctx, f); err != nil {
		s.o.Log.Info("a machine is not updated now", "machine", f.id, "error", err)
	}
}

func (s *Service) upgrade(ctx context.Context, f *far) error {
	if s.o.Digest == nil {
		return machines.ErrState
	}
	digest, err := s.o.Digest(ctx)
	if err != nil {
		f.mu.Lock()
		f.tried = s.o.Now().Add(digestAgain - updateAgain)
		f.mu.Unlock()
		return err
	}
	if !s.claim(f) {
		return machines.ErrState
	}
	if err = f.phone.Upgrade(ctx, digest); err != nil {
		f.mu.Lock()
		f.updating = time.Time{}
		f.mu.Unlock()
	}
	return err
}

// claim lets one machine at a time be updated.
func (s *Service) claim(f *far) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	for _, other := range s.far {
		other.mu.Lock()
		busy := !other.updating.IsZero() && now.Sub(other.updating) < updateLasts
		other.mu.Unlock()
		if busy {
			return false
		}
	}
	f.mu.Lock()
	f.updating, f.tried = now, now
	f.mu.Unlock()
	return true
}

func (s *Service) dismiss(ctx context.Context, f *far) {
	if err := f.phone.Leave(ctx); err != nil {
		s.o.Log.Info("a machine does not leave yet", "machine", f.id, "error", err)
		return
	}
	if err := s.takeOut(ctx, f.id); err != nil {
		s.o.Log.Error("a machine that left is still listed", "machine", f.id, "error", err)
	}
}

// takeOut forgets a machine for good. Its key never joins again.
func (s *Service) takeOut(ctx context.Context, id string) error {
	err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.WaysBackLost(ctx, id); err != nil {
			return err
		}
		if err := q.PhoneFillsForget(ctx, id); err != nil {
			return err
		}
		if err := q.MachineCodesDropOf(ctx, id); err != nil {
			return err
		}
		n, err := q.MachineRemove(ctx, db.MachineRemoveParams{RemovedAt: s.o.Now().Unix(), ID: id})
		if err == nil && n == 0 {
			return machines.ErrNotFound
		}
		if err == nil {
			// A phone that left an old side elsewhere keeps its row: the way back needs it.
			_, err = q.PhoneFree(ctx)
		}
		return err
	})
	if err == nil {
		err = s.o.Store.Flush()
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	f := s.far[id]
	delete(s.far, id)
	s.mu.Unlock()
	if f != nil {
		_ = f.phone.Close()
	}
	s.peers.fire()
	return s.readPlace(ctx)
}
