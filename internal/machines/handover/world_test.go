package handover

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
)

const digest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

var quickly = pace{look: 10 * time.Millisecond, ask: 3 * time.Millisecond, away: 10 * time.Second, root: 5 * time.Second, heard: 5 * time.Second}

// cut is where a machine loses its power: the first time it comes to a point.
type cut struct {
	box, point string
	how        loss
	// all takes the power of every machine at once.
	all bool
}

// world is a main server, one that takes its place, and a third that helps, each with its disk.
type world struct {
	t     *testing.T
	key   wire.PrivateKey
	boxes map[string]*box

	mu    sync.Mutex
	plan  *cut
	trace []string
	// refuse says that the copy does not open the next time, and spoil that it is broken once its machine began.
	refuse, spoil bool
	// deaf loses the first answer to an order of this kind after it was done.
	deaf wire.Kind
	// hidden says that nobody reaches the panel of another machine, fetches counts the copies, and gives is Old.gives.
	hidden bool
	// sided hears what a machine said of itself before the server does.
	sided   func(side *wire.MainSide)
	fetches int
	gives   time.Duration
	// saved is when the last good backup was made.
	saved time.Time
	door  map[string]*door
	ctx   context.Context
	// disks is held while a disk forgets, which takes more than one step here.
	disks sync.RWMutex
}

type box struct {
	w        *world
	id, data string
	born     bool
	address  netip.Addr

	mu    sync.Mutex
	ctx   context.Context
	stop  context.CancelFunc
	works *sync.WaitGroup
	succ  *Successor
	mover *Mover
	// said is the last thing that kept an order from this machine.
	said error
	term int64
	// server is the container that was made last. A power cut brings that one back, whatever root was asked for.
	server bool
	ended  bool

	// turns is held while one container ends and the next begins, and lives counts those that run.
	turns sync.Mutex
	lives atomic.Int32
}

var empty = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "handover")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	st, err := store.Open(context.Background(), filepath.Join(dir, database))
	if err == nil {
		err = st.Close()
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(dir, database))
})

// fresh is a database with all tables and no rows.
func fresh(t *testing.T, dir string) string {
	t.Helper()
	b, err := empty()
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, database)
	must(t, os.WriteFile(name, b, 0o600))
	return name
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, key: machinetest.NewKey(t), boxes: map[string]*box{}, door: map[string]*door{}, ctx: context.WithoutCancel(t.Context())}
	term := w.key.Prove(1000, "m_homehomehomehome")
	for i, id := range []string{"m_homehomehomehome", "m_atticatticattica", "m_shedshedshedshed"} {
		b := &box{w: w, id: id, data: t.TempDir(), born: i == 0, term: term.Number, address: netip.AddrFrom4([4]byte{10, 77, 0, byte(i + 1)})}
		w.boxes[id] = b
		must(t, os.MkdirAll(b.machine(), 0o700))
		if i > 0 {
			must(t, writeNote(filepath.Join(b.machine(), "main.json"), bond{Joined: wire.Joined{Machine: id, Name: id, Address: b.address, Main: w.key.Public(), Term: term}}))
			must(t, os.MkdirAll(filepath.Join(b.data, "phone"), 0o700))
			must(t, os.WriteFile(filepath.Join(b.data, "phone", "own"), []byte(id), 0o600))
		}
	}
	home := w.boxes["m_homehomehomehome"]
	must(t, writeNote(filepath.Join(home.machine(), "term.json"), term))
	must(t, put(filepath.Join(home.machine(), "main.key"), []byte(w.key.Open())))
	for name, text := range map[string]string{"skills/a/skill.md": "one", "vault.key": "key", "repo/HEAD": strings.Repeat("x", 300_000), "backups/area": "stays", "logs/log": "stays"} {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(home.data, name)), 0o700))
		must(t, os.WriteFile(filepath.Join(home.data, name), []byte(text), 0o600))
	}
	must(t, os.MkdirAll(filepath.Join(home.data, "repo", "refs", "heads"), 0o700))
	st, err := store.Open(w.ctx, fresh(t, home.data))
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"m_homehomehomehome", "m_atticatticattica", "m_shedshedshedshed"} {
		key := w.key.Public()
		if i > 0 {
			key = machinetest.NewKey(t).Public()
		}
		if _, err := st.DB.ExecContext(w.ctx, "INSERT INTO machines (id, name, public_key, address, joined_at) VALUES (?, ?, ?, ?, 1)", id, "Name of "+id, key.String(), w.boxes[id].address.String()); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		"INSERT INTO machine_self (id, machine, key_secret) VALUES (1, 'm_homehomehomehome', 's1')",
		"INSERT INTO devices (id, name, kind, sidecar_token, created_at, updated_at, data_id) VALUES ('phone', 'Phone', 'phone', 't', 1, 1, 'd1')",
		"INSERT INTO settings (key, value, updated_at) VALUES ('server.origin', 'http://10.0.0.1:8080', 1)",
	} {
		if _, err := st.DB.ExecContext(w.ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	must(t, st.Close())
	for _, b := range w.boxes {
		kept(t, b.data)
	}
	return w
}

func (b *box) machine() string { return filepath.Join(b.data, "machine") }
func (b *box) wishes() string  { return filepath.Join(b.data, "host") }

// wished is the container root gives the machine.
func (b *box) wished() bool {
	word, err := os.ReadFile(filepath.Join(b.wishes(), "role"))
	if err != nil {
		return b.born
	}
	return strings.TrimSpace(string(word)) == "server"
}

func (b *box) orders() bool {
	r, err := role.Read(b.machine())
	return err == nil && b.wished() && r.Orders()
}

// alone fails when two machines would give orders if they began now.
func (w *world) alone(where string) {
	w.disks.RLock()
	defer w.disks.RUnlock()
	var all []string
	for id, b := range w.boxes {
		if b.orders() {
			all = append(all, id)
		}
	}
	if len(all) > 1 {
		w.t.Errorf("%s: two main servers: %v", where, all)
	}
}

func (b *box) boot(server bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended {
		return
	}
	ctx, stop := context.WithCancel(b.w.ctx)
	b.ctx, b.stop, b.works, b.server = ctx, stop, &sync.WaitGroup{}, server
	b.works.Go(func() { b.run(ctx, server) })
	b.works.Go(func() {
		for ctx.Err() == nil {
			if word := b.wished(); word != server {
				go b.turn(ctx, word)
				return
			}
			time.Sleep(3 * time.Millisecond)
		}
	})
}

// turn is root, which makes the other container for the word it read, while a newer one may be there already.
func (b *box) turn(ctx context.Context, server bool) {
	b.turns.Lock()
	defer b.turns.Unlock()
	b.mu.Lock()
	old := b.ctx != ctx || ctx.Err() != nil
	b.mu.Unlock()
	if old {
		return
	}
	b.off()
	b.boot(server)
}

// cut takes the power, also from a container that root is about to make. No machine is back before all are off.
func (b *box) cut(how loss, on *sync.WaitGroup) {
	b.turns.Lock()
	defer b.turns.Unlock()
	goes := b.off()
	on.Done()
	on.Wait()
	if !goes {
		return
	}
	r, _ := role.Read(b.machine())
	b.w.disks.Lock()
	forget(b.w.t, b.data, how, r.State == role.Main && b.wished() || r.State == role.Frozen || r.State == role.Given || r.State == role.Helps)
	b.w.disks.Unlock()
	b.w.alone("after a power cut")
	b.boot(b.server)
}

// off ends all that runs here, and answers false when the test is over.
func (b *box) off() bool {
	b.mu.Lock()
	if b.stop != nil {
		b.stop()
	}
	b.succ, b.mover = nil, nil
	works, ended := b.works, b.ended
	b.mu.Unlock()
	if works != nil {
		works.Wait()
	}
	return !ended
}

func (b *box) end() {
	b.mu.Lock()
	b.ended = true
	b.mu.Unlock()
	b.turns.Lock()
	defer b.turns.Unlock()
	b.off()
}

func (b *box) at() func(string) {
	b.mu.Lock()
	ctx := b.ctx
	b.mu.Unlock()
	return func(point string) {
		if ctx.Err() != nil {
			runtime.Goexit()
		}
		b.w.alone(b.id + " at " + point)
		b.w.mu.Lock()
		if name := b.id + " " + point; !slices.Contains(b.w.trace, name) {
			b.w.trace = append(b.w.trace, name)
		}
		p := b.w.plan
		hit := p != nil && p.box == b.id && p.point == point
		if hit {
			b.w.plan = nil
		}
		b.w.mu.Unlock()
		if hit {
			b.stop()
			lose := []*box{b}
			if p.all {
				lose = slices.Collect(maps.Values(b.w.boxes))
			}
			var on sync.WaitGroup
			on.Add(len(lose))
			for _, x := range lose {
				// Who asks this machine something may hold the other one.
				go x.cut(p.how, &on)
			}
			runtime.Goexit()
		}
	}
}

func part(s role.State) role.State {
	if s == role.Given || s == role.Helps {
		return role.Waits
	}
	return s
}

// run is what a container does, as in internal/app.
func (b *box) run(ctx context.Context, server bool) {
	t := b.w.t
	if b.lives.Add(1) > 1 {
		t.Errorf("%s has two containers at once", b.id)
	}
	defer b.lives.Add(-1)
	for ctx.Err() == nil {
		must(t, role.Settle(b.machine()))
		r, err := role.Read(b.machine())
		if err != nil {
			t.Errorf("%s: %v", b.id, err)
			return
		}
		if !server && r.State != role.Main && r.State != role.Waits {
			t.Errorf("%s has the container of a helper and the role %q", b.id, r.State)
			return
		}
		one, stop := context.WithCancel(ctx)
		switch {
		case server && r.State == role.Main:
			b.main(one)
		case r.State == role.Frozen:
			err = b.old(one).Freeze(one)
		case r.State == role.Begun:
			if b.w.once(&b.w.spoil) {
				must(t, put(filepath.Join(b.data, Coming, database), []byte("no database")))
			}
			err = place(one, b.data, b.machine(), b.wishes(), time.Now(), b.at())
		default:
			b.helps(one, server, r.State)
		}
		stop()
		if err != nil && ctx.Err() == nil {
			t.Logf("%s as %q: %v", b.id, r.State, err)
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func (w *world) once(knob *bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	was := *knob
	*knob = false
	return was
}

func (b *box) old(ctx context.Context) *Old {
	return &Old{Data: b.data, Dir: b.machine(), gives: b.w.giving(), pause: 3 * time.Millisecond, at: b.at(), open: func(p plan) (standing, error) {
		return &way{w: b.w, from: b.id, to: p.Data.To, term: func() wire.Term { return p.Data.Term }}, nil
	}}
}

func (b *box) helps(ctx context.Context, server bool, state role.State) {
	s := &Successor{
		Data: b.data, Dir: b.machine(), Wishes: b.wishes(), Server: server, pause: 3 * time.Millisecond, at: b.at(),
		Digest: func(context.Context) (string, error) { return digest, nil },
		Addresses: func() wire.Addresses {
			return wire.Addresses{Panel: "http://10.0.0.2:8080", UDP: []string{"10.0.0.2:20001"}}
		},
		Look: func(ctx context.Context, dir string) error {
			if b.w.once(&b.w.refuse) {
				return devices.ErrInvalid
			}
			_, err := os.Stat(filepath.Join(dir, "vault.key"))
			return err
		},
	}
	b.mu.Lock()
	b.succ = s
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.succ == s {
			b.succ = nil
		}
		b.mu.Unlock()
	}()
	var gives sync.WaitGroup
	defer gives.Wait()
	if state == role.Given {
		gives.Go(func() { _ = b.old(ctx).Give(ctx) })
	}
	for ctx.Err() == nil {
		if r, err := role.Read(b.machine()); err != nil || part(r.State) != part(state) {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (b *box) main(ctx context.Context) {
	t := b.w.t
	b.w.alone(b.id + " begins as the main one")
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	st, err := store.Open(ctx, filepath.Join(b.data, database))
	if err != nil {
		if ctx.Err() == nil {
			t.Errorf("%s: %v", b.id, err)
		}
		return
	}
	defer func() { _ = st.Close() }()
	self, err := st.Q.MachineSelf(ctx)
	if err != nil || self.Machine != b.id {
		if ctx.Err() == nil {
			t.Errorf("%s is the main one and its rows say %q: %v", b.id, self.Machine, err)
		}
		return
	}
	var term wire.Term
	must(t, readNote(filepath.Join(b.machine(), "term.json"), &term))
	if term.Proof == "" {
		t.Errorf("%s has no term", b.id)
	}
	must(t, put(filepath.Join(b.machine(), "main.key"), []byte(b.w.key.Open())))
	g := &ground{b: b, term: term, st: st}
	var m *Mover
	// A server takes a while to end and goes on with its rounds meanwhile.
	ends := func() {
		m.kick()
		time.AfterFunc(30*time.Millisecond, stop)
	}
	m = New(Options{Store: st, Ground: g, Data: b.data, Dir: b.machine(), Phone: "phone", On: func(context.Context) bool { return true }, Digest: func(context.Context) (string, error) { return digest, nil }, Restart: ends, Saved: func(context.Context) (time.Time, error) {
		b.w.mu.Lock()
		defer b.w.mu.Unlock()
		return b.w.saved, nil
	}, Reach: func(context.Context, string) error {
		b.w.mu.Lock()
		defer b.w.mu.Unlock()
		if b.w.hidden {
			return machines.ErrState
		}
		return nil
	}})
	m.pace, m.at = quickly, b.at()
	b.mu.Lock()
	b.mover = m
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.mover == m {
			b.mover = nil
		}
		b.mu.Unlock()
	}()
	var works sync.WaitGroup
	defer works.Wait()
	works.Go(func() {
		for n := 0; ctx.Err() == nil; n++ {
			if n%5 == 0 {
				b.w.t.Helper()
				_ = b.note(fmt.Sprintf("%s %d\n", b.id, term.Number))
			}
			for id := range b.w.boxes {
				if id != b.id {
					_ = b.w.order(ctx, term, id, "", func(context.Context, *Successor) error { return nil })
				}
			}
			time.Sleep(3 * time.Millisecond)
		}
	})
	m.Run(ctx)
}

// note is what the owner does with a running server.
func (b *box) note(line string) error {
	f, err := os.OpenFile(filepath.Join(b.data, "notes"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line)
	return errors.Join(err, flush(f), f.Close(), settle(b.data))
}

func (b *box) notes() string {
	text, _ := os.ReadFile(filepath.Join(b.data, "notes"))
	return string(text)
}

// order does something on a machine that helps, whoever asks as long as the term is not an old one.
func (w *world) order(ctx context.Context, term wire.Term, to string, kind wire.Kind, do func(context.Context, *Successor) error) error {
	b := w.boxes[to]
	b.mu.Lock()
	s, base := b.succ, b.ctx
	if s == nil || base.Err() != nil {
		b.mu.Unlock()
		return devices.ErrUnavailable
	}
	if term.Number != 0 {
		if term.Number < b.term {
			b.mu.Unlock()
			return wire.ErrTerm
		}
		if err := Heard(b.machine(), term, time.Now()); err != nil {
			b.said = err
			b.mu.Unlock()
			return errors.Join(devices.ErrUnavailable, err)
		}
		b.term = term.Number
	}
	done := make(chan error, 1)
	b.works.Go(func() {
		defer close(done)
		done <- do(base, s)
	})
	b.mu.Unlock()
	select {
	case err, ok := <-done:
		if !ok {
			return wire.ErrUnknown
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if err == nil && kind != "" && w.deaf == kind {
			w.deaf = ""
			return wire.ErrUnknown
		}
		return err
	case <-ctx.Done():
		return devices.ErrUnavailable
	case <-base.Done():
		w.mu.Lock()
		defer w.mu.Unlock()
		if kind != "" && w.deaf == kind {
			w.deaf = ""
		}
		return wire.ErrUnknown
	}
}

// way is the orders of one server to another.
type way struct {
	w        *world
	from, to string
	term     func() wire.Term
	door     *door
}

func (o *way) MainGround(ctx context.Context, a wire.MainGrounds) error {
	if err := a.Check(); err != nil {
		return err
	}
	return o.w.order(ctx, o.term(), o.to, wire.MainGround, func(ctx context.Context, s *Successor) error { return s.Ground(ctx, a) })
}

func (o *way) MainFetch(ctx context.Context, a wire.MainFetches, said func(devices.Fetched)) (out wire.MainCopied, err error) {
	o.w.mu.Lock()
	o.w.fetches++
	o.w.mu.Unlock()
	var got wire.MainCopied
	err = o.w.order(ctx, o.term(), o.to, wire.MainFetch, func(ctx context.Context, s *Successor) (err error) {
		got, err = s.Fetch(ctx, func(ctx context.Context, _ string) (net.Conn, error) { return o.w.dial(ctx, o.to) }, a, func(devices.Fetched) {})
		return err
	})
	if err != nil {
		return out, err
	}
	return got, got.Check()
}

func (o *way) MainDrop(ctx context.Context, job string) error {
	return o.w.order(ctx, o.term(), o.to, wire.MainDrop, func(ctx context.Context, s *Successor) error { return s.Drop(ctx, wire.MainDrops{Job: job}) })
}

func (o *way) MainBegin(ctx context.Context, a wire.MainBegins) error {
	if err := a.Check(); err != nil {
		return err
	}
	return o.w.order(ctx, o.term(), o.to, wire.MainBegin, func(ctx context.Context, s *Successor) error { return s.Begin(ctx, a) })
}

func (o *way) MainClear(ctx context.Context) error {
	return o.w.order(ctx, o.term(), o.to, wire.MainClear, func(ctx context.Context, s *Successor) error { return s.Clear(ctx) })
}

func (o *way) MainSide(ctx context.Context) (side *wire.MainSide, err error) {
	var got *wire.MainSide
	if err := o.w.order(ctx, wire.Term{}, o.to, "", func(_ context.Context, s *Successor) error {
		got = s.Side()
		return nil
	}); err != nil {
		return nil, err
	}
	o.w.mu.Lock()
	sided := o.w.sided
	o.w.mu.Unlock()
	if sided != nil && got != nil {
		sided(got)
	}
	return got, nil
}

// Speed is a line of 8 Mbit/s.
func (o *way) Speed(context.Context) (int64, error) { return 8_000_000, nil }

func (o *way) Listen(netip.AddrPort) (net.Listener, error) {
	o.door = o.w.opens(o.to)
	return o.door, nil
}

func (o *way) Close() error {
	if o.door != nil {
		return o.door.Close()
	}
	return nil
}

type ground struct {
	b    *box
	term wire.Term
	st   *store.Store
}

func (g *ground) MainSelf() (string, wire.Term) { return g.b.id, g.term }

func (g *ground) MainTargets(ctx context.Context, bytes int64, _ bool) ([]machines.MainTarget, error) {
	rows, err := g.st.Q.MachineList(ctx)
	out := []machines.MainTarget{}
	for _, r := range rows {
		if r.ID != g.b.id {
			out = append(out, machines.MainTarget{Machine: r.ID, Name: r.Name, Problems: []machines.Problem{}, Bytes: bytes})
		}
	}
	return out, err
}

func (g *ground) MainAt(_ context.Context, machine string) (Orders, error) {
	return &way{w: g.b.w, from: g.b.id, to: machine, term: func() wire.Term { return g.term }}, nil
}

func (g *ground) MainTerm(machine string) (wire.Term, error) {
	return g.b.w.key.Prove(wire.NextTerm(g.term.Number, time.Now()), machine), nil
}
func (g *ground) MainDoor(machine string) net.Listener      { return g.b.w.opens(machine) }
func (g *ground) MainNews(context.Context, *wire.Addresses) {}

// door is wire.PortMain for one machine.
type door struct {
	in   chan net.Conn
	done chan struct{}
	once sync.Once
}

func (w *world) opens(machine string) *door {
	d := &door{in: make(chan net.Conn), done: make(chan struct{})}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.door[machine] = d
	return d
}

func (w *world) dial(ctx context.Context, machine string) (net.Conn, error) {
	w.mu.Lock()
	d := w.door[machine]
	w.mu.Unlock()
	if d == nil {
		return nil, wire.ErrAway
	}
	a, b := net.Pipe()
	select {
	case d.in <- b:
		return a, nil
	case <-d.done:
	case <-ctx.Done():
	}
	_, _ = a.Close(), b.Close()
	return nil, wire.ErrAway
}

func (d *door) Accept() (net.Conn, error) {
	select {
	case c := <-d.in:
		return c, nil
	case <-d.done:
		return nil, net.ErrClosed
	}
}

func (d *door) Close() error {
	d.once.Do(func() { close(d.done) })
	return nil
}
func (d *door) Addr() net.Addr { return &net.TCPAddr{} }

func (w *world) start() {
	// One that runs already may take the power of all.
	for _, b := range w.boxes {
		b.turns.Lock()
	}
	for _, b := range w.boxes {
		b.boot(b.wished())
		b.turns.Unlock()
	}
	w.t.Cleanup(func() {
		for _, b := range w.boxes {
			b.end()
		}
	})
}

func (w *world) until(what string, ok func() bool) bool {
	w.t.Helper()
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	w.t.Errorf("%s did not come; %s", what, w.says())
	return false
}

func (w *world) says() string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(w.boxes)) {
		r, err := role.Read(w.boxes[id].machine())
		out = append(out, fmt.Sprintf("%s=%s/%s/%t %v", id, r.State, r.Code, w.boxes[id].wished(), errors.Join(err, w.boxes[id].said)))
	}
	return strings.Join(out, ", ") + ", job " + fmt.Sprint(w.job())
}

// ask does something with the main server while that runs, and nothing when there is none.
func (w *world) ask(do func(b *box, m *Mover)) {
	for _, b := range w.boxes {
		b.mu.Lock()
		if b.mover != nil {
			do(b, b.mover)
			b.mu.Unlock()
			return
		}
		b.mu.Unlock()
	}
}

func (w *world) boss() (is *box) {
	w.ask(func(b *box, _ *Mover) { is = b })
	return is
}

func (w *world) job() (j *machines.MainMove) {
	w.ask(func(_ *box, m *Mover) {
		if s, err := m.State(w.ctx); err == nil {
			j = s.Job
		}
	})
	return j
}

// moves asks for a move and waits for its end.
func (w *world) moves(to string) string {
	w.t.Helper()
	var id string
	if !w.until("a move", func() bool {
		var j machines.MainMove
		err := machines.ErrState
		w.ask(func(_ *box, m *Mover) { j, err = m.Move(w.ctx, to, true) })
		if err != nil {
			// The machine may have lost its power right after it wrote the job down.
			if x := w.job(); errors.Is(err, machines.ErrMainMoves) && x != nil {
				id = x.ID
				return true
			}
			return false
		}
		id = j.ID
		return true
	}) {
		return ""
	}
	status := ""
	w.until("the end of the move", func() bool {
		j := w.job()
		if j == nil || j.ID != id || j.Status == statusRunning {
			return false
		}
		status = j.Status + " " + j.Code
		return true
	})
	return status
}

func (w *world) dies(c *cut) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.plan = c
}

func (w *world) moved(from, to string) {
	t := w.t
	t.Helper()
	b := w.boss()
	if b == nil || b.id != to {
		t.Errorf("the main server is not %s: %s", to, w.says())
		return
	}
	old := w.boxes[from]
	if !w.until("the old server that helps", func() bool {
		r, err := role.Read(old.machine())
		return err == nil && r.State == role.Helps
	}) {
		return
	}
	if was, is := old.notes(), b.notes(); was == "" || !strings.HasPrefix(is, was) {
		t.Errorf("the new server lost what the old one had: %d of %d", len(is), len(was))
	}
	for name, want := range map[string]string{"skills/a/skill.md": "one", "vault.key": "key", "repo/HEAD": strings.Repeat("x", 300_000), "phone/own": to} {
		if to == "m_homehomehomehome" && name == "phone/own" {
			continue
		}
		if got, err := os.ReadFile(filepath.Join(b.data, name)); err != nil || string(got) != want {
			t.Errorf("%s: %d bytes, %v", name, len(got), err)
		}
	}
	if i, err := os.Stat(filepath.Join(b.data, "repo", "refs", "heads")); err != nil || !i.IsDir() {
		t.Error("an empty folder did not go along")
	}
	w.until("all hear the new server", func() bool {
		for id, x := range w.boxes {
			if id != to {
				x.mu.Lock()
				term := x.term
				x.mu.Unlock()
				var now wire.Term
				if readNote(filepath.Join(b.machine(), "term.json"), &now) != nil || term != now.Number {
					return false
				}
			}
		}
		return true
	})
	w.until("nothing is left of the move", func() bool {
		for _, name := range []string{Coming, Gone, "machine/" + cameFile, "machine/" + beginFile, "machine/" + swapFile} {
			if _, err := os.Lstat(filepath.Join(b.data, name)); err == nil {
				return false
			}
		}
		return true
	})
	w.alone("at the end")
}

func (w *world) giving() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.gives
}
