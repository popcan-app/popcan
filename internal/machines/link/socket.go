package link

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"golang.zx2c4.com/wireguard/device"
)

const (
	backlog      = 512 << 10
	writeTimeout = 10 * time.Second
	header       = 2
	roomIn       = 200 * time.Millisecond
)

var errPacket = errors.New("link: not a packet")

// socket is one WebSocket that carries packets: each has its length in two bytes before it, and a message has any number
// of them. What does not fit into the backlog is lost, as on any line.
type socket struct {
	ws   *websocket.Conn
	from netip.Addr
	name string

	// known is set once WireGuard answered over it, which it does only for a key that is let in.
	known  atomic.Bool
	passed func()

	idle   atomic.Pointer[time.Timer]
	silent time.Duration

	mu      sync.Mutex
	pending []byte
	wake    chan struct{}
	// waits is for a helper, which has one peer. On the main machine a slow machine would hold up the others.
	waits bool
	// room is told when pending was taken. Whoever sends waits for it once and not again before it moves.
	room  chan struct{}
	stuck bool
}

func newSocket(ws *websocket.Conn, from netip.Addr, name string) *socket {
	ws.SetReadLimit(-1)
	return &socket{ws: ws, from: from, name: name, wake: make(chan struct{}, 1), room: make(chan struct{}, 1)}
}

func (s *socket) ClearSrc()           {}
func (s *socket) SrcToString() string { return "" }
func (s *socket) DstToString() string {
	if !s.from.IsValid() {
		return string(Web)
	}
	return string(Web) + " " + s.from.String()
}
func (s *socket) DstToBytes() []byte  { return []byte(s.name) }
func (s *socket) DstIP() netip.Addr   { return s.from }
func (s *socket) SrcIP() netip.Addr   { return netip.Addr{} }

func (s *socket) send(bufs [][]byte) error {
	if !s.known.Load() {
		if k := kind(bufs[0]); k == device.MessageResponseType || k == device.MessageTransportType {
			s.known.Store(true)
			if s.passed != nil {
				s.passed()
			}
		}
	}
	if !s.waits {
		s.alive()
	}
	size := 0
	for _, b := range bufs {
		size += header + len(b)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending)+size > backlog && s.waits && !s.stuck {
		s.wait()
	}
	for _, b := range bufs {
		if len(b) > largest || len(s.pending)+header+len(b) > backlog {
			break
		}
		s.pending = binary.BigEndian.AppendUint16(s.pending, uint16(len(b)))
		s.pending = append(s.pending, b...)
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

func (s *socket) alive() {
	if t := s.idle.Load(); t != nil {
		t.Reset(s.silent)
	}
}

// wait is called with mu and gives it back meanwhile.
func (s *socket) wait() {
	select {
	case <-s.room:
	default:
	}
	s.mu.Unlock()
	late := time.NewTimer(roomIn)
	defer late.Stop()
	select {
	case <-s.room:
		s.mu.Lock()
	case <-late.C:
		s.mu.Lock()
		s.stuck = true
	}
}

func (s *socket) write(ctx context.Context) error {
	var out []byte
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.wake:
		}
		s.mu.Lock()
		out, s.pending, s.stuck = s.pending, out[:0], false
		s.mu.Unlock()
		select {
		case s.room <- struct{}{}:
		default:
		}
		if len(out) == 0 {
			continue
		}
		limited, cancel := context.WithTimeout(ctx, writeTimeout)
		err := s.ws.Write(limited, websocket.MessageBinary, out)
		cancel()
		if err != nil {
			return err
		}
	}
}

// next is io.EOF where a message ends between two packets.
func next(in io.Reader) (*[largest]byte, int, error) {
	var n [header]byte
	if _, err := io.ReadFull(in, n[:]); err != nil {
		return nil, 0, err
	}
	size := int(binary.BigEndian.Uint16(n[:]))
	if size == 0 || size > largest {
		return nil, 0, errPacket
	}
	p := packets.Get().(*[largest]byte)
	if _, err := io.ReadFull(in, p[:size]); err != nil {
		packets.Put(p)
		return nil, 0, errPacket
	}
	return p, size, nil
}

// read hands on every packet until the socket ends or is silent. For a helper it is when nothing comes, for the main
// machine when it sends nothing: it sends to one socket of each machine that is let in, so no machine holds more.
func (s *socket) read(ctx context.Context, silent time.Duration, take func(packet *[largest]byte, size int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.silent = silent
	idle := time.AfterFunc(silent, cancel)
	s.idle.Store(idle)
	defer idle.Stop()
	in := bufio.NewReaderSize(nil, 64<<10)
	for {
		kind, r, err := s.ws.Reader(ctx)
		if err != nil {
			return err
		}
		if kind != websocket.MessageBinary {
			return errPacket
		}
		in.Reset(r)
		for {
			p, size, err := next(in)
			if errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return err
			}
			if s.waits {
				s.alive()
			}
			if err := take(p, size); err != nil {
				packets.Put(p)
				return err
			}
		}
	}
}

// run carries packets between the socket and w until one of them ends.
func (s *socket) run(ctx context.Context, w *ways, silent time.Duration, stranger func(packet []byte) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() { _ = s.ws.CloseNow() }()
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() {
		defer cancel()
		_ = s.write(ctx)
	})
	err := s.read(ctx, silent, func(p *[largest]byte, size int) error {
		if stranger != nil && !s.known.Load() {
			if err := stranger(p[:size]); err != nil {
				return err
			}
		}
		select {
		case w.web <- inbound{from: s, packet: p, size: size}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	cancel()
	return err
}
