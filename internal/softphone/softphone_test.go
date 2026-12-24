package softphone

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/soundport"
)

func newServer(t *testing.T, o Options) *Softphone {
	t.Helper()
	h := soundport.NewHolder("127.0.0.1", func(context.Context) int { return 0 }, nil)
	t.Cleanup(func() { _ = h.Close() })
	o.Sound = h
	return New(o)
}

type rawTrack struct {
	codec   webrtc.RTPCodecCapability
	mu      sync.Mutex
	ws      webrtc.TrackLocalWriter
	ssrc    webrtc.SSRC
	audioPT uint8
	eventPT uint8
}

func (r *rawTrack) Bind(c webrtc.TrackLocalContext) (webrtc.RTPCodecParameters, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var chosen *webrtc.RTPCodecParameters
	for _, p := range c.CodecParameters() {
		switch {
		case strings.EqualFold(p.MimeType, "audio/telephone-event"):
			r.eventPT = uint8(p.PayloadType)
		case strings.EqualFold(p.MimeType, r.codec.MimeType) && chosen == nil:
			chosen = &p
			r.audioPT = uint8(p.PayloadType)
		}
	}
	if chosen == nil {
		return webrtc.RTPCodecParameters{}, webrtc.ErrUnsupportedCodec
	}
	r.ws, r.ssrc = c.WriteStream(), c.SSRC()
	return *chosen, nil
}

func (r *rawTrack) Unbind(webrtc.TrackLocalContext) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ws = nil
	return nil
}

func (r *rawTrack) ID() string                { return "mic" }
func (r *rawTrack) RID() string               { return "" }
func (r *rawTrack) StreamID() string          { return "browser" }
func (r *rawTrack) Kind() webrtc.RTPCodecType { return webrtc.RTPCodecTypeAudio }

func (r *rawTrack) write(event bool, h rtp.Header, payload []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ws == nil {
		return
	}
	h.Version, h.SSRC, h.PayloadType = 2, uint32(r.ssrc), r.audioPT
	if event {
		h.PayloadType = r.eventPT
	}
	_, _ = r.ws.WriteRTP(&h, payload)
}

type browser struct {
	pc     *webrtc.PeerConnection
	track  *rawTrack
	remote chan *webrtc.TrackRemote
	closed chan struct{}
	once   sync.Once
	seq    uint16
	ts     uint32
}

func newBrowser(t *testing.T, codecs ...voice.Codec) *browser {
	t.Helper()
	m := &webrtc.MediaEngine{}
	pts := map[voice.Codec]webrtc.PayloadType{voice.PCMU: 0, voice.PCMA: 8}
	for _, c := range codecs {
		if err := m.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: capability(c), PayloadType: pts[c]}, webrtc.RTPCodecTypeAudio); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		MimeType:    "audio/telephone-event",
		ClockRate:   8000,
		Channels:    1,
		PayloadType: 126,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		MimeType:    webrtc.MimeTypeVP8,
		ClockRate:   90000,
		PayloadType: 96,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		t.Fatal(err)
	}
	se := webrtc.SettingEngine{}
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	se.SetIncludeLoopbackCandidate(true)
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithSettingEngine(se))
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{pc: pc, remote: make(chan *webrtc.TrackRemote, 1), closed: make(chan struct{})}
	t.Cleanup(func() { _ = pc.Close() })
	if len(codecs) > 0 {
		track := &rawTrack{codec: capability(codecs[0])}
		if _, err := pc.AddTrack(track); err != nil {
			t.Fatal(err)
		}
		b.track = track
	}
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) { b.remote <- tr })
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateClosed || s == webrtc.PeerConnectionStateFailed {
			b.once.Do(func() { close(b.closed) })
		}
	})
	return b
}

func (b *browser) offer(t *testing.T) string {
	t.Helper()
	o, err := b.pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	g := webrtc.GatheringCompletePromise(b.pc)
	if err := b.pc.SetLocalDescription(o); err != nil {
		t.Fatal(err)
	}
	<-g
	return b.pc.LocalDescription().SDP
}

func (b *browser) answer(t *testing.T, sdp string) {
	t.Helper()
	if err := b.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp}); err != nil {
		t.Fatal(err)
	}
}

func (b *browser) send(t *testing.T, payload []byte) {
	t.Helper()
	b.seq++
	b.ts += uint32(len(payload))
	b.track.write(false, rtp.Header{SequenceNumber: b.seq, Timestamp: b.ts}, payload)
}

func (b *browser) sendEvent(ts uint32, payload []byte) {
	b.seq++
	b.track.write(true, rtp.Header{SequenceNumber: b.seq, Timestamp: ts}, payload)
}

func connect(t *testing.T, s *Softphone, prefer voice.Codec, codecs ...voice.Codec) (*browser, voice.PanelLeg) {
	t.Helper()
	b := newBrowser(t, codecs...)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ans, leg, err := s.Accept(ctx, b.offer(t), prefer, nil)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	t.Cleanup(func() { _ = leg.Hangup(context.Background()) })
	b.answer(t, ans)
	return b, leg
}

func frame(fill byte) []byte { return bytes.Repeat([]byte{fill}, voice.FrameSamples) }

func readFrame(t *testing.T, b *browser, leg voice.Leg, fill byte) []byte {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		b.send(t, frame(fill))
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		f, err := leg.ReadFrame(ctx)
		cancel()
		if err == nil {
			return f
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("read: %v", err)
		}
	}
	t.Fatal("no frame")
	return nil
}

func TestAudioBothWays(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{})
	b, leg := connect(t, s, voice.PCMU, voice.PCMU, voice.PCMA)
	if leg.Codec() != voice.PCMU || leg.ID() == "" {
		t.Fatalf("codec %s id %q", leg.Codec(), leg.ID())
	}
	select {
	case <-leg.Ready():
	case <-time.After(10 * time.Second):
		t.Fatal("connected and not ready")
	}
	if f := readFrame(t, b, leg, 0x55); !bytes.Equal(f, frame(0x55)) {
		t.Fatal("frame mismatch")
	}

	var remote *webrtc.TrackRemote
	got := make(chan []byte, 1)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = leg.WriteFrame(frame(0x2a))
			time.Sleep(voice.FrameDuration)
		}
	}()
	select {
	case remote = <-b.remote:
	case <-time.After(10 * time.Second):
		t.Fatal("no remote track")
	}
	go func() {
		p, _, err := remote.ReadRTP()
		if err == nil {
			got <- p.Payload
		}
	}()
	select {
	case p := <-got:
		if !bytes.Equal(p, frame(0x2a)) || !strings.EqualFold(remote.Codec().MimeType, webrtc.MimeTypePCMU) {
			t.Fatalf("browser got %d bytes as %s", len(p), remote.Codec().MimeType)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("browser received nothing")
	}
	if err := leg.WriteFrame(make([]byte, 80)); !errors.Is(err, voice.ErrInvalid) {
		t.Fatalf("short frame: %v", err)
	}
}

func TestCodecChoice(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		prefer voice.Codec
		offer  []voice.Codec
		want   voice.Codec
	}{
		{"pcma only", voice.PCMU, []voice.Codec{voice.PCMA}, voice.PCMA},
		{"prefer pcma", voice.PCMA, []voice.Codec{voice.PCMU, voice.PCMA}, voice.PCMA},
		{"prefer pcmu", voice.PCMU, []voice.Codec{voice.PCMA, voice.PCMU}, voice.PCMU},
	}
	s := newServer(t, Options{MaxLegs: len(cases)})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := newBrowser(t, c.offer...)
			ans, leg, err := s.Accept(t.Context(), b.offer(t), c.prefer, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = leg.Hangup(context.Background()) }()
			if leg.Codec() != c.want {
				t.Fatalf("codec %s, want %s", leg.Codec(), c.want)
			}
			other := "PCMU/8000"
			if c.want == voice.PCMU {
				other = "PCMA/8000"
			}
			if strings.Contains(ans, other) || !strings.Contains(ans, string(c.want)+"/8000") || !strings.Contains(ans, "telephone-event/8000") {
				t.Fatal("answer codecs wrong")
			}
		})
	}
}

func TestPacketization(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{})
	b, leg := connect(t, s, voice.PCMU, voice.PCMU)
	readFrame(t, b, leg, 1)
	for len(leg.(*softLeg).frames) > 0 {
		<-leg.(*softLeg).frames
	}
	b.send(t, bytes.Repeat([]byte{7}, 80))
	b.send(t, append(bytes.Repeat([]byte{7}, 80), bytes.Repeat([]byte{9}, 240)...))
	want := [][]byte{frame(7), frame(9)}
	for i, w := range want {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		f, err := leg.ReadFrame(ctx)
		cancel()
		if err != nil || !bytes.Equal(f, w) {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
}

func TestDTMF(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{})
	b, leg := connect(t, s, voice.PCMU, voice.PCMU)
	readFrame(t, b, leg, 1)
	ev := func(event byte, end bool) []byte {
		flags := byte(10)
		if end {
			flags |= 0x80
		}
		return []byte{event, flags, 0, 160}
	}
	b.sendEvent(1000, ev(5, false))
	b.sendEvent(1000, ev(5, false))
	for range 3 {
		b.sendEvent(1000, ev(5, true))
	}
	b.sendEvent(2000, ev(11, true))
	b.sendEvent(2000, ev(11, true))
	b.sendEvent(3000, ev(200, true))
	var got []rune
	timeout := time.After(5 * time.Second)
	for len(got) < 2 {
		select {
		case d := <-leg.DTMF():
			got = append(got, d)
		case <-timeout:
			t.Fatalf("got %q", string(got))
		}
	}
	select {
	case d := <-leg.DTMF():
		t.Fatalf("extra digit %q", d)
	case <-time.After(200 * time.Millisecond):
	}
	if string(got) != "5#" {
		t.Fatalf("got %q", string(got))
	}
	if err := leg.SendDTMF(t.Context(), '1'); err != nil {
		t.Fatal(err)
	}
	if err := leg.SendDTMF(t.Context(), 'x'); !errors.Is(err, voice.ErrInvalid) {
		t.Fatal(err)
	}
}

func waitDone(t *testing.T, leg voice.Leg) {
	t.Helper()
	select {
	case <-leg.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("leg not done")
	}
	if _, err := leg.ReadFrame(t.Context()); !errors.Is(err, voice.ErrClosed) {
		t.Fatalf("read after end: %v", err)
	}
	if err := leg.WriteFrame(frame(0)); !errors.Is(err, voice.ErrClosed) {
		t.Fatalf("write after end: %v", err)
	}
	for range leg.DTMF() {
	}
}

func TestBrowserCloses(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{})
	b, leg := connect(t, s, voice.PCMU, voice.PCMU)
	readFrame(t, b, leg, 1)
	_ = b.pc.Close()
	waitDone(t, leg)
}

func TestHangup(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{MaxLegs: 1})
	b, leg := connect(t, s, voice.PCMU, voice.PCMU)
	readFrame(t, b, leg, 1)
	if err := leg.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := leg.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitDone(t, leg)
	select {
	case <-b.closed:
	case <-time.After(10 * time.Second):
		t.Fatal("browser did not see the hangup")
	}
	connect(t, s, voice.PCMU, voice.PCMU)
}

func isReady(l voice.PanelLeg) bool {
	select {
	case <-l.Ready():
		return true
	default:
		return false
	}
}

func TestConnectTimeout(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{ConnectTimeout: 300 * time.Millisecond, MaxLegs: 1})
	b := newBrowser(t, voice.PCMU)
	_, leg, err := s.Accept(t.Context(), b.offer(t), voice.PCMU, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, leg)
	if isReady(leg) {
		t.Fatal("ready without a connection")
	}
	b2 := newBrowser(t, voice.PCMU)
	_, leg2, err := s.Accept(t.Context(), b2.offer(t), voice.PCMU, nil)
	if err != nil {
		t.Fatalf("slot not released: %v", err)
	}
	_ = leg2.Hangup(t.Context())
}

func TestMaxLegs(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{MaxLegs: 2})
	var legs []voice.Leg
	for range 2 {
		b := newBrowser(t, voice.PCMU)
		_, leg, err := s.Accept(t.Context(), b.offer(t), voice.PCMU, nil)
		if err != nil {
			t.Fatal(err)
		}
		legs = append(legs, leg)
	}
	b := newBrowser(t, voice.PCMU)
	offer := b.offer(t)
	if _, _, err := s.Accept(t.Context(), offer, voice.PCMU, nil); !errors.Is(err, voice.ErrTooMany) {
		t.Fatalf("third leg: %v", err)
	}
	_ = legs[0].Hangup(t.Context())
	_, leg, err := s.Accept(t.Context(), offer, voice.PCMU, nil)
	if err != nil {
		t.Fatalf("after hangup: %v", err)
	}
	_ = leg.Hangup(t.Context())
	_ = legs[1].Hangup(t.Context())
}

func TestRefusedOffers(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{})
	b := newBrowser(t, voice.PCMU)
	valid := b.offer(t)

	video := newBrowser(t)
	if _, err := video.pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo); err != nil {
		t.Fatal(err)
	}
	if _, err := video.pc.CreateDataChannel("x", nil); err != nil {
		t.Fatal(err)
	}
	noAudio := video.offer(t)

	opus := strings.NewReplacer("PCMU/8000", "opus/48000/2", "m=audio 9 UDP/TLS/RTP/SAVPF 0 ", "m=audio 9 UDP/TLS/RTP/SAVPF 111 ", "rtpmap:0 ", "rtpmap:111 ").Replace(valid)
	_, audioSection, _ := strings.Cut(valid, "m=audio")
	twoAudio := valid + "m=audio" + audioSection

	cases := []struct {
		name  string
		offer string
		want  error
	}{
		{"empty", "", voice.ErrInvalid},
		{"oversized", valid + strings.Repeat("a=x:y\r\n", MaxOfferSize/7), voice.ErrInvalid},
		{"garbage", "hello\r\nworld", voice.ErrInvalid},
		{"no audio", noAudio, voice.ErrCodec},
		{"no g711", opus, voice.ErrCodec},
		{"two audio", twoAudio, voice.ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, _, err := s.Accept(t.Context(), c.offer, voice.PCMU, nil); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
	if len(s.slots) != 0 {
		t.Fatal("refused offers hold slots")
	}
}

func TestAudioWithVideoAndData(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{})
	b := newBrowser(t, voice.PCMU)
	if _, err := b.pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.pc.CreateDataChannel("x", nil); err != nil {
		t.Fatal(err)
	}
	ans, leg, err := s.Accept(t.Context(), b.offer(t), voice.PCMU, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = leg.Hangup(context.Background()) }()
	b.answer(t, ans)
	readFrame(t, b, leg, 3)
}

func TestTheAnswerNamesWhereTheServerIsReached(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{})
	b := newBrowser(t, voice.PCMU)
	port, err := s.sound.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ans, leg, err := s.Accept(t.Context(), b.offer(t), voice.PCMU, []netip.Addr{
		netip.MustParseAddr("192.0.2.7"), netip.MustParseAddr("::ffff:192.0.2.7"), netip.MustParseAddr("2001:db8::7"),
		netip.MustParseAddr("0.0.0.0"), netip.MustParseAddr("224.0.0.1"),
		{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = leg.Hangup(context.Background()) }()
	for _, a := range []string{"127.0.0.1", "192.0.2.7", "2001:db8::7"} {
		if !strings.Contains(ans, fmt.Sprintf(" %s %d typ host", a, port.Number())) {
			t.Errorf("%s is not in the answer", a)
		}
	}
	for _, a := range []string{" 0.0.0.0 " + strconv.Itoa(port.Number()), "224.0.0.1"} {
		if strings.Contains(ans, a) {
			t.Errorf("%s is in the answer", a)
		}
	}
	b.answer(t, ans)
	readFrame(t, b, leg, 3)
}

func TestAPortThatCannotBeOpened(t *testing.T) {
	t.Parallel()
	h := soundport.NewHolder("192.0.2.1", func(context.Context) int { return 0 }, nil)
	b := newBrowser(t, voice.PCMU)
	if _, _, err := New(Options{Sound: h}).Accept(t.Context(), b.offer(t), voice.PCMU, nil); !errors.Is(err, voice.ErrFailed) {
		t.Fatal(err)
	}
}

func TestInspectOffer(t *testing.T) {
	t.Parallel()
	base := "v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=-\r\nt=0 0\r\n"
	cases := []struct {
		name   string
		media  string
		prefer voice.Codec
		want   voice.Codec
		err    error
	}{
		{"static pcma", "m=audio 9 RTP/AVP 8\r\n", voice.PCMU, voice.PCMA, nil},
		{"static both", "m=audio 9 RTP/AVP 0 8\r\n", voice.PCMA, voice.PCMA, nil},
		{"default prefer", "m=audio 9 RTP/AVP 8 0\r\n", "", voice.PCMU, nil},
		{"dynamic rtpmap", "m=audio 9 RTP/AVP 96\r\na=rtpmap:96 pcma/8000\r\n", voice.PCMU, voice.PCMA, nil},
		{"remapped static", "m=audio 9 RTP/AVP 0\r\na=rtpmap:0 opus/48000/2\r\n", voice.PCMU, "", voice.ErrCodec},
		{"rejected audio", "m=audio 0 RTP/AVP 0\r\n", voice.PCMU, "", voice.ErrCodec},
		{"video only", "m=video 9 RTP/AVP 96\r\n", voice.PCMU, "", voice.ErrCodec},
		{"wideband pcmu", "m=audio 9 RTP/AVP 96\r\na=rtpmap:96 PCMU/16000\r\n", voice.PCMU, "", voice.ErrCodec},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := inspectOffer(base+c.media, c.prefer)
			if got != c.want || !errors.Is(err, c.err) {
				t.Fatalf("got %s %v", got, err)
			}
		})
	}
}

func TestParseDTMF(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   []byte
		want rune
		ok   bool
	}{
		{[]byte{0, 0, 0, 0}, '0', true},
		{[]byte{10, 0x80, 0, 0}, '*', true},
		{[]byte{15, 0, 0, 0}, 'D', true},
		{[]byte{16, 0, 0, 0}, 0, false},
		{[]byte{1, 0, 0}, 0, false},
		{nil, 0, false},
	}
	for _, c := range cases {
		got, ok := parseDTMF(c.in)
		if got != c.want || ok != c.ok {
			t.Fatalf("%v: got %q %v", c.in, got, ok)
		}
	}
}

func FuzzInspectOffer(f *testing.F) {
	f.Add("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=-\r\nt=0 0\r\nm=audio 9 RTP/AVP 96 0\r\na=rtpmap:96 PCMA/8000\r\n", "PCMA")
	f.Add("v=0\r\nm=audio 0 RTP/AVP\r\n", "")
	f.Add("garbage", "PCMU")
	f.Fuzz(func(t *testing.T, offer, prefer string) {
		c, err := inspectOffer(offer, voice.Codec(prefer))
		if err == nil && c != voice.PCMU && c != voice.PCMA {
			t.Fatalf("codec %q", c)
		}
	})
}

func FuzzParseDTMF(f *testing.F) {
	f.Add([]byte{5, 0x8a, 0, 160})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		d, ok := parseDTMF(b)
		if ok && !voice.ValidDigit(d) {
			t.Fatalf("digit %q", d)
		}
	})
}

func TestABrowserAndAProviderShareThePort(t *testing.T) {
	t.Parallel()
	s := newServer(t, Options{})
	b, leg := connect(t, s, voice.PCMU, voice.PCMU)
	readFrame(t, b, leg, 1)
	port, err := s.sound.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	r, err := port.Open()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = provider.Close() }()
	from := provider.LocalAddr().(*net.UDPAddr).AddrPort()
	r.Expect(from, []netip.Addr{from.Addr()})
	sip, err := (&rtp.Packet{Version: 2, SSRC: 7, Payload: frame(2)}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.WriteToUDPAddrPort(sip, netip.AddrPortFrom(from.Addr(), uint16(port.Number()))); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1500)
	n, src, err := r.ReadFromUDPAddrPort(buf)
	if err != nil || src != from || !bytes.Equal(buf[:n], sip) {
		t.Fatalf("%d bytes from %s: %v", n, src, err)
	}
	if f := readFrame(t, b, leg, 1); !bytes.Equal(f, frame(1)) {
		t.Fatal("the browser's call got the provider's sound")
	}
}
