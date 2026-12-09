package siptest

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	"github.com/pion/srtp/v3"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	offerTE   = 96
	keyLen    = 30
	queue     = 64
	protoAVP  = "RTP/AVP"
	protoSAVP = "RTP/SAVP"
)

type format struct {
	codec voice.Codec
	pt    uint8
}

type media struct {
	remote netip.AddrPort
	proto  string
	audio  []format
	te     int
	key    []byte
}

func newKey() []byte {
	k := make([]byte, keyLen)
	_, _ = rand.Read(k)
	return k
}

func listen() (*net.UDPConn, error) {
	return net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
}

func portOf(c *net.UDPConn) int { return c.LocalAddr().(*net.UDPAddr).Port }

func buildSDP(port int, proto string, audio []format, te int, key []byte, tag int) []byte {
	var b strings.Builder
	fmts := []string{}
	for _, f := range audio {
		fmts = append(fmts, strconv.Itoa(int(f.pt)))
	}
	if te >= 0 {
		fmts = append(fmts, strconv.Itoa(te))
	}
	fmt.Fprintf(&b, "v=0\r\no=far 7 7 IN IP4 127.0.0.1\r\ns=far\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d %s %s\r\n", port, proto, strings.Join(fmts, " "))
	for _, f := range audio {
		fmt.Fprintf(&b, "a=rtpmap:%d %s/8000\r\n", f.pt, f.codec)
	}
	if te >= 0 {
		fmt.Fprintf(&b, "a=rtpmap:%d telephone-event/8000\r\na=fmtp:%d 0-16\r\n", te, te)
	}
	if key != nil {
		fmt.Fprintf(&b, "a=crypto:%d AES_CM_128_HMAC_SHA1_80 inline:%s|2^31\r\n", tag, base64.StdEncoding.EncodeToString(key))
	}
	return []byte(b.String())
}

func parseSDP(body []byte) (media, error) {
	var s sdp.SessionDescription
	if err := s.UnmarshalString(string(body)); err != nil {
		return media{}, err
	}
	for _, m := range s.MediaDescriptions {
		if m.MediaName.Media != "audio" {
			continue
		}
		ci := m.ConnectionInformation
		if ci == nil {
			ci = s.ConnectionInformation
		}
		if ci == nil || ci.Address == nil {
			return media{}, errors.New("no connection address")
		}
		addr, err := netip.ParseAddr(ci.Address.Address)
		if err != nil {
			return media{}, err
		}
		out := media{remote: netip.AddrPortFrom(addr, uint16(m.MediaName.Port.Value)), proto: strings.Join(m.MediaName.Protos, "/"), te: -1}
		names := map[string]string{"0": "PCMU", "8": "PCMA"}
		for _, a := range m.Attributes {
			switch a.Key {
			case "rtpmap":
				pt, enc, _ := strings.Cut(a.Value, " ")
				name, _, _ := strings.Cut(enc, "/")
				names[pt] = strings.ToUpper(name)
			case "crypto":
				if _, after, ok := strings.Cut(a.Value, "inline:"); ok {
					k, _, _ := strings.Cut(after, "|")
					if key, err := base64.StdEncoding.DecodeString(k); err == nil && len(key) == keyLen {
						out.key = key
					}
				}
			}
		}
		for _, f := range m.MediaName.Formats {
			pt, err := strconv.Atoi(f)
			if err != nil || pt < 0 || pt > 127 {
				continue
			}
			switch names[f] {
			case "PCMU":
				out.audio = append(out.audio, format{voice.PCMU, uint8(pt)})
			case "PCMA":
				out.audio = append(out.audio, format{voice.PCMA, uint8(pt)})
			case "TELEPHONE-EVENT":
				out.te = pt
			}
		}
		if len(out.audio) == 0 {
			return media{}, errors.New("no G.711 format")
		}
		return out, nil
	}
	return media{}, errors.New("no audio")
}

type leg struct {
	conn   *net.UDPConn
	remote netip.AddrPort
	pt     uint8
	te     int
	codec  voice.Codec
	enc    *srtp.Context
	dec    *srtp.Context
	frames chan []byte
	digits chan rune
	done   <-chan struct{}
	bye    func(context.Context) error

	mu        sync.Mutex
	seq       uint16
	ts        uint32
	ssrc      uint32
	closeOnce sync.Once
}

func newLeg(conn *net.UDPConn, remote netip.AddrPort, f format, te int, sendKey, recvKey []byte, done <-chan struct{}, bye func(context.Context) error) (*leg, error) {
	l := &leg{
		conn: conn, remote: remote, pt: f.pt, te: te, codec: f.codec, done: done, bye: bye,
		frames: make(chan []byte, queue), digits: make(chan rune, 32), ssrc: 0x5eed, seq: 1, ts: 1000,
	}
	if sendKey != nil {
		var err error
		if l.enc, err = srtp.CreateContext(sendKey[:16], sendKey[16:], srtp.ProtectionProfileAes128CmHmacSha1_80); err != nil {
			_ = conn.Close()
			return nil, err
		}
		if l.dec, err = srtp.CreateContext(recvKey[:16], recvKey[16:], srtp.ProtectionProfileAes128CmHmacSha1_80); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	go l.read()
	go func() {
		<-done
		l.close()
	}()
	return l, nil
}

func (l *leg) close() { l.closeOnce.Do(func() { _ = l.conn.Close() }) }

func (l *leg) read() {
	buf := make([]byte, 1500)
	var lastEvent uint32
	haveEvent := false
	for {
		n, err := l.conn.Read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		raw := buf[:n]
		if l.dec != nil {
			if raw, err = l.dec.DecryptRTP(nil, raw, nil); err != nil {
				continue
			}
		}
		var p rtp.Packet
		if p.Unmarshal(raw) != nil {
			continue
		}
		switch {
		case p.PayloadType == l.pt && len(p.Payload) == voice.FrameSamples:
			select {
			case l.frames <- append([]byte(nil), p.Payload...):
			default:
			}
		case l.te >= 0 && int(p.PayloadType) == l.te && len(p.Payload) >= 4 && p.Payload[0] <= 15:
			if haveEvent && p.Timestamp == lastEvent {
				continue
			}
			haveEvent, lastEvent = true, p.Timestamp
			select {
			case l.digits <- digitOf(p.Payload[0]):
			default:
			}
		}
	}
}

func digitOf(ev byte) rune {
	return rune("0123456789*#ABCD"[ev])
}

func eventOf(d rune) (byte, bool) {
	i := strings.IndexRune("0123456789*#ABCD", d)
	return byte(i), i >= 0
}

func (l *leg) send(p *rtp.Packet) {
	raw, err := p.Marshal()
	if err != nil {
		return
	}
	if l.enc != nil {
		if raw, err = l.enc.EncryptRTP(nil, raw, nil); err != nil {
			return
		}
	}
	_, _ = l.conn.WriteToUDPAddrPort(raw, l.remote)
}

func (l *leg) Codec() voice.Codec { return l.codec }

func (l *leg) WriteFrame(f []byte) error {
	if len(f) != voice.FrameSamples {
		return voice.ErrInvalid
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.send(&rtp.Packet{Version: 2, PayloadType: l.pt, SequenceNumber: l.seq, Timestamp: l.ts, SSRC: l.ssrc, Payload: f})
	l.seq++
	l.ts += voice.FrameSamples
	return nil
}

func (l *leg) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case f := <-l.frames:
		return f, nil
	case <-l.done:
		return nil, voice.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *leg) SendDTMF(ctx context.Context, d rune) error {
	ev, ok := eventOf(d)
	if !ok || l.te < 0 {
		return voice.ErrInvalid
	}
	l.mu.Lock()
	start := l.ts
	l.ts += 7 * voice.FrameSamples
	l.mu.Unlock()
	for i := 1; i <= 7; i++ {
		end := i > 4
		flags := byte(10)
		if end {
			flags |= 0x80
		}
		dur := uint16(min(i, 5) * voice.FrameSamples)
		l.mu.Lock()
		l.send(&rtp.Packet{Version: 2, Marker: i == 1, PayloadType: uint8(l.te), SequenceNumber: l.seq, Timestamp: start, SSRC: l.ssrc, Payload: []byte{ev, flags, byte(dur >> 8), byte(dur)}})
		l.seq++
		l.mu.Unlock()
		if end {
			continue
		}
		select {
		case <-time.After(voice.FrameDuration):
		case <-ctx.Done():
			return ctx.Err()
		case <-l.done:
			return voice.ErrClosed
		}
	}
	return nil
}

func (l *leg) DTMF() <-chan rune     { return l.digits }
func (l *leg) Done() <-chan struct{} { return l.done }

func (l *leg) Hangup(ctx context.Context) error {
	select {
	case <-l.done:
		return nil
	default:
	}
	err := l.bye(ctx)
	l.close()
	return err
}
