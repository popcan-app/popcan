package sipua

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/srtp/v3"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	maxPacket   = 1500
	frameQueue  = 50
	maxPending  = 6 * voice.FrameSamples
	portTries   = 64
	dtmfVolume  = 10
	dtmfSteps   = 4
	dtmfEnds    = 3
	srtpReplay  = 64
	dtmfEventTS = 160
)

func listenRTP(m voice.Media, v6 bool) (*net.UDPConn, error) {
	network, ip := "udp4", netip.IPv4Unspecified()
	if v6 {
		network, ip = "udp6", netip.IPv6Unspecified()
	}
	if m.PortMin == 0 && m.PortMax == 0 {
		return net.ListenUDP(network, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 0)))
	}
	pairs := (m.PortMax - m.PortMin + 1) / 2
	if pairs < 1 {
		return nil, voice.ErrInvalid
	}
	base := m.PortMin + m.PortMin%2
	start := rand.IntN(pairs)
	for i := range min(pairs, portTries) {
		port := base + 2*((start+i)%pairs)
		if port > m.PortMax {
			continue
		}
		c, err := net.ListenUDP(network, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, uint16(port))))
		if err == nil {
			return c, nil
		}
	}
	return nil, voice.ErrFailed
}

func localPort(c *net.UDPConn) int {
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.Port
	}
	return 0
}

type stream struct {
	conn    *net.UDPConn
	log     *slog.Logger
	sess    session
	allowed []netip.Addr
	onDigit func(rune)
	frames  chan []byte

	mu      sync.Mutex
	remote  netip.AddrPort
	latched bool
	ssrc    uint32
	seq     uint16
	ts      uint32
	first   bool
	enc     *srtp.Context

	dec        *srtp.Context
	done       chan struct{}
	readerDone chan struct{}
	closeOnce  sync.Once
}

func newStream(conn *net.UDPConn, log *slog.Logger) *stream {
	return &stream{
		conn:       conn,
		log:        log,
		frames:     make(chan []byte, frameQueue),
		ssrc:       rand.Uint32(),
		seq:        uint16(rand.Uint32()),
		ts:         rand.Uint32(),
		first:      true,
		done:       make(chan struct{}),
		readerDone: make(chan struct{}),
	}
}

func (s *stream) start(sess session, allowed []netip.Addr, onDigit func(rune)) error {
	s.sess = sess
	s.onDigit = onDigit
	s.remote = sess.remote
	for _, a := range allowed {
		if a.IsValid() && !slices.Contains(s.allowed, a.Unmap()) {
			s.allowed = append(s.allowed, a.Unmap())
		}
	}
	if sess.remote.IsValid() && !slices.Contains(s.allowed, sess.remote.Addr()) {
		s.allowed = append(s.allowed, sess.remote.Addr())
	}
	if sess.sendKey != nil {
		enc, err := srtp.CreateContext(sess.sendKey[:16], sess.sendKey[16:], srtp.ProtectionProfileAes128CmHmacSha1_80)
		if err != nil {
			return voice.ErrInsecure
		}
		dec, err := srtp.CreateContext(sess.recvKey[:16], sess.recvKey[16:], srtp.ProtectionProfileAes128CmHmacSha1_80, srtp.SRTPReplayProtection(srtpReplay))
		if err != nil {
			return voice.ErrInsecure
		}
		s.enc, s.dec = enc, dec
	}
	go s.read()
	return nil
}

func (s *stream) close() {
	s.closeOnce.Do(func() {
		close(s.done)
		_ = s.conn.Close()
	})
}

func (s *stream) wait() {
	select {
	case <-s.readerDone:
	case <-time.After(time.Second):
	}
}

type rx struct {
	plain     []byte
	pending   []byte
	lastEvent uint32
	haveEvent bool
}

func (s *stream) read() {
	defer close(s.readerDone)
	defer func() {
		if recover() != nil {
			s.log.Warn("sipua: media reader recovered")
		}
	}()
	buf := make([]byte, maxPacket)
	r := &rx{pending: make([]byte, 0, maxPending)}
	for {
		n, src, err := s.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			select {
			case <-s.done:
				return
			default:
				continue
			}
		}
		if n >= len(buf) {
			continue
		}
		src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
		if s.admissible(src) && s.packet(r, buf[:n]) {
			s.latch(src)
		}
	}
}

func (s *stream) packet(r *rx, raw []byte) bool {
	if len(raw) < 12 {
		return false
	}
	if s.dec != nil {
		out, err := s.dec.DecryptRTP(r.plain[:0], raw, nil)
		if err != nil {
			return false
		}
		r.plain = out
		raw = out
	}
	var p rtp.Packet
	if p.Unmarshal(raw) != nil || p.Version != 2 {
		return false
	}
	switch {
	case p.PayloadType == s.sess.pt:
		if len(r.pending)+len(p.Payload) > maxPending {
			r.pending = r.pending[:0]
		}
		if len(p.Payload) > maxPending {
			return true
		}
		r.pending = append(r.pending, p.Payload...)
		for len(r.pending) >= voice.FrameSamples {
			s.deliver(slices.Clone(r.pending[:voice.FrameSamples]))
			rest := copy(r.pending, r.pending[voice.FrameSamples:])
			r.pending = r.pending[:rest]
		}
	case isTE(p.PayloadType, s.sess):
		if len(p.Payload) < 4 || p.Payload[0] > 15 {
			return true
		}
		if !r.haveEvent || p.Timestamp != r.lastEvent {
			r.haveEvent, r.lastEvent = true, p.Timestamp
			if s.onDigit != nil {
				s.onDigit(eventDigit(p.Payload[0]))
			}
		}
	}
	return true
}

func isTE(pt uint8, s session) bool {
	return (s.te >= 0 && int(pt) == s.te) || (s.localTE >= 0 && int(pt) == s.localTE)
}

func (s *stream) admissible(src netip.AddrPort) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.latched {
		return src == s.remote
	}
	return slices.Contains(s.allowed, src.Addr())
}

func (s *stream) latch(src netip.AddrPort) {
	s.mu.Lock()
	if !s.latched {
		s.latched, s.remote = true, src
	}
	s.mu.Unlock()
}

func (s *stream) deliver(f []byte) {
	select {
	case s.frames <- f:
		return
	default:
	}
	select {
	case <-s.frames:
	default:
	}
	select {
	case s.frames <- f:
	default:
	}
}

func (s *stream) writeFrame(f []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := rtp.Packet{Version: 2, Marker: s.first, PayloadType: s.sess.pt, SequenceNumber: s.seq, Timestamp: s.ts, SSRC: s.ssrc, Payload: f}
	s.seq++
	s.ts += voice.FrameSamples
	s.first = false
	s.sendLocked(&p)
}

func (s *stream) sendLocked(p *rtp.Packet) {
	if !s.remote.IsValid() {
		return
	}
	raw, err := p.Marshal()
	if err != nil {
		return
	}
	if s.enc != nil {
		if raw, err = s.enc.EncryptRTP(nil, raw, nil); err != nil {
			return
		}
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(voice.FrameDuration))
	_, _ = s.conn.WriteToUDPAddrPort(raw, s.remote)
}

func (s *stream) sendDigit(ctx context.Context, d rune) error {
	ev, ok := digitEvent(d)
	if !ok {
		return voice.ErrInvalid
	}
	s.mu.Lock()
	start := s.ts
	s.mu.Unlock()
	tick := time.NewTicker(voice.FrameDuration)
	defer tick.Stop()
	total := dtmfSteps + dtmfEnds
	for i := 1; i <= total; i++ {
		end := i > dtmfSteps
		dur := uint16(min(i, dtmfSteps+1) * dtmfEventTS)
		flags := byte(dtmfVolume)
		if end {
			flags |= 0x80
		}
		s.mu.Lock()
		p := rtp.Packet{
			Version: 2, Marker: i == 1, PayloadType: uint8(s.sess.te), SequenceNumber: s.seq, Timestamp: start, SSRC: s.ssrc,
			Payload: []byte{ev, flags, byte(dur >> 8), byte(dur)},
		}
		s.seq++
		s.sendLocked(&p)
		s.mu.Unlock()
		if end {
			continue
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return ctx.Err()
		case <-s.done:
			return voice.ErrClosed
		}
	}
	return nil
}

func digitEvent(d rune) (byte, bool) {
	switch {
	case d >= '0' && d <= '9':
		return byte(d - '0'), true
	case d == '*':
		return 10, true
	case d == '#':
		return 11, true
	case d >= 'A' && d <= 'D':
		return byte(12 + d - 'A'), true
	}
	return 0, false
}

func eventDigit(ev byte) rune {
	switch {
	case ev <= 9:
		return rune('0' + ev)
	case ev == 10:
		return '*'
	case ev == 11:
		return '#'
	default:
		return rune('A' + ev - 12)
	}
}
