//go:build load

package devicesapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/nack"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	lineFPS    = 30
	lineFrames = 20 * lineFPS
	lineWarmup = 2 * lineFPS
	lineQueue  = 200 * time.Millisecond
)

type line struct {
	oneWay time.Duration
	loss   float64
	burst  int
	bits   int
}

type lineEnd struct {
	stack *stack.Stack
	ep    *channel.Endpoint
	addr  net.IP
}

func newEnd(t *testing.T, last byte) *lineEnd {
	t.Helper()
	e := &lineEnd{ep: channel.New(4096, 1500, ""), addr: net.IPv4(192, 0, 2, last)}
	e.stack = stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	sack := tcpip.TCPSACKEnabled(true)
	snd := tcpip.TCPSendBufferSizeRangeOption{Min: 4 << 10, Default: 16 << 10, Max: 4 << 20}
	rcv := tcpip.TCPReceiveBufferSizeRangeOption{Min: 4 << 10, Default: 128 << 10, Max: 6 << 20}
	cubic := tcpip.CongestionControlOption("cubic")
	for _, o := range []tcpip.SettableTransportProtocolOption{&sack, &snd, &rcv, &cubic} {
		if err := e.stack.SetTransportProtocolOption(tcp.ProtocolNumber, o); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.stack.CreateNIC(1, e.ep); err != nil {
		t.Fatal(err)
	}
	a := tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: tcpip.AddrFrom4Slice(e.addr.To4()).WithPrefix()}
	if err := e.stack.AddProtocolAddress(1, a, stack.AddressProperties{}); err != nil {
		t.Fatal(err)
	}
	e.stack.AddRoute(tcpip.Route{Destination: header.IPv4EmptySubnet, NIC: 1})
	t.Cleanup(e.stack.Destroy)
	return e
}

func (e *lineEnd) at(port uint16) tcpip.FullAddress {
	return tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4Slice(e.addr.To4()), Port: port}
}

type wirePacket struct {
	at time.Time
	b  []byte
}

func (l line) carry(ctx context.Context, from, to *lineEnd, seed uint64) {
	rnd := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // a repeatable line
	way := make(chan wirePacket, 8192)
	go func() {
		defer close(way)
		var free time.Time
		drop := 0
		for {
			p := from.ep.ReadContext(ctx)
			if p == nil {
				return
			}
			v := p.ToView()
			b := bytes.Clone(v.AsSlice())
			v.Release()
			p.DecRef()
			now := time.Now()
			if free.Before(now) {
				free = now
			}
			if free.Sub(now) > lineQueue {
				continue
			}
			free = free.Add(time.Duration(len(b)*8) * time.Second / time.Duration(l.bits))
			if drop == 0 && rnd.Float64() < l.loss/float64(l.burst) {
				drop = l.burst
			}
			if drop > 0 {
				drop--
				continue
			}
			way <- wirePacket{at: free.Add(l.oneWay), b: b}
		}
	}()
	for p := range way {
		time.Sleep(time.Until(p.at))
		k := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(p.b)})
		to.ep.InjectInbound(header.IPv4ProtocolNumber, k)
		k.DecRef()
	}
}

func (l line) connect(ctx context.Context, a, b *lineEnd) {
	go l.carry(ctx, a, b, 11)
	go l.carry(ctx, b, a, 12)
}

type movie struct {
	rate   atomic.Int64
	least  atomic.Int64
	framed bool
	sent   [lineFrames]atomic.Int64
	got    [lineFrames]atomic.Int64
	asked  atomic.Int64
	origin time.Time
}

func (m *movie) stamp(at *[lineFrames]atomic.Int64, i int) {
	if i >= 0 && i < lineFrames {
		at[i].CompareAndSwap(0, int64(time.Since(m.origin)))
	}
}

func (m *movie) unit(key bool, i int) []byte {
	size := int(m.rate.Load()) / 8 / lineFPS
	first := []byte{0x41, 0x9a}
	if key {
		size, first = 4*size, []byte{0x65, 0x88}
	}
	b := bytes.Repeat([]byte{0x55}, size)
	copy(b, first)
	for k := range 4 {
		b[2+k] = 0x80 | byte(i>>(7*k))&0x7f
	}
	if key {
		return nals(vSPS, vPPS, b)
	}
	return nals(b)
}

func frameNumber(b []byte) int {
	i := 0
	for k := range 4 {
		i |= int(b[k]&0x7f) << (7 * k)
	}
	return i
}

func (m *movie) play(ctx context.Context, c net.Conn, requests <-chan string) {
	if m.framed {
		_, _ = c.Write([]byte(framedVideo))
	} else {
		_, _ = c.Write([]byte(videoHeader))
	}
	key := true
	t := time.NewTicker(time.Second / lineFPS)
	defer t.Stop()
	for i := range lineFrames {
		select {
		case r := <-requests:
			if r == "{\"keyframe\":true}\n" {
				key = true
				m.asked.Add(1)
			}
			m.follow(r)
		default:
		}
		m.stamp(&m.sent, i)
		u := m.unit(key, i)
		if m.framed {
			u = videoPiece(u)
		}
		_, _ = c.Write(u)
		key = false
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
	}
	<-ctx.Done()
}

func (m *movie) follow(request string) {
	var r struct {
		BitRate int64 `json:"bitRate"`
	}
	if json.Unmarshal([]byte(request), &r) == nil && r.BitRate > 0 {
		m.rate.Store(r.BitRate)
		if l := m.least.Load(); l == 0 || r.BitRate < l {
			m.least.Store(r.BitRate)
		}
	}
}

func (m *movie) report() string {
	var ms []float64
	skipped, late, still, last := 0, 0, 0.0, 0.0
	for i := lineWarmup; i < lineFrames; i++ {
		got := m.got[i].Load()
		if got == 0 {
			skipped++
			continue
		}
		d := float64(got-m.sent[i].Load()) / 1e6
		ms = append(ms, d)
		if d > 150 {
			late++
		}
		if at := float64(got) / 1e6; last != 0 {
			still = max(still, at-last)
		}
		last = float64(got) / 1e6
	}
	if len(ms) == 0 {
		return "no frames"
	}
	slices.Sort(ms)
	p := func(q float64) float64 { return ms[int(q*float64(len(ms)-1))] }
	return fmt.Sprintf("p50 %4.0f  p95 %4.0f  p99 %4.0f  max %5.0f ms  over150ms %4.1f%%  skipped %3d  longest still %4.0f ms", p(.5), p(.95), p(.99), p(1), 100*float64(late)/float64(len(ms)), skipped, still)
}

func (m *movie) steady() bool {
	slow := 0
	for i := lineWarmup; i < lineFrames; i++ {
		if got := m.got[i].Load(); got == 0 || time.Duration(got-m.sent[i].Load()) > 100*time.Millisecond {
			slow++
		}
	}
	return slow <= (lineFrames-lineWarmup)/20
}

func (m *movie) fits() bool {
	slow := 0
	for i := lineWarmup; i < lineFrames; i++ {
		if got := m.got[i].Load(); got == 0 || time.Duration(got-m.sent[i].Load()) > 250*time.Millisecond {
			slow++
		}
	}
	return slow <= (lineFrames-lineWarmup)/2
}

func (m *movie) overSocket(t *testing.T, lines ...line) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Duration(lineFrames)*time.Second/lineFPS+3*time.Second)
	defer cancel()
	e := newEnv(t)
	m.framed = true
	e.p.SetInitial(withFrames)
	id := e.running()
	requests := make(chan string, 64)
	e.p.Device(id).HandleSocket("screen", screenDevice(requests, func(c net.Conn) {
		<-requests
		m.play(ctx, c, requests)
	}))
	srv, far := newEnd(t, 1), newEnd(t, 2)
	lines[0].connect(ctx, srv, far)
	l, err := gonet.ListenTCP(srv.stack, srv.at(80), ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: e.Server.Config.Handler, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(l) }()
	defer func() { _ = hs.Close() }()
	dial := func(ctx context.Context) (net.Conn, error) {
		return gonet.DialContextTCP(ctx, far.stack, srv.at(80), ipv4.ProtocolNumber)
	}
	if len(lines) == 2 {
		up := dial
		edge, browser := newEnd(t, 3), newEnd(t, 4)
		lines[1].connect(ctx, edge, browser)
		el, err := gonet.ListenTCP(edge.stack, edge.at(80), ipv4.ProtocolNumber)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = el.Close() }()
		go func() {
			for {
				c, err := el.Accept()
				if err != nil {
					return
				}
				o, err := up(ctx)
				if err != nil {
					_ = c.Close()
					return
				}
				go func() { _, _ = io.Copy(o, c); _ = o.Close() }()
				go func() { _, _ = io.Copy(c, o); _ = c.Close() }()
			}
		}()
		dial = func(ctx context.Context) (net.Conn, error) {
			return gonet.DialContextTCP(ctx, browser.stack, edge.at(80), ipv4.ProtocolNumber)
		}
	}
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) }}}
	ws, _, err := websocket.Dial(ctx, e.Server.URL+"/api/v1/device/displays/0/video?bitRate="+strconv.FormatInt(m.rate.Load(), 10), &websocket.DialOptions{HTTPClient: client, HTTPHeader: http.Header{"Authorization": {"Bearer " + e.Token}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(1 << 20)
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageBinary {
			if bytes.HasPrefix(b, []byte(`{"type":"mark"`)) {
				_ = ws.Write(ctx, websocket.MessageText, b)
			}
			continue
		}
		at := bytes.Index(b[FrameHeaderSize:], []byte{0, 0, 0, 1, 0x41, 0x9a})
		if b[0] == FrameKeyframe {
			at = bytes.Index(b[FrameHeaderSize:], []byte{0, 0, 0, 1, 0x65, 0x88})
		}
		n := frameNumber(b[FrameHeaderSize+at+6:])
		m.stamp(&m.got, n)
		if n == lineFrames-1 {
			return
		}
	}
}

func linePeer(t *testing.T, e *lineEnd) *webrtc.PeerConnection {
	t.Helper()
	at := e.at(20000)
	c, err := gonet.DialUDP(e.stack, &at, nil, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	mux := ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: c})
	se := webrtc.SettingEngine{}
	se.SetICEUDPMux(mux)
	se.SetSRTPReplayProtectionWindow(1024)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	me := &webrtc.MediaEngine{}
	if err := me.RegisterCodec(webrtc.RTPCodecParameters{
		PayloadType: 102, MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		RTCPFeedback: []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}},
	}, webrtc.RTPCodecTypeVideo); err != nil {
		t.Fatal(err)
	}
	reg := &interceptor.Registry{}
	gen, err := nack.NewGeneratorInterceptor(nack.GeneratorInterval(20 * time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	res, err := nack.NewResponderInterceptor()
	if err != nil {
		t.Fatal(err)
	}
	reg.Add(gen)
	reg.Add(res)
	pc, err := webrtc.NewAPI(webrtc.WithMediaEngine(me), webrtc.WithSettingEngine(se), webrtc.WithInterceptorRegistry(reg)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = pc.Close()
		_ = mux.Close()
	})
	return pc
}

func (m *movie) direct(t *testing.T, l line) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Duration(lineFrames)*time.Second/lineFPS+3*time.Second)
	defer cancel()
	srv, browser := newEnd(t, 1), newEnd(t, 2)
	l.connect(ctx, srv, browser)
	from, to := linePeer(t, srv), linePeer(t, browser)
	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000}, "video", "phone")
	if err != nil {
		t.Fatal(err)
	}
	sender, err := from.AddTrack(track)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		b := make([]byte, 1500)
		for {
			if _, _, err := sender.Read(b); err != nil {
				return
			}
		}
	}()
	up := make(chan struct{})
	var once sync.Once
	from.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateConnected {
			once.Do(func() { close(up) })
		}
	})
	finished := make(chan struct{})
	to.OnTrack(func(r *webrtc.TrackRemote, _ *webrtc.RTPReceiver) { m.receive(r, finished) })
	exchange(t, from, to)
	select {
	case <-up:
	case <-ctx.Done():
		t.Fatal("no direct connection")
	}
	a, b := net.Pipe()
	defer func() { _ = a.Close() }()
	requests := make(chan string, 64)
	go screenDevice(requests, func(c net.Conn) {
		<-requests
		m.play(ctx, c, requests)
	})(b)
	scr, err := deviceapi.OpenScreen(ctx, a, deviceapi.ScreenRequest{}, deviceapi.ScreenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer scr.Close()
	go func() {
		for {
			u, err := scr.Next(ctx)
			if err != nil {
				return
			}
			_ = track.WriteSample(media.Sample{Data: u.Data, Duration: time.Second / lineFPS})
		}
	}()
	select {
	case <-finished:
	case <-ctx.Done():
	}
}

func exchange(t *testing.T, from, to *webrtc.PeerConnection) {
	t.Helper()
	set := func(pc, other *webrtc.PeerConnection, d webrtc.SessionDescription, err error) {
		if err != nil {
			t.Fatal(err)
		}
		done := webrtc.GatheringCompletePromise(pc)
		if err := pc.SetLocalDescription(d); err != nil {
			t.Fatal(err)
		}
		<-done
		if err := other.SetRemoteDescription(*pc.LocalDescription()); err != nil {
			t.Fatal(err)
		}
	}
	o, err := from.CreateOffer(nil)
	set(from, to, o, err)
	an, err := to.CreateAnswer(nil)
	set(to, from, an, err)
}

func (m *movie) receive(r *webrtc.TrackRemote, finished chan struct{}) {
	waiting := map[uint16]*rtp.Packet{}
	var next uint16
	started, frame := false, -1
	for {
		p, _, err := r.ReadRTP()
		if err != nil {
			return
		}
		if !started {
			started, next = true, p.SequenceNumber
		}
		waiting[p.SequenceNumber] = p
		for q := waiting[next]; q != nil; q = waiting[next] {
			delete(waiting, next)
			next++
			if len(q.Payload) > 7 && q.Payload[0]&0x1f == 28 && q.Payload[1]&0x80 != 0 {
				frame = frameNumber(q.Payload[3:])
			}
			if q.Marker {
				m.stamp(&m.got, frame)
				if frame == lineFrames-1 {
					close(finished)
					return
				}
			}
		}
	}
}

// What the live picture costs on a line, over the panel's WebSocket and straight over WebRTC. The delay is from the
// phone's encoder to a frame that can be decoded, without the browser's own decoding, jitter buffer and drawing. The
// direct way sends everything at the encoder's rate: it has no estimate of the line and asks for no keyframe.
func TestThePictureOnALine(t *testing.T) {
	const ms = time.Millisecond
	near := line{oneWay: 10 * ms, burst: 1, bits: 50e6}
	far := line{oneWay: 30 * ms, burst: 1, bits: 50e6}
	lossy := func(l line, loss float64, burst int) line {
		l.loss, l.burst = loss, burst
		return l
	}
	narrow := line{oneWay: 20 * ms, burst: 1, bits: 3e6}
	for _, c := range []struct {
		name  string
		rate  int
		line  line
		relay []line
	}{
		{"20 ms, clean", 4e6, near, []line{near, near}},
		{"20 ms, 1% lost", 4e6, lossy(near, .01, 1), nil},
		{"60 ms, clean", 4e6, far, nil},
		{"60 ms, 0.1% lost", 4e6, lossy(far, .001, 1), nil},
		{"60 ms, 1% lost", 4e6, lossy(far, .01, 1), []line{far, lossy(near, .01, 1)}},
		{"60 ms, 1% lost, 2 Mbit/s picture", 2e6, lossy(far, .01, 1), nil},
		{"60 ms, 1% lost, 1 Mbit/s picture", 1e6, lossy(far, .01, 1), nil},
		{"60 ms, 3% lost", 4e6, lossy(far, .03, 1), []line{far, lossy(near, .03, 1)}},
		{"60 ms, 3% lost in bursts of 5", 4e6, lossy(far, .03, 5), nil},
		{"60 ms, 3% lost, 1 Mbit/s picture", 1e6, lossy(far, .03, 1), nil},
		{"40 ms, 3 Mbit/s line", 4e6, narrow, nil},
		{"40 ms, 3 Mbit/s line, 2 Mbit/s picture", 2e6, narrow, nil},
	} {
		run := func(way string, play func(*testing.T, *movie)) {
			t.Run(strings.ReplaceAll(c.name, "/", " per ")+"/"+way, func(t *testing.T) {
				t.Parallel()
				m := &movie{origin: time.Now()}
				m.rate.Store(int64(c.rate))
				play(t, m)
				t.Logf("%-38s %-9s %s  keyframes asked %d  bit rate at the end %d, least %d", c.name, way, m.report(), m.asked.Load(), m.rate.Load(), m.least.Load())
				if c.line.loss == 0 && c.line.bits > 2*c.rate && !m.steady() {
					t.Error("a clean line must carry every frame within 100 ms, but for one in twenty")
				}
				if way != "direct" && !m.fits() {
					t.Error("the picture must fit the line, so that half of the frames come within 250 ms")
				}
			})
		}
		run("websocket", func(t *testing.T, m *movie) { m.overSocket(t, c.line) })
		if c.relay != nil {
			run("tunnel", func(t *testing.T, m *movie) { m.overSocket(t, c.relay...) })
		}
		run("direct", func(t *testing.T, m *movie) { m.direct(t, c.line) })
	}
}
