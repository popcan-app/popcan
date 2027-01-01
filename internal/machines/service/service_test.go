package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/remote"
	keeps "github.com/popcan-app/popcan/internal/machines/shelf"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/vault"
)

var (
	mainAt   = netip.MustParseAddrPort("192.0.2.1:20001")
	otherAt  = netip.MustParseAddrPort("192.0.2.9:20001")
	thirdAt  = netip.MustParseAddrPort("192.0.2.10:20001")
	helperAt = netip.MustParseAddrPort("198.51.100.2:20001")
	fits     = wire.Facts{Protocol: wire.Protocol, Version: "1.0.0", Arch: "arm64", CPUs: 4, Binder: "binder", Memory: 8 << 30, MemoryFree: 4 << 30, Disk: 100 << 30, DiskFree: 50 << 30}
)

const token = "not-a-real-token-not-a-real-token"

// popcan is one main process with its data.
type popcan struct {
	*Service
	t      *testing.T
	st     *store.Store
	dir    string
	clock  *machinetest.Clock
	panel  *httptest.Server
	here   *fake.Provider
	off    atomic.Bool
	dark   atomic.Bool
	mu     sync.Mutex
	bodies []string
	told   []string
	asked  []Login
	placed *remote.Placed

	appsOn  atomic.Bool
	ended   atomic.Bool
	adopted []Adoption
}

// cut leaves the helper no way, not even the WebSocket it turns to after some seconds without UDP.
func (p *popcan) cut(n *machinetest.Net, off bool) {
	p.dark.Store(off)
	n.Cut(helperAt, off)
}

func (p *popcan) said() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.told)
}

func (p *popcan) questions() []Login {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

func begin(t *testing.T, n *machinetest.Net, at netip.AddrPort, dir string, clock *machinetest.Clock, more ...func(*Options)) *popcan {
	t.Helper()
	p := built(t, n, at, dir, clock, more...)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); p.Run(ctx) }()
	t.Cleanup(func() {
		stop()
		<-done
		_ = p.Close()
	})
	return p
}

// built gives no orders and looks at nobody.
func built(t *testing.T, n *machinetest.Net, at netip.AddrPort, dir string, clock *machinetest.Clock, more ...func(*Options)) *popcan {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(dir, "popcan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Q.GetDevice(t.Context(), fleet.PhoneID); err != nil {
		if err := st.Q.CreateDevice(t.Context(), db.CreateDeviceParams{ID: fleet.PhoneID, Name: "Phone", Kind: "phone", State: "stopped", Identity: "{}", SidecarToken: token}); err != nil {
			t.Fatal(err)
		}
	}
	p := &popcan{t: t, st: st, dir: dir, clock: clock, here: fake.New(nil)}
	t.Cleanup(func() { _ = p.here.Close() })
	p.panel = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.dark.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.URL.Path == wire.LinkPath {
			p.ServeLink(w, r)
			return
		}
		if r.URL.Path == wire.RemovedPath {
			p.ServeRemoved(w, r)
			return
		}
		if r.URL.Path == wire.NewerPath {
			p.ServeNewer(w, r)
			return
		}
		h, err := p.Hello(r.Context())
		if err != nil || r.URL.Path != wire.HelloPath {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(h)
	}))
	t.Cleanup(p.panel.Close)
	v := vault.New(st, vault.NewKeyring(filepath.Join(dir, "stash.key")), time.Now, func(string) string { return "" })
	o := Options{
		Store: st, Secrets: stash.New(v), Dir: filepath.Join(dir, "machine"), Phone: fleet.PhoneID, Here: remote.Place{Phone: p.here},
		Facts: func(context.Context) wire.Facts { return fits }, Version: "1.0.0",
		Settings: func(context.Context, string) wire.PhoneSettings {
			return wire.PhoneSettings{Image: fake.DefaultImage, CA: "certificate"}
		},
		On:          func(context.Context) bool { return !p.off.Load() },
		Name:        func(context.Context) string { return "Living room" },
		DeletePhone: func(context.Context) error { return nil },
		Addresses: func(context.Context) wire.Addresses {
			return wire.Addresses{UDP: []string{at.String()}, Panel: p.panel.URL}
		},
		Tell: func(_ context.Context, title, body string) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.bodies = append(p.bodies, body)
			p.told = append(p.told, title)
		},
		Ask: func(_ context.Context, l Login) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.asked = append(p.asked, l)
			return nil
		},
		AppsOn:     func(context.Context) bool { return p.appsOn.Load() },
		AppsTurnOn: func(context.Context) error { p.appsOn.Store(true); return nil },
		Adopt: func(_ context.Context, a Adoption) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.adopted = append(p.adopted, a)
			return nil
		},
		HTTP: http.DefaultClient, Replaced: func(context.Context) { p.ended.Store(true) },
		Port: at.Port(), Bind: n.Bind(at), Now: clock.Now, loopback: true, tick: 100 * time.Millisecond, away: 4 * time.Second,
	}
	for _, f := range more {
		f(&o)
	}
	if p.Service, err = New(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	p.placed = remote.NewPlaced(p.Place)
	return p
}

// machine is another server that runs `popcan helper`.
type machine struct {
	shelf       *keeps.Server
	t           *testing.T
	dir, wishes string
	phone       *fake.Provider
	apps        helper.Apps
	open, plain helper.Open
	facts       atomic.Pointer[wire.Facts]
	id          string
	deletePhone bool
	over        chan error
	stop        context.CancelFunc
}

func newMachine(t *testing.T, n *machinetest.Net) *machine {
	t.Helper()
	m := &machine{t: t, dir: filepath.Join(t.TempDir(), "machine"), wishes: filepath.Join(t.TempDir(), "host"), phone: fake.New(nil), shelf: keeps.New(filepath.Join(t.TempDir(), "shelf"), func(string) (int64, int64, error) { return 100, 50, nil }, time.Now, slog.New(slog.DiscardHandler)), open: helper.Through(link.HelperOptions{Bind: n.Bind(helperAt)})}
	m.facts.Store(&fits)
	t.Cleanup(func() { _ = m.phone.Close() })
	return m
}

func (m *machine) read(context.Context) wire.Facts { return *m.facts.Load() }

func (m *machine) join(command string) (wire.Joined, error) {
	word := strings.Fields(command)
	ctx, stop := context.WithTimeout(m.t.Context(), time.Minute)
	defer stop()
	got, err := helper.Join(ctx, helper.Joining{Dir: m.dir, Wishes: m.wishes, Open: m.open, Facts: m.read, HTTP: http.DefaultClient, Phone: m.phone, DeletePhone: m.deletePhone}, word[1], word[2])
	m.id = got.Machine
	return got, err
}

func (m *machine) run() {
	ctx, stop := context.WithCancel(m.t.Context())
	m.stop, m.over = stop, make(chan error, 1)
	go func() {
		m.over <- helper.Run(ctx, helper.Options{Dir: m.dir, Wishes: m.wishes, Phone: devices.Fill(m.phone), Apps: m.apps, Open: m.open, Facts: m.read, HTTP: http.DefaultClient, Shelf: m.shelf})
	}()
	m.t.Cleanup(func() { _ = m.end() })
}

func (m *machine) end() error {
	m.stop()
	err, ok := <-m.over
	if ok {
		close(m.over)
	}
	return err
}

func (p *popcan) farFor(id string) *far {
	p.Service.mu.Lock()
	defer p.Service.mu.Unlock()
	return p.far[id]
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never: %s", what)
}

func (p *popcan) server(id string) machines.ServerDetail {
	d, _ := p.Get(p.t.Context(), id)
	return d
}

func (p *popcan) code() machines.NewCode {
	p.t.Helper()
	c, err := p.NewCode(p.t.Context())
	if err != nil {
		p.t.Fatal(err)
	}
	return c
}

func joined(t *testing.T, n *machinetest.Net, p *popcan) *machine {
	t.Helper()
	m := newMachine(t, n)
	if _, err := m.join(p.code().Command); err != nil {
		t.Fatal(err)
	}
	m.run()
	until(t, "the machine works", func() bool { return p.server(m.id).State == machines.Works })
	return m
}

func TestAMachineJoinsGetsThePhoneAndLeaves(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)

	if _, err := p.Hello(ctx); !errors.Is(err, wire.ErrClosed) {
		t.Fatalf("without a code: %v", err)
	}
	c := p.code()
	if !strings.HasPrefix(c.Command, "popcan-join "+p.panel.URL+" PCJ1-") {
		t.Fatal(c.Command)
	}
	m := newMachine(t, n)
	got, err := m.join(c.Command)
	if err != nil || got.Name != "Server 2" || got.Address != wire.Main.Next() {
		t.Fatalf("%+v %v", got, err)
	}
	if again, err := m.join(c.Command); !errors.Is(err, helper.ErrPanel) || again.Machine != "" {
		t.Fatalf("a used code opens the door: %v", err)
	}
	m.id = got.Machine
	if v, err := p.Code(ctx, c.ID); err != nil || v.State != machines.CodeUsed || v.Machine == nil || v.Machine.ID != got.Machine {
		t.Fatalf("%+v %v", v, err)
	}
	m.run()
	until(t, "it works", func() bool { return p.server(m.id).State == machines.Works })
	d := p.server(m.id)
	if d.Main || d.Phone || d.Way != machines.WayDirect || d.Arch != "arm64" || len(d.Problems) != 0 || d.From != helperAt.Addr().String() {
		t.Fatalf("%+v", d)
	}
	list, err := p.List(ctx)
	if err != nil || len(list) != 2 || !list[0].Main || list[0].Phone || list[0].Name != "Living room" {
		t.Fatalf("%+v %v", list, err)
	}
	until(t, "its speed is known", func() bool { d, err := p.Check(ctx, m.id); return err == nil && d.Speed > 0 })

	at, err := p.PlacePhone(ctx, m.id)
	if err != nil || at.Machine != m.id || at.Made {
		t.Fatalf("%+v %v", at, err)
	}
	if _, err := p.placed.Create(ctx, devices.Spec{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: token}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.phone.Get(ctx, fleet.PhoneID); err != nil {
		t.Fatalf("it was made elsewhere: %v", err)
	}
	if _, err := p.here.Get(ctx, fleet.PhoneID); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("it was made here: %v", err)
	}
	if _, err := p.PlacePhone(ctx, p.me().id); !errors.Is(err, machines.ErrPhone) {
		t.Fatalf("a phone was moved: %v", err)
	}
	if _, err := p.Remove(ctx, m.id, false); !errors.Is(err, machines.ErrUsed) {
		t.Fatalf("a machine with the phone was removed: %v", err)
	}
	if err := p.placed.Delete(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	if v, err := p.Remove(ctx, m.id, false); err != nil || v.State != machines.Leaving || v.Phone {
		t.Fatalf("%+v %v", v, err)
	}
	until(t, "it is gone", func() bool { _, err := p.Get(ctx, m.id); return errors.Is(err, machines.ErrNotFound) })
	if at, err := p.Phone(ctx); err != nil || at.Machine != p.me().id {
		t.Fatalf("%+v %v", at, err)
	}
	next := newMachine(t, machinetest.NewNet(2))
	next.open = m.open
	if got, err := next.join(p.code().Command); err != nil || got.Address == wire.Main.Next() {
		t.Errorf("%+v %v", got, err)
	}
}

func TestJoining(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	open := func() wire.Key {
		word := strings.Fields(p.code().Command)
		c, err := wire.ParseCode(word[2])
		if err != nil {
			t.Fatal(err)
		}
		return c.Key(p.me().key.Public()).Public()
	}
	by, key := open(), machinetest.NewKey(t).Public()
	ask := func(by, key wire.Key) (wire.Joined, error) {
		return p.Join(ctx, by, wire.Join{Protocol: wire.Protocol, Key: key, Facts: fits})
	}
	if _, err := ask(machinetest.NewKey(t).Public(), key); !errors.Is(err, wire.ErrClosed) {
		t.Errorf("without a code: %v", err)
	}
	if _, err := ask(by, by); !errors.Is(err, wire.ErrMessage) {
		t.Errorf("with the key of the code: %v", err)
	}
	if _, err := ask(by, p.me().key.Public()); !errors.Is(err, wire.ErrMessage) {
		t.Errorf("with the main key: %v", err)
	}
	if _, err := p.Join(ctx, by, wire.Join{Protocol: wire.Protocol + 1, Key: key, Facts: fits}); !errors.Is(err, wire.ErrProtocol) {
		t.Errorf("another version: %v", err)
	}
	first, err := ask(by, key)
	if err != nil || first.Check() != nil || !p.me().key.Proves(first.Term) {
		t.Fatalf("%+v %v", first, err)
	}
	if again, err := ask(by, key); err != nil || again.Machine != first.Machine {
		t.Errorf("a lost answer: %+v %v", again, err)
	}
	if _, err := ask(by, machinetest.NewKey(t).Public()); !errors.Is(err, wire.ErrClosed) {
		t.Errorf("another key with a used code: %v", err)
	}
	if _, err := ask(open(), key); !errors.Is(err, wire.ErrClosed) {
		t.Errorf("a machine that is there already: %v", err)
	}
	comes := func() wire.Joined {
		t.Helper()
		got, err := p.Join(ctx, open(), wire.Join{Protocol: wire.Protocol, Key: key, Facts: fits, Back: first.Machine})
		if err != nil || got.Machine != first.Machine {
			t.Fatalf("%+v %v", got, err)
		}
		return got
	}
	for at, elsewhere := range map[string]bool{"": true, first.Machine: false} {
		if _, err := p.st.DB.ExecContext(ctx, "UPDATE devices SET data_id = 'd', machine = ? WHERE id = ?", at, fleet.PhoneID); err != nil {
			t.Fatal(err)
		}
		if got := comes(); got.PhoneElsewhere != elsewhere {
			t.Errorf("the phone is at %q: %+v", at, got)
		}
	}
	if _, err := p.st.DB.ExecContext(ctx, "UPDATE devices SET data_id = '', machine = '' WHERE id = ?", fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Remove(ctx, first.Machine, true); err != nil {
		t.Fatal(err)
	}
	if _, err := ask(open(), key); !errors.Is(err, wire.ErrClosed) {
		t.Errorf("a removed machine came back: %v", err)
	}
	if _, err := ask(by, key); !errors.Is(err, wire.ErrClosed) {
		t.Errorf("a removed machine came back with its old code: %v", err)
	}
	peers, err := p.Peers(ctx)
	if err != nil || slices.ContainsFunc(peers, func(x wire.Peer) bool { return x.Key == key || x.Key == by }) {
		t.Errorf("a removed machine is let in: %v", err)
	}
	late := open()
	clock.Advance(wire.CodeLives)
	if _, err := ask(late, machinetest.NewKey(t).Public()); !errors.Is(err, wire.ErrClosed) {
		t.Errorf("a code that ran out: %v", err)
	}
	oldest := p.code()
	clock.Advance(time.Second)
	for range openCodes {
		p.code()
	}
	if _, err := p.Code(ctx, oldest.ID); !errors.Is(err, machines.ErrNotFound) {
		t.Errorf("one code too many leaves the oldest: %v", err)
	}
	if live, err := p.st.Q.MachineCodesLive(ctx, clock.Now().Unix()); err != nil || len(live) != openCodes {
		t.Errorf("%d codes wait: %v", len(live), err)
	}
}

func TestOnlyWhoHoldsTheMainKeyCanReplaceThisServer(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	dir := t.TempDir()
	p := begin(t, n, mainAt, dir, clock)
	m := joined(t, n, p)
	f := func() *far { return p.farFor(m.id) }
	stranger := machinetest.NewKey(t)
	for name, lie := range map[string]wire.Term{
		"a number":      {Number: 1 << 60},
		"another proof": {Number: 1 << 60, Proof: p.me().term.Proof},
		"another key":   stranger.Prove(1<<60, m.id),
	} {
		p.believe(t.Context(), f(), lie)
		if p.newer.Load() {
			t.Fatalf("%s: this server gave up", name)
		}
	}

	clock.Advance(2 * time.Second)
	q := begin(t, n, otherAt, p.backup(), clock)
	until(t, "the copy opens its tunnel", func() bool { return q.line.Load() != nil })
	if q.me().key.Public() != p.me().key.Public() || q.me().term != (wire.Term{}) {
		t.Fatal("the copy gives orders by itself")
	}
	if err := m.end(); err != nil {
		t.Fatal(err)
	}
	open := m.open
	to := func(p *popcan) helper.Open {
		return func(ctx context.Context, l helper.Line) (helper.Tunnel, error) {
			l.Addresses = p.addresses(ctx)
			return open(ctx, l)
		}
	}
	m.open = to(q)
	m.run()
	until(t, "the copy reaches the machine", func() bool { return q.server(m.id).State == machines.Works })
	if _, err := q.TakeOver(t.Context(), true, false); err != nil || q.me().term.Number <= p.me().term.Number {
		t.Fatal("the copy is not the newer one", err)
	}
	if q.server(m.id).Speed != 0 {
		t.Error("nobody measured the line")
	}
	until(t, "the machine heard the newer term", func() bool {
		facts, err := q.farFor(m.id).phone.Facts(t.Context())
		return err == nil && facts.Term.Number == q.me().term.Number
	})

	if err := m.end(); err != nil {
		t.Fatal(err)
	}
	m.open = to(p)
	m.run()
	clock.Advance(2 * factsEvery)
	until(t, "the old one hears that it was replaced", func() bool { return p.newer.Load() })
	if err := f().phone.Look(t.Context(), p.addresses(t.Context())); !errors.Is(err, remote.ErrNoTerm) {
		t.Errorf("the old one still gives orders: %v", err)
	}
	unaware := remote.New(remote.Options{
		Net: p, Address: f().address, Term: func() wire.Term { return p.me().term }, Placement: func() int64 { return 1 }, Settings: p.o.Settings, Log: p.o.Log,
	})
	if err := unaware.Look(t.Context(), p.addresses(t.Context())); !errors.Is(err, wire.ErrTerm) {
		t.Errorf("the machine still takes orders of the old one: %v", err)
	}
	_ = unaware.Close()
	if q.newer.Load() {
		t.Error("the newer one gave up")
	}

	if err := m.end(); err != nil {
		t.Fatal(err)
	}
	m.open = to(q)
	m.run()
	until(t, "the machine is back at the newer one", func() bool { return q.server(m.id).State == machines.Works })
	ctx, spec := t.Context(), devices.Spec{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: token}
	if _, err := q.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	if _, err := q.placed.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if err := f().phone.Delete(ctx, fleet.PhoneID); err == nil {
		t.Error("the old one deleted the phone of the newer one")
	}
	if _, err := m.phone.Get(ctx, fleet.PhoneID); err != nil {
		t.Errorf("the phone is gone: %v", err)
	}
	if err := q.placed.Delete(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Remove(ctx, m.id, false); err != nil {
		t.Fatal(err)
	}
	until(t, "it left the newer one", func() bool { _, err := q.Get(ctx, m.id); return errors.Is(err, machines.ErrNotFound) })
}

func (p *popcan) make() {
	p.t.Helper()
	if _, err := p.placed.Create(p.t.Context(), devices.Spec{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: token}); err != nil {
		p.t.Fatal(err)
	}
	data, err := p.placed.DataID(p.t.Context(), fleet.PhoneID)
	if err == nil {
		err = p.st.Q.SetDeviceData(p.t.Context(), db.SetDeviceDataParams{DataID: data, ID: fleet.PhoneID})
	}
	if err != nil {
		p.t.Fatal(err)
	}
}

func TestAMachineWithAPhoneNobodyKnowsHereIsNotRemoved(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	p.make()
	if _, err := p.st.DB.ExecContext(ctx, "UPDATE devices SET machine = '', data_id = ''"); err != nil {
		t.Fatal(err)
	}
	if err := p.readPlace(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Remove(ctx, m.id, false); !errors.Is(err, machines.ErrUsed) {
		t.Fatalf("removed with a phone from before: %v", err)
	}
	if _, err := m.phone.Get(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	if err := m.phone.Delete(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Remove(ctx, m.id, false); err != nil {
		t.Fatal(err)
	}
}

func TestTheOldSideOfAMoveLeavesWithItsMachine(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	at, err := p.PlacePhone(ctx, m.id)
	if err != nil || at.Machine != m.id {
		t.Fatal(at, err)
	}
	p.make()
	was, err := p.st.Q.PhonePlaced(ctx, fleet.PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.st.DB.ExecContext(ctx, "UPDATE devices SET machine = '', data_id = 'd1', placement = placement + 1"); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(p.readPlace(ctx),
		p.st.Q.WayBackPut(ctx, db.WayBackPutParams{Job: "sjob_a", Thing: fleet.MoveThing, Kind: "move", Machine: m.id, Placement: was.Placement, LeftAt: 1, DeleteAt: 1 << 40}),
		p.st.Q.ServerJobCreate(ctx, db.ServerJobCreateParams{ID: "sjob_b", Thing: fleet.MoveThing, Kind: "move", Step: "warm", Data: "{}", Actor: "owner", StartedAt: 1})); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Remove(ctx, m.id, false); !errors.Is(err, machines.ErrState) {
		t.Fatalf("while the phone moves: %v", err)
	}
	if _, err := p.st.Q.ServerJobEnd(ctx, db.ServerJobEndParams{Status: "done", EndedAt: 2, ID: "sjob_b"}); err != nil {
		t.Fatal(err)
	}
	if v, err := p.Remove(ctx, m.id, false); err != nil || v.State != machines.Leaving {
		t.Fatal(v, err)
	}
	if _, err := m.phone.DataID(ctx, fleet.PhoneID); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal("the old side stays on a machine that is no longer Popcan's:", err)
	}
	if ways, err := p.st.Q.WaysBackOf(ctx, fleet.MoveThing); err != nil || len(ways) != 0 {
		t.Fatal(ways, err)
	}
}

func TestANewCodeBringsAMachineBackOrTakesItOver(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	p.make()
	_ = m.end()
	was := m.id
	got, err := m.join(p.code().Command)
	if err != nil || got.Machine != was || got.Address != wire.Main.Next() {
		t.Fatalf("it did not come back: %+v %v", got, err)
	}
	m.run()
	until(t, "the phone answers again", func() bool { _, err := p.placed.Get(ctx, fleet.PhoneID); return err == nil })
	if list, err := p.List(ctx); err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	old := fits
	old.Protocol--
	m.facts.Store(&old)
	if _, err := p.Check(ctx, was); err != nil {
		t.Fatal(err)
	}
	if _, err := p.DeletePhone(ctx); !errors.Is(err, wire.ErrProtocol) {
		t.Fatalf("the phone of a machine with another version: %v", err)
	}

	_ = m.end()
	m.facts.Store(&fits)
	if _, err := p.Remove(ctx, was, true); err != nil {
		t.Fatal(err)
	}
	c := p.code()
	if _, err := m.join(c.Command); !errors.Is(err, helper.ErrPhone) {
		t.Fatalf("a phone nobody commands stays: %v", err)
	}
	if _, err := m.phone.Get(ctx, fleet.PhoneID); err != nil {
		t.Fatalf("it went without a word: %v", err)
	}
	m.deletePhone = true
	if got, err = m.join(c.Command); err != nil || got.Machine == was {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := m.phone.Get(ctx, fleet.PhoneID); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("the phone of before is still there: %v", err)
	}
	m.run()
	until(t, "it works", func() bool { return p.server(m.id).State == machines.Works })
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
}

func TestAStashFromBeforeTheMachinesGetsTheKeyBack(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	dir := t.TempDir()
	p := begin(t, n, mainAt, dir, clock)
	p.code()
	was := p.me()
	row, err := p.st.Q.MachineSelf(ctx)
	if err == nil {
		err = errors.Join(p.o.Secrets.Delete(ctx, row.KeySecret), p.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	q := begin(t, machinetest.NewNet(2), mainAt, dir, clock)
	until(t, "it is up again", func() bool { return q.line.Load() != nil })
	if me := q.me(); me.key.Public() != was.key.Public() || me.term != was.term {
		t.Errorf("%+v, was %+v", me, was)
	}
	if err := q.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "machine")); len(left) > 2 {
		t.Errorf("after a reset: %v", left)
	}
}

func TestOneExitMoreIsRefusedBeforeAllStop(t *testing.T) {
	t.Parallel()
	var left atomic.Int64
	left.Store(1)
	p := begin(t, machinetest.NewNet(1), mainAt, t.TempDir(), machinetest.NewClock(), func(o *Options) {
		o.Room = func(context.Context) (int, error) { return int(left.Load()), nil }
	})
	p.code()
	id := p.me().id
	for range 2 {
		if _, err := p.SetExit(t.Context(), id, true); err != nil {
			t.Fatal(err)
		}
		left.Store(0)
	}
	if _, err := p.SetExit(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetExit(t.Context(), id, true); !errors.Is(err, machines.ErrExits) {
		t.Fatal(err)
	}
}

func TestARestartKeepsTheTermAndTheMachines(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	dir := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(dir, "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	p := begin(t, n, mainAt, dir, clock)
	p.code()
	was := p.me()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	q := begin(t, machinetest.NewNet(2), mainAt, dir, clock)
	until(t, "it is up again", func() bool { return q.line.Load() != nil })
	if me := q.me(); me.id != was.id || me.term != was.term || me.key.Public() != was.key.Public() {
		t.Errorf("%+v, was %+v", me, was)
	}
}

func TestAMachineThatIsAwayIsToldOnce(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	p.cut(n, true)
	until(t, "it is away", func() bool { return p.server(m.id).State == machines.Away })
	if d := p.server(m.id); d.Since == 0 || d.Way != machines.WayNone || !slices.ContainsFunc(d.Problems, func(x machines.Problem) bool { return x.Code == machines.ProblemAway }) {
		t.Errorf("%+v", d)
	}
	for name, err := range map[string]error{
		"remove": func() error { _, err := p.Remove(ctx, m.id, false); return err }(),
		"check":  func() error { _, err := p.Check(ctx, m.id); return err }(),
		"update": func() error { _, err := p.Update(ctx, m.id); return err }(),
	} {
		if !errors.Is(err, wire.ErrAway) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := p.PlacePhone(ctx, m.id); !errors.Is(err, machines.ErrFit) {
		t.Errorf("the phone was placed on a machine that is away: %v", err)
	}
	silent := func() bool { return slices.Contains(p.said(), "Server 2 does not answer") }
	if silent() {
		t.Error("the owner was told at once")
	}
	// On a busy machine a packet from before the cut is read only now, and the time counts anew.
	until(t, "the owner is told", func() bool { clock.Advance(tellAfter); return silent() })
	p.cut(n, false)
	until(t, "it is back", func() bool { return slices.Contains(p.said(), "Server 2 is back") })
	if got := p.said(); len(got) != 3 {
		t.Errorf("%q", got)
	}
}

func TestThePlaceOfThePhoneStaysWhileItMoves(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := machinetest.NewNet(1)
	p := begin(t, n, mainAt, t.TempDir(), machinetest.NewClock())
	m := joined(t, n, p)
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	p.make()
	data := `{"from":{"machine":"` + m.id + `"},"to":{"machine":""}}`
	if err := p.st.Q.ServerJobCreate(ctx, db.ServerJobCreateParams{ID: "sjob_a", Thing: fleet.MoveThing, Kind: "move", Step: "copy", Data: data, Actor: "owner", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	_, deleted := p.DeletePhone(ctx)
	_, placed := p.PlacePhone(ctx, p.me().id)
	_, lost := p.Remove(ctx, m.id, true)
	for what, err := range map[string]error{"deleted": deleted, "placed": placed, "lost": lost} {
		if !errors.Is(err, machines.ErrMoving) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := p.moving(ctx, "mach_other"); err != nil {
		t.Error("a machine that has no part in the move:", err)
	}
	if at := p.where(); at.Machine != m.id {
		t.Error(at)
	}
	if _, err := p.st.Q.ServerJobStep(ctx, db.ServerJobStepParams{Step: "confirm", Data: strings.Replace(data, "{", `{"switched":true,`, 1), ID: "sjob_a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Remove(ctx, m.id, true); err != nil {
		t.Error("a machine that died after the phone came there cannot be removed:", err)
	}
	if _, err := p.DeletePhone(ctx); !errors.Is(err, machines.ErrMoving) {
		t.Error(err)
	}
}

func TestALostMachineLeavesWhatTheWayBackNeeds(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := machinetest.NewNet(1)
	p := begin(t, n, mainAt, t.TempDir(), machinetest.NewClock())
	m := joined(t, n, p)
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	p.make()
	was, err := p.st.Q.GetDevice(ctx, fleet.PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.st.Q.WayBackPut(ctx, db.WayBackPutParams{Job: "sjob_a", Thing: fleet.MoveThing, Kind: "move", Placement: 1, LeftAt: 1, DeleteAt: 1 << 40}); err != nil {
		t.Fatal(err)
	}
	n.Cut(helperAt, true)
	if _, err := p.Remove(ctx, m.id, true); err != nil {
		t.Fatal(err)
	}
	if d, err := p.st.Q.GetDevice(ctx, fleet.PhoneID); err != nil || d.Machine != m.id || d.DataID != was.DataID || d.Placement != was.Placement {
		t.Fatalf("%+v %v", d, err)
	}
	if at, err := p.Phone(ctx); err != nil || at.Made {
		t.Fatalf("%+v %v", at, err)
	}
	if _, err := p.PlacePhone(ctx, p.me().id); !errors.Is(err, machines.ErrKept) {
		t.Fatal("a new phone beside the old one:", err)
	}
	if _, err := p.st.Q.WayBackDelete(ctx, "sjob_a"); err != nil {
		t.Fatal(err)
	}
	if freed, err := p.st.Q.PhoneFree(ctx); err != nil || freed != 1 {
		t.Fatal(freed, err)
	}
	if err := p.readPlace(ctx); err != nil {
		t.Fatal(err)
	}
	if at, err := p.PlacePhone(ctx, p.me().id); err != nil || at.Made {
		t.Fatalf("%+v %v", at, err)
	}
}

func TestATargetSaysWhetherAPhoneCanMoveThere(t *testing.T) {
	t.Parallel()
	n := machinetest.NewNet(1)
	p := begin(t, n, mainAt, t.TempDir(), machinetest.NewClock())
	m := joined(t, n, p)
	if there, ok := p.target(m.id); !ok || !there {
		t.Fatal("an engine that carries and tries:", there, ok)
	}
	f := p.farFor(m.id)
	until(t, "no look at the machine goes on, which would bring its own answer back", func() bool { return f.busy.CompareAndSwap(false, true) })
	defer f.busy.Store(false)
	f.mu.Lock()
	f.said.Facts.Moves, f.starts = false, time.Time{}
	f.mu.Unlock()
	if there, _ := p.target(m.id); there {
		t.Fatal("a phone would move to a machine that cannot take it")
	}
}

func (p *popcan) target(id string) (moves, found bool) {
	list, err := p.Targets(p.t.Context())
	if err != nil {
		p.t.Fatal(err)
	}
	for _, x := range list {
		if x.Machine == id {
			return x.Moves, true
		}
	}
	return false, false
}

func TestALostMachineTakesThePhoneAlong(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	if arch := p.placed.Arch(); arch != fits.Arch {
		t.Errorf("the phone runs on %q", arch)
	}
	if err := p.st.Q.SetDeviceData(ctx, db.SetDeviceDataParams{DataID: "data1", ID: fleet.PhoneID}); err != nil {
		t.Fatal(err)
	}
	was := p.where()
	p.cut(n, true)
	if _, err := p.Remove(ctx, m.id, true); err != nil {
		t.Fatal(err)
	}
	d, err := p.st.Q.GetDevice(ctx, fleet.PhoneID)
	if err != nil || d.Machine != "" || d.DataID != "" || d.State != "stopped" || d.Placement <= was.Placement {
		t.Errorf("%+v %v", d, err)
	}
	if at, err := p.Place(ctx); err != nil || at.Machine != "" {
		t.Errorf("%+v %v", at, err)
	}
}

func TestOffOpensNothingAndMakesNoPhoneHere(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	dir := t.TempDir()
	p := begin(t, n, mainAt, dir, clock)
	m := joined(t, n, p)
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	p.off.Store(true)
	p.Kick()
	until(t, "the tunnel is closed", func() bool { return p.line.Load() == nil })
	if _, err := p.placed.Create(ctx, devices.Spec{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: token}); !errors.Is(err, wire.ErrAway) {
		t.Errorf("%v", err)
	}
	if _, err := p.here.Get(ctx, fleet.PhoneID); !errors.Is(err, devices.ErrNotFound) {
		t.Errorf("a second phone was made here: %v", err)
	}
	if peers, err := p.Peers(ctx); err != nil || len(peers) != 0 {
		t.Errorf("%v %v", peers, err)
	}
	if _, err := p.Hello(ctx); !errors.Is(err, wire.ErrClosed) {
		t.Error(err)
	}
	w := httptest.NewRecorder()
	p.ServeLink(w, httptest.NewRequest(http.MethodGet, wire.LinkPath, nil))
	if w.Code != http.StatusNotFound {
		t.Error(w.Code)
	}
	p.off.Store(false)
	p.Kick()
	until(t, "it works again", func() bool { return p.server(m.id).State == machines.Works })
}

func TestAServerWithTheSwitchOffHasNoKeyAndNoRow(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	s, err := New(t.Context(), Options{Store: st, Dir: filepath.Join(dir, "machine"), Phone: fleet.PhoneID, On: func(context.Context) bool { return false }, Here: remote.Place{Phone: fake.New(nil)}})
	if err != nil {
		t.Fatal(err)
	}
	s.round(t.Context())
	rows, err := st.Q.MachineList(t.Context())
	if err != nil || len(rows) != 0 || s.line.Load() != nil {
		t.Errorf("%v %v", rows, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "machine")); !errors.Is(err, os.ErrNotExist) {
		t.Error("it left files")
	}
	if err := s.Close(); err != nil {
		t.Error(err)
	}
}

func TestTheLinesOfAPhoneElsewhere(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	var copies atomic.Pointer[netip.Addr]
	p := begin(t, n, mainAt, t.TempDir(), clock, func(o *Options) {
		o.Exit = func(_ context.Context, _ wire.Net, machine netip.Addr, _ netip.AddrPort) (net.Conn, error) {
			c, other := net.Pipe()
			go func() { _, _ = io.WriteString(other, machine.String()); _ = other.Close() }()
			return c, nil
		}
		o.Copies = func(a netip.Addr) bool { at := copies.Load(); return at != nil && a == *at }
	})
	m := joined(t, n, p)
	if s, err := p.Site(ctx); err != nil || s.Machine != "" {
		t.Fatal(s, err)
	}
	in, err := p.Egress(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	if p.allow(m.id, wire.PortBackups) {
		t.Error("a machine without a run comes to the backups")
	}
	copies.Store(&p.far[m.id].address)
	if !p.allow(m.id, wire.PortBackups) || p.allow("", wire.PortBackups) || p.allow(m.id, wire.PortEgress) {
		t.Error("a run opens the wrong port, or none")
	}
	copies.Store(nil)
	if p.allow(m.id, wire.PortEgress) || p.allow("", wire.PortEgress) {
		t.Error("a machine without the phone reaches the ways out")
	}
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	if !p.allow(m.id, wire.PortEgress) || p.allow(m.id, wire.PortOrders) || !p.allow(m.id, wire.PortBackups) || p.allow(m.id, wire.PortCopies) {
		t.Error("the phone's machine reaches the wrong ports")
	}
	door := p.MainDoor(m.id)
	if !p.allow(m.id, wire.PortMain) || p.allow("", wire.PortMain) || p.allow("m_other", wire.PortMain) {
		t.Error("the data of this machine is open to the wrong one")
	}
	if err := door.Close(); err != nil || p.allow(m.id, wire.PortMain) {
		t.Error("the data stays open", err)
	}
	if s, err := p.Site(ctx); !errors.Is(err, machines.ErrNetworks) || s.Machine != m.id {
		t.Errorf("%+v %v", s, err)
	}
	more := fits
	more.Networks.Guard = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	m.facts.Store(&more)
	if _, err := p.Check(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	m.facts.Store(&fits)
	if _, err := p.Check(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	if s, err := p.Site(ctx); err != nil || len(s.Networks.Guard) != 1 {
		t.Errorf("what was told once is forgotten: %+v %v", s, err)
	}

	to := netip.MustParseAddrPort("198.51.100.200:443")
	if _, err := p.DialExit(ctx, p.me().id, to); !errors.Is(err, machines.ErrNotFound) {
		t.Errorf("a machine that is no exit: %v", err)
	}
	for _, id := range []string{m.id, p.me().id} {
		if v, err := p.SetExit(ctx, id, true); err != nil || !v.Exit {
			t.Fatal(v, err)
		}
	}
	list, err := p.Exits(ctx)
	if err != nil || len(list) != 1 || list[0].Machine != p.me().id || list[0].Away {
		t.Errorf("%+v %v", list, err)
	}
	c, err := p.DialExit(ctx, m.id, to)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(c); string(b) != wire.Main.Next().String() {
		t.Errorf("%q", b)
	}
	if f, err := keeps.Through(p.DialShelf).Facts(ctx, m.id); err != nil || f.Free != 30 {
		t.Errorf("the shelf there: %+v %v", f, err)
	}
	for _, id := range []string{p.me().id, "m_aaaaaaaaaaaaaaaa"} {
		if _, err := p.DialShelf(ctx, id); !errors.Is(err, machines.ErrNotFound) {
			t.Errorf("the shelf of %s: %v", id, err)
		}
	}
	p.cut(n, true)
	until(t, "it is away", func() bool { return p.server(m.id).State == machines.Away })
	if _, err := p.DialExit(ctx, m.id, to); !errors.Is(err, wire.ErrAway) {
		t.Error(err)
	}
	if _, err := p.DialShelf(ctx, m.id); !errors.Is(err, wire.ErrAway) {
		t.Error(err)
	}
}

func TestLoginsForAPhoneElsewhere(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	if name, ok := p.Open(ctx); name != "" || !ok || !p.May(ctx, "e1", "a") || len(p.questions()) != 0 {
		t.Fatal("something is asked on the machine Popcan runs on")
	}
	p.code()
	id := ids.New(wire.MachineID)
	if err := p.st.Q.MachineAdd(ctx, db.MachineAddParams{ID: id, Name: "Attic", PublicKey: machinetest.NewKey(t).Public().String(), Address: "10.77.0.2", Now: clock.Now().Unix()}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.st.Q.PhonePlace(ctx, db.PhonePlaceParams{Machine: id, ID: fleet.PhoneID}); err != nil {
		t.Fatal(err)
	}
	if err := p.readPlace(ctx); err != nil {
		t.Fatal(err)
	}

	first := Login{id, "e0", "shop.example"}
	if p.May(ctx, first.Entry, first.Target) || !slices.Equal(p.questions(), []Login{first}) {
		t.Fatalf("the first time: %v", p.questions())
	}
	if err := p.AnswerLogin(ctx, first, true); err != nil || !p.May(ctx, first.Entry, first.Target) || p.May(ctx, first.Entry, "other.example") {
		t.Fatal("a yes is for that login at that site", err)
	}
	p.Filled(ctx, first.Entry, first.Target)
	p.Sent(ctx, first.Entry, first.Target)
	if l, err := p.Logins(ctx); err != nil || !slices.ContainsFunc(l.Asked, func(x machines.PhoneLogin) bool { return x.Entry == "e0" && x.SentAt != 0 && x.FilledAt == 0 }) {
		t.Fatalf("sent, and not known to be filled in: %+v %v", l, err)
	}
	p.Filled(ctx, first.Entry, first.Target)
	refused := Login{id, "e1", "bank.example"}
	p.May(ctx, refused.Entry, refused.Target)
	if err := p.AnswerLogin(ctx, refused, false); err != nil {
		t.Fatal(err)
	}
	was := len(p.questions())
	if p.May(ctx, refused.Entry, refused.Target) || len(p.questions()) != was {
		t.Error("a no is asked again")
	}

	for i := range 50 {
		if p.May(ctx, "x"+strconv.Itoa(i), "shop.example") {
			t.Fatal("a login was given without a yes")
		}
	}
	if got := len(p.questions()); got > was+maxLogins {
		t.Errorf("%d questions", got)
	}
	if name, ok := p.Open(ctx); ok || name != "Attic" || p.May(ctx, first.Entry, first.Target) {
		t.Error("a login still goes there")
	}
	if got := p.said(); !slices.Equal(got, []string{"Logins on Attic are stopped"}) {
		t.Errorf("%q", got)
	}
	l, err := p.Logins(ctx)
	if err != nil || l.StoppedAt == 0 || len(l.Asked) == 0 || !slices.ContainsFunc(l.Asked, func(x machines.PhoneLogin) bool { return x.Entry == "e0" && x.FilledAt != 0 }) {
		t.Fatalf("%+v %v", l, err)
	}
	clock.Advance(time.Second)
	if l, err := p.AllowLogins(ctx, true); err != nil || l.StoppedAt != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	clock.Advance(time.Second)
	if !p.May(ctx, first.Entry, first.Target) {
		t.Error("it does not go on after the owner's yes")
	}
	if l, err := p.AllowLogins(ctx, false); err != nil || l.StoppedAt == 0 || p.May(ctx, first.Entry, first.Target) {
		t.Errorf("%+v %v", l, err)
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	p.code()
	id := p.me().id
	for _, bad := range []string{"", "  ", strings.Repeat("x", machines.MaxName+1), "a\nb", "a\u202eb"} {
		if _, err := p.Rename(t.Context(), id, bad); !errors.Is(err, machines.ErrName) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if v, err := p.Rename(t.Context(), id, " Attic "); err != nil || v.Name != "Attic" {
		t.Errorf("%+v %v", v, err)
	}
	if _, err := p.Remove(t.Context(), id, true); !errors.Is(err, machines.ErrMain) {
		t.Error(err)
	}
	if _, err := p.Update(t.Context(), id); !errors.Is(err, machines.ErrMain) {
		t.Error(err)
	}
	if _, err := p.Rename(t.Context(), "m_none", "x"); !errors.Is(err, machines.ErrNotFound) {
		t.Error(err)
	}
}

func TestTheServerEndsWhileAConnectionWaitsForTheWaysOut(t *testing.T) {
	t.Parallel()
	p := &Service{}
	p.ctx, p.cancel = context.WithCancel(t.Context())
	in, err := p.Egress(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	over := make(chan struct{})
	go func() { defer close(over); in.(*follower).accept(ln) }()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	<-over
	if _, err := in.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Error(err)
	}
}
