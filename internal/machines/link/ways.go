package link

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
)

const (
	waiting = 1024
	largest = 2048
	// remembered is how many handshakes that came over UDP are known by their sender's number.
	remembered = 64
)

var errNoWay = errors.New("link: no way to the other machine")

// ways is the network card of WireGuard: UDP and any number of WebSockets, where each packet keeps its sender.
type ways struct {
	udp conn.Bind
	web chan inbound
	// heard gets every packet of a handshake that came over UDP.
	heard func(kind byte, from conn.Endpoint)

	mu     sync.Mutex
	done   chan struct{}
	udpErr error

	askMu sync.Mutex
	asks  [remembered]ask
	next  int
}

type ask struct {
	number uint32
	from   conn.Endpoint
}

type inbound struct {
	from   *socket
	packet *[largest]byte
	size   int
}

var packets = sync.Pool{New: func() any { return new([largest]byte) }}

func newWays(udp conn.Bind) *ways { return &ways{udp: udp, web: make(chan inbound, waiting)} }

func (w *ways) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done != nil {
		return nil, 0, conn.ErrBindAlreadyOpen
	}
	done := make(chan struct{})
	w.done, w.udpErr = done, nil
	fns := []conn.ReceiveFunc{w.fromWeb(done)}
	if w.udp == nil {
		return fns, port, nil
	}
	udp, at, err := w.udp.Open(port)
	if err != nil {
		w.udpErr = err
		return fns, port, nil
	}
	for _, f := range udp {
		fns = append(fns, w.fromUDP(f))
	}
	return fns, at, nil
}

func (w *ways) fromUDP(f conn.ReceiveFunc) conn.ReceiveFunc {
	return func(bufs [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		n, err := f(bufs, sizes, eps)
		for i := range n {
			packet := bufs[i][:sizes[i]]
			k := kind(packet)
			if k == device.MessageInitiationType {
				w.askedBy(packet, eps[i])
			}
			if w.heard != nil && k != 0 && k != device.MessageTransportType {
				w.heard(k, eps[i])
			}
		}
		return n, err
	}
}

func (w *ways) askedBy(packet []byte, from conn.Endpoint) {
	if len(packet) != device.MessageInitiationSize {
		return
	}
	w.askMu.Lock()
	defer w.askMu.Unlock()
	w.asks[w.next] = ask{number: binary.LittleEndian.Uint32(packet[4:]), from: from}
	w.next = (w.next + 1) % remembered
}

// asker is where the handshake came from that this packet answers. WireGuard sends to the way it heard last, which other
// packets over the WebSocket may have changed since.
func (w *ways) asker(packet []byte) conn.Endpoint {
	if kind(packet) != device.MessageResponseType || len(packet) != device.MessageResponseSize {
		return nil
	}
	number := binary.LittleEndian.Uint32(packet[8:])
	w.askMu.Lock()
	defer w.askMu.Unlock()
	for _, a := range w.asks {
		if a.from != nil && a.number == number {
			return a.from
		}
	}
	return nil
}

func (w *ways) fromWeb(done chan struct{}) conn.ReceiveFunc {
	return func(bufs [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		select {
		case <-done:
			return 0, net.ErrClosed
		case p := <-w.web:
			for n := 0; ; {
				sizes[n], eps[n] = copy(bufs[n], p.packet[:p.size]), p.from
				packets.Put(p.packet)
				if n++; n == len(bufs) {
					return n, nil
				}
				select {
				case p = <-w.web:
				default:
					return n, nil
				}
			}
		}
	}
}

func (w *ways) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done == nil {
		return nil
	}
	close(w.done)
	w.done = nil
	if w.udp == nil {
		return nil
	}
	return w.udp.Close()
}

func (w *ways) Send(bufs [][]byte, to conn.Endpoint) error {
	if len(bufs) == 1 {
		if from := w.asker(bufs[0]); from != nil {
			to = from
		}
	}
	if s, ok := to.(*socket); ok {
		return s.send(bufs)
	}
	if w.udp == nil {
		return errNoWay
	}
	return w.udp.Send(bufs, to)
}

func (w *ways) ParseEndpoint(s string) (conn.Endpoint, error) {
	if w.udp == nil {
		return nil, errNoWay
	}
	return w.udp.ParseEndpoint(s)
}

func (w *ways) BatchSize() int {
	if w.udp == nil {
		return 1
	}
	return w.udp.BatchSize()
}

func (w *ways) SetMark(uint32) error { return nil }

func (w *ways) closedUDP() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.udpErr
}

func kind(packet []byte) byte {
	if len(packet) < 4 {
		return 0
	}
	return packet[0]
}

// chosen is the card of a helper. It has one place to send to, whatever WireGuard asks for, so that a change of the way
// changes nothing inside the tunnel.
type chosen struct {
	*ways

	mu sync.Mutex
	// all are the addresses of the main machine, at the one that answered.
	all []conn.Endpoint
	at  conn.Endpoint
	// good is at once it answered.
	good conn.Endpoint
	// web is the way when it is not nil. asking sends handshakes over UDP nevertheless.
	web      *socket
	asking   bool
	asked    int
	answered bool
}

type mainEnd struct{}

func (mainEnd) ClearSrc()           {}
func (mainEnd) SrcToString() string { return "" }
func (mainEnd) DstToString() string { return "main" }
func (mainEnd) DstToBytes() []byte  { return nil }
func (mainEnd) DstIP() netip.Addr   { return netip.Addr{} }
func (mainEnd) SrcIP() netip.Addr   { return netip.Addr{} }

func newChosen(udp conn.Bind) *chosen {
	c := &chosen{ways: newWays(udp)}
	c.heard = c.listen
	return c
}

func (c *chosen) ParseEndpoint(string) (conn.Endpoint, error) { return mainEnd{}, nil }

func (c *chosen) listen(kind byte, from conn.Endpoint) {
	if kind != device.MessageResponseType {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.all {
		if e.DstToString() == from.DstToString() {
			c.at, c.good, c.answered = e, e, true
			return
		}
	}
}

func (c *chosen) Send(bufs [][]byte, _ conn.Endpoint) error {
	c.mu.Lock()
	web, at, everywhere := c.web, c.at, []conn.Endpoint(nil)
	if len(bufs) == 1 && kind(bufs[0]) == device.MessageInitiationType && (web == nil || c.asking) {
		web, everywhere = nil, c.all
		c.asked++
	}
	c.mu.Unlock()
	switch {
	case web != nil:
		return web.send(bufs)
	case len(everywhere) > 0:
		var err error
		for _, e := range everywhere {
			err = errors.Join(err, c.udp.Send(bufs, e))
		}
		return err
	case at != nil:
		return c.udp.Send(bufs, at)
	}
	return errNoWay
}

// setAddresses says whether these are the first.
func (c *chosen) setAddresses(all []conn.Endpoint) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	first := len(c.all) == 0
	c.all = all
	if c.at == nil && len(all) > 0 {
		c.at = all[0]
	}
	return first
}

func (c *chosen) overUDP() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.web, c.asking = nil, false
}

func (c *chosen) overWeb(s *socket) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.web, c.asking = s, false
}

func (c *chosen) ask(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asking, c.asked, c.answered = on && len(c.all) > 0, 0, false
}

// answers is the address that answered a handshake last, empty before one did.
func (c *chosen) answers() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.good == nil {
		return ""
	}
	return c.good.DstToString()
}

func (c *chosen) answer() (asked int, answered bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.asked, c.answered
}
