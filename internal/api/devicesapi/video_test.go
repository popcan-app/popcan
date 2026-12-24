package devicesapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

var (
	vSPS = []byte{0x67, 0x42, 0xc0, 0x1f, 0xab}
	vPPS = []byte{0x68, 0xce, 0x3c, 0x80}
	vIDR = []byte{0x65, 0x88, 0x84, 0x21}
	vP   = []byte{0x41, 0x9a, 0x02, 0x10}
)

func nals(ns ...[]byte) []byte {
	var b []byte
	for _, n := range ns {
		b = append(b, 0, 0, 0, 1)
		b = append(b, n...)
	}
	return b
}

const videoHeader = `{"ok":true,"width":720,"height":1600,"codec":"h264","format":"annexb","display":0}` + "\n"

func withScreen() deviceapitest.State {
	st := deviceapitest.Default()
	st.Features = append(st.Features, "screen")
	return st
}

func screenDevice(requests chan<- string, answer func(c net.Conn)) func(net.Conn) {
	return func(c net.Conn) {
		br := bufio.NewReader(c)
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		requests <- line
		go func() {
			for {
				l, err := br.ReadString('\n')
				if err != nil {
					return
				}
				requests <- l
			}
		}()
		answer(c)
	}
}

func readText(ctx context.Context, t *testing.T, ws *websocket.Conn) map[string]any {
	t.Helper()
	typ, b, err := ws.Read(ctx)
	if err != nil || typ != websocket.MessageText {
		t.Fatalf("text: %v %d", err, typ)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestVideo(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.p.SetInitial(withScreen)
	id := e.running()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	requests := make(chan string, 16)
	e.p.Device(id).HandleSocket("screen", screenDevice(requests, func(c net.Conn) {
		_, _ = c.Write([]byte(videoHeader))
		_, _ = c.Write(nals(vSPS, vPPS, vIDR))
		_, _ = c.Write(nals(vP))
		<-ctx.Done()
	}))
	ws, err := dialStream(t, e, "/api/v1/device/displays/0/video?maxSize=800&maxFps=24", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	if r := <-requests; !strings.Contains(r, `"maxSize":800`) || !strings.Contains(r, `"maxFps":24`) || !strings.Contains(r, `"display":0`) {
		t.Fatalf("request %s", r)
	}
	if m := readText(ctx, t, ws); m["type"] != "video" || m["width"] != 720.0 || m["codec"] != "h264" {
		t.Fatalf("video notice %v", m)
	}
	if m := readText(ctx, t, ws); m["type"] != "size" || m["width"] == nil {
		t.Fatalf("size notice %v", m)
	}
	typ, b, err := ws.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || len(b) < FrameHeaderSize || b[0] != FrameKeyframe || !bytes.Equal(b[FrameHeaderSize:], nals(vSPS, vPPS, vIDR)) {
		t.Fatalf("keyframe: %v %x", err, b)
	}
	first := binary.BigEndian.Uint64(b[1:FrameHeaderSize])
	_, b, err = ws.Read(ctx)
	if err != nil || b[0] != 0 || !bytes.Equal(b[FrameHeaderSize:], nals(vP)) || binary.BigEndian.Uint64(b[1:FrameHeaderSize]) < first {
		t.Fatalf("delta: %v %x", err, b)
	}
	for _, m := range []string{`{"type":"keyframe"}`, `{"type":"key","code":3}`} {
		if err := ws.Write(ctx, websocket.MessageText, []byte(m)); err != nil {
			t.Fatal(err)
		}
	}
	if r := <-requests; r != "{\"keyframe\":true}\n" {
		t.Fatalf("keyframe request %q", r)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Contains(e.p.Device(id).Calls(), "input.key") {
		if time.Now().After(deadline) {
			t.Fatal("input never reached the device")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestVideoRefusals(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	auth := http.Header{"Authorization": {"Bearer " + e.Token}}
	path := "/api/v1/device/displays/0/video"
	if _, err := dialStream(t, e, path, nil); err == nil {
		t.Fatal("anonymous stream")
	}
	if _, err := dialStream(t, e, path, http.Header{"Cookie": {"popcan_session=" + e.Token}, "Origin": {"https://evil.example"}}); err == nil {
		t.Fatal("cross-origin stream")
	}
	for _, q := range []string{"?maxFps=0", "?maxSize=9999", "?bitRate=1"} {
		if _, err := dialStream(t, e, path+q, auth); err == nil {
			t.Fatalf("%s accepted", q)
		}
	}
	ws, err := dialStream(t, e, path, auth)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	if m := readText(t.Context(), t, ws); m["type"] != "error" || m["code"] != "unsupported" {
		t.Fatalf("no screen feature: %v", m)
	}
}

func TestVideoDeviceErrors(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.p.SetInitial(withScreen)
	id := e.running()
	requests := make(chan string, 16)
	e.p.Device(id).HandleSocket("screen", screenDevice(requests, func(c net.Conn) {
		_, _ = c.Write([]byte(`{"ok":false,"error":{"code":"not_found","message":"secret display name"}}` + "\n"))
	}))
	ws, err := dialStream(t, e, "/api/v1/device/displays/7/video", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	_, b, err := ws.Read(t.Context())
	if err != nil || !strings.Contains(string(b), `"not_found"`) || strings.Contains(string(b), "secret") {
		t.Fatalf("%v %s", err, b)
	}
}

func TestVideoSlowClient(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, b := net.Pipe()
	defer a.Close()
	requests := make(chan string, 16)
	requested, proceed := make(chan struct{}), make(chan struct{})
	go screenDevice(requests, func(c net.Conn) {
		_, _ = c.Write([]byte(videoHeader))
		_, _ = c.Write(nals(vSPS, vPPS, vIDR))
		for range 3 * videoQueue {
			_, _ = c.Write(nals(vP))
		}
		for {
			select {
			case r := <-requests:
				if r != "{\"keyframe\":true}\n" {
					continue
				}
				close(requested)
				<-proceed
				_, _ = c.Write(nals(vIDR))
				<-ctx.Done()
				return
			case <-ctx.Done():
				return
			}
		}
	})(b)
	scr, err := deviceapi.OpenScreen(ctx, a, deviceapi.ScreenRequest{}, deviceapi.ScreenOptions{FlushAfter: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	v := &videoPump{scr: scr, out: make(chan outMsg, videoQueue), start: time.Now(), waitKey: true}
	go v.run(ctx)
	select {
	case <-requested:
	case <-ctx.Done():
		t.Fatal("a full queue never asked for a keyframe")
	}
	if len(v.out) != videoQueue {
		t.Fatalf("queue %d", len(v.out))
	}
	for i := range videoQueue {
		m := <-v.out
		if (m.frame[0] == FrameKeyframe) != (i == 0) {
			t.Fatalf("frame %d", i)
		}
	}
	close(proceed)
	select {
	case m := <-v.out:
		if m.frame[0] != FrameKeyframe || !bytes.Equal(m.frame[FrameHeaderSize:], nals(vSPS, vPPS, vIDR)) {
			t.Fatalf("after drops the stream must resume at a self-contained keyframe: %x", m.frame)
		}
	case <-ctx.Done():
		t.Fatal("no keyframe after drops")
	}
}

func TestVideoAsksAgainWhenTheKeyframeItAskedForIsDropped(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, b := net.Pipe()
	defer a.Close()
	requests := make(chan string, 16)
	answered := make(chan struct{})
	go screenDevice(requests, func(c net.Conn) {
		_, _ = c.Write([]byte(videoHeader))
		_, _ = c.Write(nals(vSPS, vPPS, vIDR))
		for range videoQueue + 1 {
			_, _ = c.Write(nals(vP))
		}
		for n := 0; n < 2; {
			select {
			case r := <-requests:
				if r != "{\"keyframe\":true}\n" {
					continue
				}
				_, _ = c.Write(nals(vSPS, vPPS, vIDR))
				if n++; n == 2 {
					close(answered)
				}
			case <-ctx.Done():
				return
			}
		}
		<-ctx.Done()
	})(b)
	scr, err := deviceapi.OpenScreen(ctx, a, deviceapi.ScreenRequest{}, deviceapi.ScreenOptions{FlushAfter: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	v := &videoPump{scr: scr, out: make(chan outMsg, videoQueue), start: time.Now(), waitKey: true}
	go v.run(ctx)
	select {
	case <-answered:
	case <-ctx.Done():
		t.Fatal("the keyframe a full queue dropped was never asked for again")
	}
}

func TestVideoRequestsAreSpacedAndDropWhatAKeyframeAnswered(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, b := net.Pipe()
	defer a.Close()
	requests := make(chan string, 16)
	go screenDevice(requests, func(c net.Conn) {
		_, _ = c.Write([]byte(videoHeader))
		<-ctx.Done()
	})(b)
	scr, err := deviceapi.OpenScreen(ctx, a, deviceapi.ScreenRequest{}, deviceapi.ScreenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	more := func(limit time.Duration) bool {
		select {
		case r := <-requests:
			return r == "{\"keyframe\":true}\n"
		case <-time.After(limit):
			return false
		}
	}
	for more(100 * time.Millisecond) {
	}
	v := &videoPump{scr: scr}
	for range 5 {
		v.keyframe()
	}
	for range 2 {
		if !more(3 * time.Second) {
			t.Fatal("a burst is one request now and one after the gap")
		}
	}
	if more(2 * keyframeGap) {
		t.Fatal("a burst sent more than two requests")
	}
	v.mu.Lock()
	v.lastKey = time.Now().Add(time.Hour)
	v.mu.Unlock()
	v.keyframe()
	v.mu.Lock()
	late := v.askKey
	v.mu.Unlock()
	v.keyframeSent()
	if late == nil || late.Stop() || v.askKey != nil {
		t.Fatal("a late request outlived the keyframe that answered it")
	}
}

func TestParseVideoParams(t *testing.T) {
	t.Parallel()
	p, err := ParseVideoParams(url.Values{})
	if err != nil || p.MaxSize != 1280 || p.MaxFPS != 0 || p.BitRate != 4_000_000 || p.Use != UseViewer {
		t.Fatal(p, err)
	}
	for _, q := range []string{"maxFps=61", "use=other", "maxSize=-1", "bitRate=99999", "bitRate=20000001", "maxFps=x"} {
		v, _ := url.ParseQuery(q)
		if _, err := ParseVideoParams(v); err == nil {
			t.Errorf("%s accepted", q)
		}
	}
}

func TestVideoFrameCaps(t *testing.T) {
	t.Parallel()
	rates := FrameRates{Viewer: 24, Agent: 10}
	for _, c := range []struct {
		q    string
		r    FrameRates
		want int
	}{
		{"", rates, 24},
		{"maxFps=15", rates, 15},
		{"maxFps=60", rates, 24},
		{"use=agent", rates, 10},
		{"use=agent&maxFps=30", rates, 10},
		{"use=agent&maxFps=5", rates, 5},
		{"", FrameRates{}, DefaultViewerFPS},
		{"use=agent", FrameRates{}, DefaultAgentFPS},
		{"maxFps=60", FrameRates{Viewer: 60}, 30},
	} {
		v, _ := url.ParseQuery(c.q)
		p, err := ParseVideoParams(v)
		if err != nil {
			t.Fatal(c.q, err)
		}
		if got := p.Capped(c.r).MaxFPS; got != c.want {
			t.Errorf("%q %+v: %d, want %d", c.q, c.r, got, c.want)
		}
	}
}

func TestVideoAsksTheDeviceForTheCappedRate(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ q, want string }{{"?maxFps=30", `"maxFps":15`}, {"?use=agent", `"maxFps":5`}} {
		t.Run(c.q, func(t *testing.T) {
			e := newEnvWith(t, Options{MaxStreams: 1, FrameRates: func(context.Context) FrameRates { return FrameRates{Viewer: 15, Agent: 5} }})
			e.p.SetInitial(withScreen)
			id := e.running()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			requests := make(chan string, 16)
			e.p.Device(id).HandleSocket("screen", screenDevice(requests, func(c net.Conn) {
				_, _ = c.Write([]byte(videoHeader))
				<-ctx.Done()
			}))
			ws, err := dialStream(t, e, "/api/v1/device/displays/0/video"+c.q, http.Header{"Authorization": {"Bearer " + e.Token}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ws.CloseNow() }()
			select {
			case r := <-requests:
				if !strings.Contains(r, c.want) {
					t.Errorf("request %s", r)
				}
			case <-ctx.Done():
				t.Fatal("no request reached the device")
			}
		})
	}
}

func TestEncodeFrame(t *testing.T) {
	t.Parallel()
	b := EncodeFrame(true, 1500*time.Microsecond, []byte{9})
	if !bytes.Equal(b, []byte{1, 0, 0, 0, 0, 0, 0, 0x05, 0xdc, 9}) {
		t.Fatalf("%x", b)
	}
	if b := EncodeFrame(false, -time.Second, nil); len(b) != FrameHeaderSize || b[0] != 0 || binary.BigEndian.Uint64(b[1:]) != 0 {
		t.Fatalf("%x", b)
	}
}
