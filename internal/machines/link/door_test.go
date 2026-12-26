package link

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.zx2c4.com/wireguard/device"

	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func knock(t *testing.T, w *world) *websocket.Conn {
	t.Helper()
	ws, res, err := websocket.Dial(t.Context(), w.panel.URL+wire.LinkPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return ws
}

func framed(packet []byte) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(packet))), packet...)
}

func initiation(main wire.Key) []byte {
	p := make([]byte, device.MessageInitiationSize)
	p[0] = device.MessageInitiationType
	var g device.CookieGenerator
	g.Init(device.NoisePublicKey(main))
	g.AddMacs(p)
	return p
}

func ends(t *testing.T, ws *websocket.Conn) time.Duration {
	t.Helper()
	began := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	for {
		if _, _, err := ws.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("the socket stays open")
			}
			return time.Since(began)
		}
	}
}

func TestTheWebSocketIsNoPlaceForStrangers(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, true)
	until(t, "the door is open", w.main.busy)
	good := initiation(w.key.Public())
	bent := append([]byte(nil), good...)
	bent[20]++
	for name, m := range map[string]struct {
		kind websocket.MessageType
		body []byte
	}{
		"text":                  {websocket.MessageText, framed(good)},
		"no packet":             {websocket.MessageBinary, []byte{0, 0}},
		"too long":              {websocket.MessageBinary, []byte{255, 255, 1}},
		"cut":                   {websocket.MessageBinary, framed(good)[:40]},
		"another key":           {websocket.MessageBinary, framed(initiation(machinetest.NewKey(t).Public()))},
		"changed":               {websocket.MessageBinary, framed(bent)},
		"not a handshake":       {websocket.MessageBinary, framed(make([]byte, 148))},
		"key nobody let in":     {websocket.MessageBinary, framed(good)},
		"more than a handshake": {websocket.MessageBinary, append(framed(good), framed([]byte{device.MessageTransportType, 0, 0, 0})...)},
	} {
		ws := knock(t, w)
		if err := ws.Write(t.Context(), m.kind, m.body); err != nil {
			t.Fatal(name, err)
		}
		ends(t, ws)
	}
	ends(t, knock(t, w))
	until(t, "nobody is counted any more", func() bool {
		w.main.door.mu.Lock()
		defer w.main.door.mu.Unlock()
		return w.main.door.asking == 0 && w.main.door.open == 0 && len(w.main.door.waiting) == 0
	})
	said(t, w.dial(), 1)
}

func TestTheDoorCounts(t *testing.T) {
	t.Parallel()
	var d door
	from := func(i int) netip.Addr { return netip.AddrFrom4([4]byte{192, 0, 2, byte(i)}) }
	var leave []func()
	for range maxFrom {
		_, left, ok := d.enter(from(0))
		if !ok {
			t.Fatal("refused too early")
		}
		leave = append(leave, left)
	}
	if _, _, ok := d.enter(from(0)); ok {
		t.Fatal("one address holds more than its share")
	}
	for i := maxFrom; i < maxWaiting; i++ {
		known, _, ok := d.enter(from(i))
		if !ok {
			t.Fatal("refused too early")
		}
		leave = append(leave, known)
	}
	if _, _, ok := d.enter(from(200)); ok {
		t.Fatal("too many wait")
	}
	for _, f := range leave {
		f()
		f()
	}
	if d.asking != 0 || d.open != maxWaiting-maxFrom {
		t.Fatalf("%d wait, %d are open", d.asking, d.open)
	}
	for i := d.open; i < maxSockets; i++ {
		known, _, ok := d.enter(from(1))
		if !ok {
			t.Fatal("refused too early")
		}
		known()
	}
	if _, _, ok := d.enter(from(1)); ok {
		t.Fatal("too many are open")
	}
}

func TestAPageOfAnotherSiteCannotOpenTheWebSocket(t *testing.T) {
	t.Parallel()
	w := newWorld(t, quick, true)
	said(t, w.dial(), 1)
	req := httptest.NewRequest(http.MethodGet, "http://panel.example.com"+wire.LinkPath, nil)
	for k, v := range map[string]string{"Origin": "https://evil.example", "Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": strings.Repeat("A", 22) + "=="} {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	w.main.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatal(rec.Code)
	}
}

func FuzzNext(f *testing.F) {
	f.Add(framed([]byte("one")))
	f.Add(append(framed(initiation(wire.Key{1})), framed([]byte{4, 0, 0, 0})...))
	f.Add([]byte{0, 0})
	f.Add([]byte{255, 255, 1})
	f.Add([]byte{0})
	f.Fuzz(func(t *testing.T, b []byte) {
		in, again := bytes.NewReader(b), []byte(nil)
		for {
			p, size, err := next(in)
			if err != nil {
				if errors.Is(err, io.EOF) && !bytes.Equal(again, b) {
					t.Fatal("bytes were lost without an error")
				}
				return
			}
			if size == 0 || size > largest {
				t.Fatal(size)
			}
			again = append(again, framed(p[:size])...)
			packets.Put(p)
		}
	})
}

func TestASocketThatHangsHoldsUpAHelperOnce(t *testing.T) {
	t.Parallel()
	s := &socket{waits: true, wake: make(chan struct{}, 1), room: make(chan struct{}, 1)}
	packet := [][]byte{make([]byte, 1400)}
	began := time.Now()
	for range 10 * backlog / 1400 {
		if err := s.send(packet); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(began); d < roomIn || d > 20*roomIn || len(s.pending) > backlog || !s.stuck {
		t.Fatalf("%v, %d bytes wait", d, len(s.pending))
	}
}

func TestTheMainMachineNeverWaitsForASocket(t *testing.T) {
	t.Parallel()
	s := &socket{wake: make(chan struct{}, 1), room: make(chan struct{}, 1)}
	packet := [][]byte{make([]byte, 1400)}
	began := time.Now()
	for range 2 * backlog / 1400 {
		if err := s.send(packet); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(began); d >= roomIn || len(s.pending) > backlog {
		t.Fatalf("%v, %d bytes wait", d, len(s.pending))
	}
}

func TestWhoeverIsNotAnsweredLosesTheSocket(t *testing.T) {
	t.Parallel()
	const short = slow * 500 * time.Millisecond
	for _, answered := range []bool{false, true} {
		over := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			defer close(over)
			ws, err := websocket.Accept(rw, r, nil)
			if err != nil {
				return
			}
			card := newWays(nil)
			s := newSocket(ws, netip.Addr{}, "")
			go func() {
				for {
					select {
					case <-over:
						return
					case <-card.web:
						if answered {
							_ = s.send([][]byte{{device.MessageTransportType, 0, 0, 0}})
						}
					}
				}
			}()
			_ = s.run(r.Context(), card, short, nil)
		}))
		t.Cleanup(srv.Close)
		ws, res, err := websocket.Dial(t.Context(), srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		if res.Body != nil {
			_ = res.Body.Close()
		}
		go func() {
			for {
				if _, _, err := ws.Read(t.Context()); err != nil {
					return
				}
			}
		}()
		began, ended := time.Now(), false
		for !ended && time.Since(began) < 4*short {
			_ = ws.Write(t.Context(), websocket.MessageBinary, framed([]byte{device.MessageTransportType, 0, 0, 0}))
			select {
			case <-over:
				ended = true
			case <-time.After(short / 20):
			}
		}
		if ended == answered {
			t.Errorf("answered %v, ended %v", answered, ended)
		}
		_ = ws.CloseNow()
	}
}
