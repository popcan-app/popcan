package link

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.zx2c4.com/wireguard/conn"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	maxResolved = 4
	// After this many tries without an answer the next ones wait longer, so that a slow line can answer at all.
	eager   = 3
	patient = 3
	// mostAsks is when the waits between two tries over UDP grow no more.
	mostAsks = 10
	// mostFormer is how many places of a main machine before this one are kept.
	mostFormer = 3
	// mostFound is how many panels around may have a turn.
	mostFound = 4
)

// pace is how long a helper waits. Everything runs on the real clock, as WireGuard does.
type pace struct {
	look, hello, quiet, knock, udp, web time.Duration
	// soon is when UDP is asked for the first time after the WebSocket answered, and better the longest between two tries.
	soon, better time.Duration
	// fit is how long a way may take to bring back a packet of the full size, small when UDP that did not is asked again.
	fit, small time.Duration
	// again is after how long a way that works is asked anew, stale when it no longer works without an answer.
	again, stale time.Duration
	// around is how long the main machine is silent before it is looked for elsewhere, and widest the longest between two looks.
	around, widest time.Duration
}

var usual = pace{
	look: 250 * time.Millisecond, hello: time.Second, quiet: 3 * time.Second, knock: 1500 * time.Millisecond,
	udp: 5 * time.Second, web: 10 * time.Second, soon: 10 * time.Second, better: 5 * time.Minute, fit: 4 * time.Second, small: time.Hour, again: measureEvery, stale: Away,
	around: 10 * time.Second, widest: 2 * time.Minute,
}

type HelperOptions struct {
	Key wire.PrivateKey
	// Address is this machine's in the tunnel: that of wire.Joined, or that of a wire.Code while it joins.
	Address netip.Addr
	Main    wire.Key
	// UDP and Panel are where the main machine is: hosts with a port, and the panel's address. One of them may be empty.
	UDP   []string
	Panel string

	// Last is where the main machine was reached last. It gets its turn when nothing answers at UDP and Panel, and Reached
	// is told when it changes.
	Last    wire.Addresses
	Reached func(wire.Addresses)
	// Former is where the main machine was before, the newest first. They share the turn of Last.
	Former []wire.Addresses
	// Around looks for other panels near the known ones when nobody answers there. What it finds gets a turn, and only the
	// main machine can answer: it needs its key.
	Around func(ctx context.Context, known []string) []string

	Bind    conn.Bind
	HTTP    *http.Client
	Resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	Log     *slog.Logger

	pace pace
}

// Helper is the end of any other machine. It is a wire.Net that reaches the main machine alone.
type Helper struct {
	o      HelperOptions
	line   *line
	card   *chosen
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	moved    chan struct{}
	resolved chan []conn.Endpoint
	dialled  chan *socket
	broken   chan *socket
	around   chan []string

	// These belong to run alone.
	connected                     bool
	knocked, turn, greeted, tried time.Time
	socket                        *socket
	dialling, asking              bool
	before                        time.Time
	tries, asks                   int
	id                            uint16
	measuring                     time.Time
	// at is the panel's address of the last try over the WebSocket. old says that last or one of former has its turn, and
	// turns which of them.
	at    string
	old   bool
	turns int
	// silent is since when the main machine is looked for, looked when that was done around it the last time, and looks how often.
	silent, looked time.Time
	looks          int
	looking        bool
	// trial says that the WebSocket waits until UDP has shown that it carries packets of the full size.
	trial bool

	mu     sync.Mutex
	udp    []string
	panel  string
	last   wire.Addresses
	former []wire.Addresses
	// found are the panels around it.
	found []wire.Addresses
	way   Way
	seen  heard
	heard time.Time
	// good is when the main machine was heard over a way that works. small says that UDP loses packets of the full size.
	good  time.Time
	small bool
	lost  bool
	ended bool
	// renewed is closed when the main machine is heard after a silence.
	renewed chan struct{}
}

var _ wire.Net = (*Helper)(nil)

// Connect starts to look for the main machine and does not stop before Close.
func Connect(o HelperOptions) (*Helper, error) {
	if o.Key.IsZero() || o.Main.IsZero() || !o.Address.Is4() || o.Address == wire.Main {
		return nil, ErrOptions
	}
	if o.Bind == nil {
		o.Bind = conn.NewDefaultBind()
	}
	if o.Resolve == nil {
		o.Resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.pace == (pace{}) {
		o.pace = usual
	}
	h := &Helper{
		o: o, card: newChosen(o.Bind), udp: o.UDP, panel: o.Panel, last: o.Last, former: o.Former, heard: time.Now(), good: time.Now(),
		moved: make(chan struct{}, 1), resolved: make(chan []conn.Endpoint), dialled: make(chan *socket), broken: make(chan *socket), around: make(chan []string), renewed: make(chan struct{}),
	}
	var err error
	if h.line, err = newLine(o.Key, o.Address, h.card, 0); err != nil {
		return nil, err
	}
	if err := h.line.dev.Up(); err != nil {
		h.line.dev.Close()
		return nil, errors.New("link: the tunnel does not start")
	}
	h.ctx, h.cancel = context.WithCancel(context.Background())
	h.wg.Go(h.run)
	return h, nil
}

// SetAddresses takes new addresses of the main machine. The way that works goes on until it is silent, and the address
// that answered last gets its turn after the new ones until one of them did.
func (h *Helper) SetAddresses(udp []string, panel string) {
	h.mu.Lock()
	h.last = Before(h.last, wire.Addresses{UDP: h.udp, Panel: h.panel})
	h.former = Remember(h.former, h.last)
	h.udp, h.panel = udp, panel
	h.mu.Unlock()
	select {
	case h.moved <- struct{}{}:
	default:
	}
}

// Before is what is kept of the addresses that are replaced: those that answered, else all.
func Before(last, was wire.Addresses) wire.Addresses {
	if len(last.UDP) == 0 {
		last.UDP = was.UDP
	}
	if last.Panel == "" {
		last.Panel = was.Panel
	}
	return last
}

// Remember puts the addresses that are replaced before the older ones. The machine that had them may be the main one again.
func Remember(former []wire.Addresses, was wire.Addresses) []wire.Addresses {
	if len(was.UDP) == 0 && was.Panel == "" {
		return former
	}
	all := []wire.Addresses{was}
	for _, a := range former {
		if len(all) < mostFormer && (a.Panel != was.Panel || !slices.Equal(a.UDP, was.UDP)) {
			all = append(all, a)
		}
	}
	return all
}

// where are the addresses whose turn it is.
func (h *Helper) where() (udp []string, panel string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.old {
		at := h.last
		if n := h.turns % (len(h.former) + len(h.found) + 1); n > len(h.former) {
			at = h.found[n-len(h.former)-1]
		} else if n > 0 {
			at = h.former[n-1]
		}
		return at.UDP, at.Panel
	}
	return h.udp, h.panel
}

// reached notes the address over which the main machine answers now.
func (h *Helper) reached() {
	udp := h.card.answers()
	h.mu.Lock()
	was := h.last
	if !h.old {
		// Another main machine may still answer at the rest of the old ones.
		h.last = wire.Addresses{}
	}
	switch h.way {
	case UDP:
		if udp != "" {
			h.last.UDP = []string{udp}
		}
	case Web:
		h.last.Panel = h.at
	}
	now := h.last
	h.mu.Unlock()
	if h.o.Reached != nil && (now.Panel != was.Panel || !slices.Equal(now.UDP, was.UDP)) {
		h.o.Reached(now)
	}
}

func (h *Helper) run() {
	tick := time.NewTicker(h.o.pace.look)
	defer tick.Stop()
	h.take(h.after(None))
	h.resolve()
	for {
		switch now := time.Now(); {
		case h.quiet(now):
			h.search(now)
		case (h.trial || h.way == UDP) && now.Sub(h.line.tun.Measured(wire.Main)) >= h.o.pace.stale:
			h.measure(now)
		default:
			h.stay(now)
		}
		select {
		case <-h.ctx.Done():
			h.hangUp(0)
			return
		case <-tick.C:
		case <-h.moved:
			h.old = false
			h.setSmall(false)
			h.resolve()
			if h.way == None {
				h.take(h.after(None))
			}
		case all := <-h.resolved:
			if h.card.setAddresses(all) {
				h.knocked = time.Time{}
			}
		case all := <-h.around:
			h.looking = false
			h.try(all)
		case s := <-h.dialled:
			h.dialling = false
			if s == nil {
				continue
			}
			h.socket = s
			if h.way != Web {
				h.hangUp(0)
				continue
			}
			h.knocked = time.Now()
			h.card.overWeb(s)
			h.renew()
		case s := <-h.broken:
			if s == h.socket {
				h.socket = nil
				if !h.trial {
					h.forget()
				}
			}
		}
	}
}

// after is the way whose turn comes after last. The last address that worked is tried when both ways to the new ones had
// their turn, so that a main machine that was replaced there does not win.
func (h *Helper) after(last Way) Way {
	if _, panel := h.where(); last == UDP && panel != "" {
		return Web
	}
	for range 2 {
		if last != None {
			h.mu.Lock()
			if h.old = !h.old; !h.old {
				h.turns++
			}
			h.mu.Unlock()
		}
		last = UDP
		if udp, panel := h.where(); len(udp) > 0 {
			return UDP
		} else if panel != "" {
			return Web
		}
	}
	return None
}

func (h *Helper) take(way Way) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.way = way
}

// quiet says that the main machine was silent for too long, or did not answer yet.
func (h *Helper) quiet(now time.Time) bool {
	got := h.line.peers()[h.o.Main]
	h.mu.Lock()
	defer h.mu.Unlock()
	if got.in > h.seen.in {
		h.heard = now
	}
	h.seen = got
	return h.lost || got.handshake.IsZero() || now.Sub(h.heard) >= h.o.pace.quiet
}

// forget makes the next look a search.
func (h *Helper) forget() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lost = true
	h.knocked = time.Time{}
}

// stay says hello, so that the other end hears this one and routers on the way keep the line open.
func (h *Helper) stay(now time.Time) {
	h.mu.Lock()
	h.good = h.heard
	h.mu.Unlock()
	h.measuring, h.silent, h.looks = time.Time{}, time.Time{}, 0
	if h.trial {
		h.trial = false
		h.take(UDP)
		h.reached()
		h.greet()
		h.hangUp(h.o.pace.quiet)
		h.o.Log.Info("the main machine is connected", "way", UDP)
	}
	if h.way == UDP {
		h.setSmall(false)
	}
	if !h.connected {
		h.connected, h.tried, h.turn, h.tries, h.asks = true, now, time.Time{}, 0, 0
		h.mu.Lock()
		close(h.renewed)
		h.renewed = make(chan struct{})
		h.mu.Unlock()
		h.reached()
		h.o.Log.Info("the main machine is connected", "way", h.way)
	}
	if now.Sub(h.greeted) >= h.o.pace.hello {
		h.greeted = now
		h.greet()
		if now.Sub(h.line.tun.Measured(wire.Main)) >= h.o.pace.again {
			h.line.tun.Measure(wire.Main, h.id)
		}
	}
	if h.way == Web {
		h.better(now)
	}
}

// measure waits for a packet of the full size to come back over UDP. A WebSocket carries every size, however late. A way on which none does is left like one without an answer.
func (h *Helper) measure(now time.Time) {
	if h.measuring.IsZero() {
		h.measuring = now
	}
	if now.Sub(h.measuring) < h.o.pace.fit {
		h.line.tun.Measure(wire.Main, h.id)
		return
	}
	h.measuring = time.Time{}
	h.setSmall(true)
	if h.trial {
		h.trial, h.tried = false, now
		if h.card.overWeb(h.socket); h.socket == nil {
			h.forget()
		}
		return
	}
	h.turn = now.Add(-h.o.pace.udp - h.o.pace.web)
	h.forget()
}

// ask begins to measure anew: what comes back later from a way before does not count.
func (h *Helper) ask() {
	h.id++
	h.line.tun.Measure(wire.Main, h.id)
}

func (h *Helper) setSmall(small bool) {
	h.mu.Lock()
	changed := h.small != small
	h.small = small
	h.mu.Unlock()
	if changed && small {
		h.o.Log.Warn("the line to the main machine loses large packets", "way", UDP)
	}
}

func (h *Helper) greet() {
	if p := h.line.peer(h.o.Main); p != nil {
		p.SendKeepalive()
	}
}

// search knocks again and again. A way that has not answered in its time leaves the turn to the other one.
func (h *Helper) search(now time.Time) {
	if h.connected {
		h.connected, h.asking, h.knocked = false, false, time.Time{}
		h.card.ask(false)
		h.o.Log.Info("the main machine is silent", "way", h.way)
	}
	if h.turn.IsZero() {
		h.turn = now
	}
	h.lookAround(now)
	limit := h.o.pace.udp
	if h.way == Web {
		limit = h.o.pace.web
	}
	if now.Sub(h.turn) >= limit {
		h.turn, h.knocked = now, time.Time{}
		h.take(h.after(h.way))
		h.resolve()
	}
	wait := h.o.pace.knock
	if h.tries >= eager {
		wait *= patient
	}
	if now.Sub(h.knocked) < wait {
		return
	}
	switch h.way {
	case UDP:
		h.knocked = now
		h.hangUp(0)
		h.card.overUDP()
		h.renew()
	case Web:
		if !h.dialling {
			h.knocked = now
			h.hangUp(0)
			h.dial()
		}
	}
}

// lookAround is for a main machine that got another address from the router while this one was off or alone.
func (h *Helper) lookAround(now time.Time) {
	if h.silent.IsZero() {
		h.silent, h.looked = now, now
	}
	if h.o.Around == nil || h.looking || now.Sub(h.looked) < min(h.o.pace.around<<h.looks, h.o.pace.widest) {
		return
	}
	h.looking, h.looked, h.looks = true, now, min(h.looks+1, mostAsks)
	h.mu.Lock()
	known := []string{}
	for _, a := range append([]wire.Addresses{{Panel: h.panel}, h.last}, h.former...) {
		if a.Panel != "" && !slices.Contains(known, a.Panel) {
			known = append(known, a.Panel)
		}
	}
	h.mu.Unlock()
	h.wg.Go(func() {
		all := h.o.Around(h.ctx, known)
		select {
		case h.around <- all:
		case <-h.ctx.Done():
		}
	})
}

// try gives the first of the panels that were found its turn at once, and the others theirs after it. The same ones again
// change nothing, else a stranger would have every turn.
func (h *Helper) try(all []string) {
	all = all[:min(len(all), mostFound)]
	h.mu.Lock()
	same := slices.EqualFunc(h.found, all, func(a wire.Addresses, at string) bool { return a.Panel == at })
	h.found = nil
	for _, a := range all {
		h.found = append(h.found, wire.Addresses{Panel: a})
	}
	h.mu.Unlock()
	if same || h.connected || h.silent.IsZero() {
		return
	}
	h.old, h.turns = true, len(h.former)+1
	h.turn, h.knocked = time.Now(), time.Time{}
	h.take(Web)
}

// renew begins with a new handshake at once. WireGuard by itself waits 15 seconds and more when the other end lost its
// keys, and 5 between two tries. Connections in the tunnel do not notice.
func (h *Helper) renew() {
	key := h.o.Main.Hex()
	_ = h.line.dev.IpcSet(fmt.Sprintf("public_key=%s\nremove=true\npublic_key=%s\nendpoint=main\nreplace_allowed_ips=true\nallowed_ip=%s/32\n", key, key, wire.Main))
	h.mu.Lock()
	h.seen, h.lost = heard{}, false
	h.mu.Unlock()
	h.tries++
	h.trial, h.measuring = false, time.Time{}
	h.shake()
	h.ask()
}

func (h *Helper) shake() {
	if p := h.line.peer(h.o.Main); p != nil {
		_ = p.SendHandshakeInitiation(false)
	}
}

// better asks over UDP from time to time while the WebSocket carries everything else.
func (h *Helper) better(now time.Time) {
	udp, _ := h.where()
	h.mu.Lock()
	last, possible, wait := h.seen.handshake, len(udp) > 0, min(h.o.pace.soon<<h.asks, h.o.pace.better)
	if h.small {
		wait = h.o.pace.small
	}
	h.mu.Unlock()
	switch asked, answered := h.card.answer(); {
	case !possible || !h.asking && now.Sub(h.tried) < wait:
	case !h.asking:
		h.asking, h.tried, h.before = true, now, last
		h.resolve()
		h.card.ask(true)
		h.shake()
	case answered && last.After(h.before):
		h.asking, h.trial = false, true
		h.card.overUDP()
		h.ask()
	case now.Sub(h.tried) >= h.o.pace.udp:
		h.asking, h.asks = false, min(h.asks+1, mostAsks)
		h.card.ask(false)
	case asked == 0:
		h.shake()
	}
}

func (h *Helper) resolve() {
	udp, _ := h.where()
	h.wg.Go(func() {
		ctx, cancel := context.WithTimeout(h.ctx, h.o.pace.udp)
		defer cancel()
		var all []conn.Endpoint
		for _, at := range udp {
			host, port, err := net.SplitHostPort(at)
			if err != nil {
				continue
			}
			addrs := []netip.Addr{}
			if a, err := netip.ParseAddr(host); err == nil {
				addrs = append(addrs, a)
			} else if found, err := h.o.Resolve(ctx, host); err == nil {
				addrs = found[:min(len(found), maxResolved)]
			}
			for _, a := range addrs {
				if e, err := h.card.ways.ParseEndpoint(net.JoinHostPort(a.Unmap().String(), port)); err == nil {
					all = append(all, e)
				}
			}
		}
		if len(all) == 0 {
			return
		}
		select {
		case h.resolved <- all:
		case <-h.ctx.Done():
		}
	})
}

func (h *Helper) dial() {
	_, panel := h.where()
	if panel == "" {
		return
	}
	h.at, h.dialling = panel, true
	h.wg.Go(func() {
		ctx, cancel := context.WithTimeout(h.ctx, h.o.pace.web)
		defer cancel()
		var s *socket
		ws, res, err := websocket.Dial(ctx, strings.TrimSuffix(panel, "/")+wire.LinkPath, &websocket.DialOptions{HTTPClient: h.o.HTTP})
		if res != nil && res.Body != nil {
			_ = res.Body.Close()
		}
		if err == nil {
			s = newSocket(ws, netip.Addr{}, "")
			s.waits = true
		}
		select {
		case h.dialled <- s:
		case <-h.ctx.Done():
			if s != nil {
				_ = ws.CloseNow()
			}
			return
		}
		if s == nil {
			return
		}
		_ = s.run(h.ctx, h.card.ways, silent, nil)
		select {
		case h.broken <- s:
		case <-h.ctx.Done():
		}
	})
}

// hangUp ends the WebSocket after a while, in which the other end may still use it.
func (h *Helper) hangUp(after time.Duration) {
	if s := h.socket; s != nil {
		h.socket = nil
		time.AfterFunc(after, func() { _ = s.ws.CloseNow() })
	}
}

// Dial is ErrAway when the main machine was silent for Away, and ErrRefused when nobody listens there.
func (h *Helper) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	h.mu.Lock()
	away := h.ended || time.Since(h.good) >= Away
	h.mu.Unlock()
	if away || to.Addr() != wire.Main {
		return nil, wire.ErrAway
	}
	return h.line.dial(ctx, to, func() <-chan struct{} {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.renewed
	})
}

// Listen is reached by the main machine alone.
func (h *Helper) Listen(at netip.AddrPort) (net.Listener, error) { return h.line.tun.Listen(at) }

// State is that of the line to the main machine. Machine is empty.
func (h *Helper) State() State {
	h.mu.Lock()
	defer h.mu.Unlock()
	return State{Heard: h.good, Way: h.way, In: h.seen.in, Out: h.seen.out, Small: h.small}
}

// Close ends the tunnel with every connection and listener in it.
func (h *Helper) Close() error {
	h.mu.Lock()
	if h.ended {
		h.mu.Unlock()
		return nil
	}
	h.ended = true
	h.mu.Unlock()
	h.cancel()
	h.wg.Wait()
	h.line.dev.Close()
	return nil
}
