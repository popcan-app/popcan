// Package helper is a machine that works for the main machine of a Popcan elsewhere: it takes orders, answers
// questions and leads connections to the phone that lies here.
package helper

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/public"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	// lingers is how long a machine that left still answers after the main one heard it, and unheard when it did not.
	lingers = time.Minute
	unheard = 24 * time.Hour
	// goesOn is how long a phone goes on without a word from the main machine. Nobody may be left who can stop it.
	goesOn   = 30 * 24 * time.Hour
	quietAsk = time.Hour
	// askGone is how often a machine that hears nothing asks whether it was removed.
	askGone = time.Minute
	// againGone is how soon it tries again while nobody answers after a start, or while something still runs after a removal.
	againGone = 2 * time.Second
)

var (
	ErrNotJoined = errors.New("helper: this machine belongs to no Popcan")
	// ErrLeft is the end of a machine that was told to leave. Nothing of the bond is left then.
	ErrLeft = errors.New("helper: this machine left its Popcan")

	errNotOff = errors.New("helper: the engine for server apps is not there")
)

// Line is what one end of the tunnel is made of.
type Line struct {
	Key       wire.PrivateKey
	Address   netip.Addr
	Main      wire.Key
	Addresses wire.Addresses
	// Last is where the main machine was reached last, and Reached is told when that is another address.
	Last    wire.Addresses
	Reached func(wire.Addresses)
	Former  []wire.Addresses
}

// Tunnel is this machine's end.
type Tunnel interface {
	wire.Net
	io.Closer
	// Look replaces where it looks for the main machine. Connections stay. It does not wait for a name or an answer.
	Look(wire.Addresses) error
}

// Dial opens an address in the tunnel.
type Dial func(ctx context.Context, address string) (net.Conn, error)

// Open makes a tunnel. It does not wait for the main machine, which may be away.
type Open func(ctx context.Context, l Line) (Tunnel, error)

type Options struct {
	// Dir holds the machine's own files, Wishes what it asks of root.
	Dir, Wishes string
	// Phone runs phones on this machine. It reads Settings of the context where it needs them.
	Phone devices.Provider
	// Apps runs the server apps of this machine. Without one it takes none.
	Apps Apps
	// AppsLost says why there is no Apps on a machine that may have some. It cannot leave then.
	AppsLost error
	Open     Open
	// HTTP reaches the panel's address, where this machine asks whether it was removed. Without it it does not ask.
	HTTP *http.Client
	// Backups makes the engine of the backups, whose runs reach the main machine through dial.
	Backups func(dial Dial) engine.Engine
	Facts   func(ctx context.Context) wire.Facts
	// Public opens public addresses for apps of a phone elsewhere. Without one it is public.New.
	Public *public.Way
	// Main makes this machine the main one. Without it such orders are errors.ErrUnsupported.
	Main Successor
	// Shelf keeps backups of the main machine. Without it there are none here.
	Shelf Shelf
	// Heard is told of the term of every order before anything is done for it, and refuses the order with an error.
	Heard func(wire.Term) error
	Log   *slog.Logger
}

type Helper struct {
	o      Options
	base   context.Context
	stop   context.CancelFunc
	works  sync.WaitGroup
	left   chan struct{}
	moved  chan struct{}
	linger time.Duration
	// told closes once the main machine heard that this one left.
	told     chan struct{}
	toldOnce sync.Once
	goesOn   time.Duration
	quietAsk time.Duration
	askGone  time.Duration
	// runs closes once the apps may start.
	againGone time.Duration
	runs      chan struct{}
	runOnce   sync.Once
	// heard is when the main machine called last, in nanoseconds.
	heard atomic.Int64
	// off says that everything was turned off after a removal.
	off atomic.Bool
	// at is told where an order is, for tests that end the machine there.
	at func(point string)
	// listen is where the phone's sidecar comes for its way out.
	listen func(ctx context.Context, at netip.AddrPort) (net.Listener, error)

	mu      sync.Mutex
	backups engine.Engine
	files   files
	bond    bond
	placed  placed
	orders  ledger
	leaving bool
	tunnel  Tunnel
	lends   map[string]*lending
}

// Load reads what the machine knows. It touches no phone: a phone starts when the main machine says so.
func Load(o Options) (*Helper, error) {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Public == nil {
		o.Public = public.New(public.Options{})
	}
	h := &Helper{o: o, files: files(o.Dir), left: make(chan struct{}), moved: make(chan struct{}, 1), linger: lingers, told: make(chan struct{}), goesOn: goesOn, quietAsk: quietAsk, askGone: askGone, againGone: againGone, runs: make(chan struct{}), at: func(string) {}}
	h.listen = func(ctx context.Context, at netip.AddrPort) (net.Listener, error) {
		return (&net.ListenConfig{}).Listen(ctx, "tcp", at.String())
	}
	if o.Backups != nil {
		h.backups = o.Backups(h.dial)
	}
	h.orders.files = h.files
	err := h.files.read(bondFile, &h.bond)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotJoined
	}
	if err == nil {
		err = h.bond.check()
	}
	if err != nil {
		return nil, err
	}
	if err := h.files.read(placedFile, &h.placed); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := h.orders.load(); err != nil {
		if !errors.Is(err, errBroken) {
			return nil, err
		}
		o.Log.Error("the list of orders is broken and begins anew")
		h.orders.entries = nil
	}
	if h.orders.left() {
		h.leaving = true
		close(h.left)
	}
	h.base, h.stop = context.WithCancel(context.Background())
	return h, nil
}

func (h *Helper) line() (Line, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key, err := wire.ParsePrivateKey(h.bond.Key)
	j := h.bond.Joined
	return Line{Key: key, Address: j.Address, Main: j.Main, Addresses: wire.Addresses{UDP: j.UDP, Panel: j.Panel}, Last: h.bond.Last, Reached: h.reached, Former: h.bond.Former}, err
}

func (h *Helper) reached(at wire.Addresses) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Another join may have written a bond of its own, and a machine that left has none.
	var now bond
	if h.files.read(bondFile, &now) != nil || !now.same(h.bond) {
		return
	}
	next := h.bond
	next.Last = at
	if err := h.files.write(bondFile, next); err != nil {
		h.o.Log.Warn("the address that works is not written down", "err", err)
		return
	}
	h.bond = next
}

// Close ends the orders under way. They are cut.
func (h *Helper) Close() {
	h.mu.Lock()
	h.stop()
	h.mu.Unlock()
	h.works.Wait()
}

// Take begins an order, or says how far it is when it was taken before.
func (h *Helper) Take(o wire.Order) (wire.Report, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	term := h.bond.Joined.Term
	if o.Term.Number < term.Number {
		return wire.Report{}, wire.ErrTerm
	}
	if h.o.Heard != nil {
		if err := h.o.Heard(o.Term); err != nil {
			h.o.Log.Error("an order cannot be taken yet", "order", o.ID, "err", err)
			return wire.Report{}, errors.Join(devices.ErrUnavailable, err)
		}
	}
	if e := h.orders.find(o.ID); e != nil {
		if e.Order.Kind != o.Kind || e.Order.Placement != o.Placement {
			return wire.Report{}, wire.ErrMessage
		}
		return e.Report, nil
	}
	if o.Protocol != wire.Protocol && o.Kind != wire.MachineUpdate && o.Kind != wire.MachineLeave {
		return wire.Report{}, wire.ErrProtocol
	}
	args, err := o.Read()
	if err != nil {
		return wire.Report{}, err
	}
	if h.leaving {
		if o.Kind == wire.MachineLeave && !h.orders.left() {
			// It may still fail, and the main machine must not take it for done.
			return wire.Report{}, wire.ErrFull
		}
		h.hears()
		return wire.Report{}, wire.ErrClosed
	}
	if h.base.Err() != nil {
		return wire.Report{}, devices.ErrUnavailable
	}
	if o.Kind != wire.MachineLeave && h.orders.beside(o.Kind) >= maxRunning {
		return wire.Report{}, wire.ErrFull
	}
	phone, isPhone := args.(wire.Phone)
	if isPhone && (o.Placement < h.placed.Placement || o.Kind == wire.PhoneDelete && o.Placement != h.placed.Placement) {
		return wire.Report{}, wire.ErrPlacement
	}
	if err := h.believe(o, phone.ID); err != nil {
		h.o.Log.Error("an order cannot be written down", "order", o.ID, "err", err)
		return wire.Report{}, devices.ErrUnavailable
	}
	ctx, stop := context.WithCancel(h.base)
	if isPhone {
		ctx = withSettings(ctx, phone.Settings)
	}
	e, err := h.orders.begin(o, stop, phone.Snapshot)
	if err != nil {
		stop()
		h.o.Log.Error("an order cannot be written down", "order", o.ID, "err", err)
		return wire.Report{}, devices.ErrUnavailable
	}
	if o.Kind == wire.MachineLeave {
		h.leaving = true
	}
	r := e.Report
	h.works.Go(func() {
		defer stop()
		h.work(ctx, e, args)
	})
	return r, nil
}

// believe keeps a higher term and a higher placement before anything is done for them.
func (h *Helper) believe(o wire.Order, phone string) error {
	if o.Term.Number > h.bond.Joined.Term.Number {
		next := h.bond
		next.Joined.Term = o.Term
		if err := h.files.write(bondFile, next); err != nil {
			return err
		}
		h.bond = next
	}
	next := h.placed
	if o.Placement > 0 && !o.Kind.App() {
		next.Placement = o.Placement
	}
	if phone != "" {
		next.Phone = phone
	}
	if next == h.placed {
		return nil
	}
	if err := h.files.write(placedFile, next); err != nil {
		return err
	}
	h.placed = next
	return nil
}

func (h *Helper) work(ctx context.Context, e *entry, args any) {
	h.at("noted")
	v, err := h.do(ctx, e, args)
	h.at("worked")
	r := wire.Report{ID: e.Order.ID, State: wire.Done, Answer: wire.Say(v, err)}
	if err != nil && ctx.Err() != nil {
		r = cutReport(e.Order.ID)
	}
	h.mu.Lock()
	r.Progress = e.Report.Progress
	if r.State == wire.Cut {
		r.Progress = nil
	}
	if werr := h.orders.end(e, r); werr != nil {
		h.o.Log.Error("the end of an order cannot be written down", "order", e.Order.ID, "err", werr)
	}
	if e.Order.Kind == wire.MachineLeave {
		if h.leaving = h.orders.left(); h.leaving {
			close(h.left)
		}
	}
	h.mu.Unlock()
	h.at("written")
	if err != nil {
		h.o.Log.Warn("an order failed", "order", e.Order.ID, "kind", e.Order.Kind, "code", wire.Refuse(err).Code)
	} else {
		h.o.Log.Info("an order is done", "order", e.Order.ID, "kind", e.Order.Kind)
	}
	select {
	case h.moved <- struct{}{}:
	default:
	}
}

// Report waits up to wait for the end of an order.
func (h *Helper) Report(ctx context.Context, id string, wait time.Duration) (wire.Report, error) {
	h.mu.Lock()
	e := h.orders.find(id)
	h.mu.Unlock()
	if e == nil {
		return wire.Report{}, wire.ErrOrder
	}
	if wait > 0 {
		t := time.NewTimer(min(wait, wire.MaxWait))
		defer t.Stop()
		select {
		case <-e.done:
		case <-t.C:
		case <-ctx.Done():
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if e.Order.Kind == wire.MachineLeave && h.orders.left() {
		h.hears()
	}
	return e.Report, nil
}

func (h *Helper) hears() { h.toldOnce.Do(func() { close(h.told) }) }

// forget ends the bond. The bond goes first: without it the rest means nothing and the next join removes it.
func (h *Helper) forget() error {
	return errors.Join(h.files.remove(bondFile, placedFile, ordersFile, heardFile, removedFile), files(h.o.Wishes).remove(wishApps, wishAddresses, wishImage))
}
