package softphone

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	DefaultConnectTimeout = 20 * time.Second
	DefaultMaxLegs        = 4
	frameQueue            = 25
	maxPayload            = 1200
	pendingCap            = voice.FrameSamples
	maxReadFailures       = 1000
	iceDisconnected       = 3 * time.Second
	iceFailed             = 5 * time.Second
	iceKeepAlive          = time.Second
)

type Options struct {
	Media          voice.Media
	Log            *slog.Logger
	Interfaces     func(name string) bool
	IPs            func(addr netip.Addr) bool
	ConnectTimeout time.Duration
	MaxLegs        int
}

type Softphone struct {
	api     *webrtc.API
	err     error
	log     *slog.Logger
	timeout time.Duration
	slots   chan struct{}
}

func New(o Options) *Softphone {
	s := &Softphone{log: o.Log, timeout: o.ConnectTimeout}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.timeout <= 0 {
		s.timeout = DefaultConnectTimeout
	}
	n := o.MaxLegs
	if n <= 0 {
		n = DefaultMaxLegs
	}
	s.slots = make(chan struct{}, n)

	m := &webrtc.MediaEngine{}
	for _, c := range []webrtc.RTPCodecParameters{
		{RTPCodecCapability: capability(voice.PCMU), PayloadType: 0},
		{RTPCodecCapability: capability(voice.PCMA), PayloadType: 8},
		{RTPCodecCapability: telephoneEvent(), PayloadType: 101},
	} {
		if err := m.RegisterCodec(c, webrtc.RTPCodecTypeAudio); err != nil {
			s.err = voice.ErrFailed
		}
	}

	se := webrtc.SettingEngine{}
	se.SetICETimeouts(iceDisconnected, iceFailed, iceKeepAlive)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6})
	if o.Media.PortMin != 0 || o.Media.PortMax != 0 {
		if o.Media.PortMin < 1 || o.Media.PortMax > 65535 || o.Media.PortMin > o.Media.PortMax {
			s.err = voice.ErrInvalid
		} else if err := se.SetEphemeralUDPPortRange(uint16(o.Media.PortMin), uint16(o.Media.PortMax)); err != nil {
			s.err = voice.ErrInvalid
		}
	}
	if o.Media.PublicIP.IsValid() {
		if err := se.SetICEAddressRewriteRules(webrtc.ICEAddressRewriteRule{
			External:        []string{o.Media.PublicIP.Unmap().String()},
			AsCandidateType: webrtc.ICECandidateTypeHost,
		}); err != nil {
			s.err = voice.ErrInvalid
		}
	}
	if o.Interfaces != nil {
		se.SetInterfaceFilter(o.Interfaces)
	}
	if o.IPs != nil {
		filter := o.IPs
		se.SetIPFilter(func(ip net.IP) bool {
			a, ok := netip.AddrFromSlice(ip)
			return ok && filter(a.Unmap())
		})
		se.SetIncludeLoopbackCandidate(true)
	}
	s.api = webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithSettingEngine(se))
	return s
}

func capability(c voice.Codec) webrtc.RTPCodecCapability {
	mime := webrtc.MimeTypePCMU
	if c == voice.PCMA {
		mime = webrtc.MimeTypePCMA
	}
	return webrtc.RTPCodecCapability{MimeType: mime, ClockRate: voice.SampleRate, Channels: 1}
}

func telephoneEvent() webrtc.RTPCodecCapability {
	return webrtc.RTPCodecCapability{MimeType: "audio/telephone-event", ClockRate: voice.SampleRate, Channels: 1, SDPFmtpLine: "0-15"}
}

func (s *Softphone) Accept(ctx context.Context, offerSDP string, prefer voice.Codec) (answer string, leg voice.PanelLeg, err error) {
	if s.err != nil {
		return "", nil, s.err
	}
	codec, err := inspectOffer(offerSDP, prefer)
	if err != nil {
		return "", nil, err
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return "", nil, voice.ErrTooMany
	}
	l := &softLeg{
		id:      newID(),
		codec:   codec,
		log:     s.log,
		frames:  make(chan []byte, frameQueue),
		dtmf:    make(chan rune, 16),
		done:    make(chan struct{}),
		ready:   make(chan struct{}),
		release: func() { <-s.slots },
	}
	defer func() {
		if r := recover(); r != nil {
			err = voice.ErrInvalid
		}
		if err != nil {
			l.end("setup")
			answer, leg = "", nil
		}
	}()
	answer, err = l.setup(ctx, s.api, offerSDP)
	if err != nil {
		return "", nil, err
	}
	timer := time.AfterFunc(s.timeout, func() {
		if !l.isConnected() {
			l.end("timeout")
		}
	})
	l.mu.Lock()
	l.connectTimer = timer
	l.mu.Unlock()
	s.log.Info("softphone leg accepted", "leg", l.id, "codec", string(codec))
	return answer, l, nil
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type softLeg struct {
	id      string
	codec   voice.Codec
	log     *slog.Logger
	pc      *webrtc.PeerConnection
	track   *webrtc.TrackLocalStaticRTP
	frames  chan []byte
	dtmf    chan rune
	done    chan struct{}
	ready   chan struct{}
	release func()

	connectTimer *time.Timer

	mu        sync.Mutex
	ended     bool
	connected bool
	readers   sync.WaitGroup
	endOnce   sync.Once

	seq     uint16
	ts      uint32
	ssrc    uint32
	started bool
}

func (l *softLeg) setup(ctx context.Context, api *webrtc.API, offer string) (string, error) {
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return "", voice.ErrFailed
	}
	l.mu.Lock()
	l.pc = pc
	l.mu.Unlock()
	pc.OnConnectionStateChange(l.onState)
	pc.OnDataChannel(func(dc *webrtc.DataChannel) { _ = dc.Close() })
	pc.OnTrack(l.onTrack)

	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		return "", voice.ErrInvalid
	}
	track, err := webrtc.NewTrackLocalStaticRTP(capability(l.codec), "audio", "popcan")
	if err != nil {
		return "", voice.ErrFailed
	}
	l.track = track
	sender, err := pc.AddTrack(track)
	if err != nil {
		return "", voice.ErrCodec
	}
	var audio *webrtc.RTPTransceiver
	for _, t := range pc.GetTransceivers() {
		if t.Sender() == sender {
			audio = t
			continue
		}
		if t.Kind() != webrtc.RTPCodecTypeAudio {
			_ = t.Stop()
		}
	}
	if audio == nil || audio.Mid() == "" {
		return "", voice.ErrCodec
	}
	if err := audio.SetCodecPreferences([]webrtc.RTPCodecParameters{
		{RTPCodecCapability: capability(l.codec)},
		{RTPCodecCapability: telephoneEvent()},
	}); err != nil {
		return "", voice.ErrCodec
	}
	go func() {
		buf := make([]byte, 1500)
		for {
			if _, _, err := sender.Read(buf); err != nil {
				return
			}
		}
	}()

	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", voice.ErrCodec
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(ans); err != nil {
		return "", voice.ErrFailed
	}
	select {
	case <-gathered:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	local := pc.LocalDescription()
	if local == nil {
		return "", voice.ErrFailed
	}
	if !strings.Contains(local.SDP, "m=audio") {
		return "", voice.ErrCodec
	}
	return local.SDP, nil
}

func (l *softLeg) onState(st webrtc.PeerConnectionState) {
	switch st {
	case webrtc.PeerConnectionStateConnected:
		l.mu.Lock()
		if !l.connected {
			l.connected = true
			close(l.ready)
		}
		l.mu.Unlock()
		l.log.Info("softphone leg connected", "leg", l.id)
	case webrtc.PeerConnectionStateFailed:
		l.end("failed")
	case webrtc.PeerConnectionStateClosed:
		l.end("closed")
	default:
	}
}

func (l *softLeg) isConnected() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.connected
}

func (l *softLeg) onTrack(t *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
	if t.Kind() != webrtc.RTPCodecTypeAudio {
		return
	}
	l.mu.Lock()
	if l.ended {
		l.mu.Unlock()
		return
	}
	l.readers.Add(1)
	l.mu.Unlock()
	go l.readLoop(t)
}

func (l *softLeg) readLoop(t *webrtc.TrackRemote) {
	defer l.readers.Done()
	defer func() {
		if r := recover(); r != nil {
			l.log.Warn("softphone reader recovered", "leg", l.id)
			go l.end("reader")
		}
	}()
	audioMime := capability(l.codec).MimeType
	pending := make([]byte, 0, pendingCap+maxPayload)
	var dedupe dtmfDedupe
	failures := 0
	for {
		p, _, err := t.ReadRTP()
		if err != nil {
			failures++
			if isClosed(err) || failures > maxReadFailures {
				return
			}
			continue
		}
		failures = 0
		mime := t.Codec().MimeType
		switch {
		case strings.EqualFold(mime, "audio/telephone-event"):
			if d, ok := parseDTMF(p.Payload); ok && dedupe.fresh(p.Timestamp, d) {
				select {
				case l.dtmf <- d:
				default:
				}
			}
		case strings.EqualFold(mime, audioMime):
			if len(p.Payload) == 0 || len(p.Payload) > maxPayload {
				continue
			}
			pending = append(pending, p.Payload...)
			off := 0
			for len(pending)-off >= voice.FrameSamples {
				frame := make([]byte, voice.FrameSamples)
				copy(frame, pending[off:])
				off += voice.FrameSamples
				select {
				case l.frames <- frame:
				default:
				}
			}
			pending = append(pending[:0], pending[off:]...)
		}
	}
}

func isClosed(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed)
}

func (l *softLeg) end(reason string) {
	l.endOnce.Do(func() {
		l.mu.Lock()
		l.ended = true
		pc, timer := l.pc, l.connectTimer
		l.mu.Unlock()
		if timer != nil {
			timer.Stop()
		}
		close(l.done)
		if pc != nil {
			_ = pc.Close()
		}
		l.readers.Wait()
		close(l.dtmf)
		l.release()
		l.log.Info("softphone leg ended", "leg", l.id, "reason", reason)
	})
}

func (l *softLeg) ID() string { return l.id }

func (l *softLeg) Codec() voice.Codec { return l.codec }

func (l *softLeg) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case <-l.done:
		return nil, voice.ErrClosed
	default:
	}
	select {
	case f := <-l.frames:
		return f, nil
	case <-l.done:
		return nil, voice.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *softLeg) WriteFrame(frame []byte) error {
	if len(frame) != voice.FrameSamples {
		return voice.ErrInvalid
	}
	select {
	case <-l.done:
		return voice.ErrClosed
	default:
	}
	if !l.started {
		var b [8]byte
		_, _ = rand.Read(b[:])
		l.seq = uint16(b[0])<<8 | uint16(b[1])
		l.ts = uint32(b[2])<<24 | uint32(b[3])<<16 | uint32(b[4])<<8 | uint32(b[5])
	}
	p := &rtp.Packet{
		Version:        2,
		Marker:         !l.started,
		SequenceNumber: l.seq,
		Timestamp:      l.ts,
		SSRC:           l.ssrc,
		Payload:        frame,
	}
	l.started = true
	l.seq++
	l.ts += voice.FrameSamples
	_ = l.track.WriteRTP(p)
	return nil
}

func (l *softLeg) DTMF() <-chan rune { return l.dtmf }

func (l *softLeg) SendDTMF(_ context.Context, digit rune) error {
	if !voice.ValidDigit(digit) {
		return voice.ErrInvalid
	}
	select {
	case <-l.done:
		return voice.ErrClosed
	default:
	}
	return nil
}

func (l *softLeg) Hangup(_ context.Context) error {
	l.end("hangup")
	return nil
}

func (l *softLeg) Done() <-chan struct{} { return l.done }

func (l *softLeg) Ready() <-chan struct{} { return l.ready }
