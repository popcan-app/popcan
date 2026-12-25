package devicesapi

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

const framedVideo = `{"ok":true,"width":720,"height":1600,"codec":"h264","format":"annexb","framing":"length","display":0}` + "\n"

func withFrames() deviceapitest.State {
	st := withScreen()
	st.Features = append(st.Features, "screenFrames")
	return st
}

func videoPiece(b []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...)
}

func movingScreen(ctx context.Context, requests chan<- string, header string, wrap func([]byte) []byte) func(net.Conn) {
	return screenDevice(requests, func(c net.Conn) {
		_, _ = c.Write([]byte(header))
		_, _ = c.Write(wrap(nals(vSPS, vPPS, vIDR)))
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ctx.Err() == nil; i++ {
			unit := nals(append(bytes.Clone(vP), bytes.Repeat([]byte{0x55}, 2000)...))
			if i%20 == 0 {
				unit = nals(vSPS, vPPS, vIDR)
			}
			if _, err := c.Write(wrap(unit)); err != nil {
				return
			}
			<-tick.C
		}
	})
}

func TestVideoAsksForLessWhenTheMarksComeBackLate(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.p.SetInitial(withFrames)
	id := e.running()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	requests := make(chan string, 1024)
	e.p.Device(id).HandleSocket("screen", movingScreen(ctx, requests, framedVideo, videoPiece))
	ws, err := dialStream(t, e, "/api/v1/device/displays/0/video", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	if r := <-requests; !strings.Contains(r, `"framing":"length"`) || !strings.Contains(r, `"bitRate":4000000`) {
		t.Fatalf("request %s", r)
	}
	for seen := 0; ; {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal("a line that falls behind changed nothing: ", err)
		}
		if typ == websocket.MessageBinary {
			continue
		}
		var m struct {
			Type    string `json:"type"`
			Reduced bool   `json:"reduced"`
		}
		if json.Unmarshal(b, &m) != nil {
			t.Fatal("no JSON")
		}
		if m.Type == "quality" {
			if !m.Reduced {
				t.Fatal("the first word about the quality is that it is reduced")
			}
			break
		}
		if m.Type == "mark" {
			if seen++; seen > 3 {
				time.Sleep(300 * time.Millisecond)
			}
			if err := ws.Write(ctx, websocket.MessageText, b); err != nil {
				t.Fatal(err)
			}
		}
	}
	for {
		select {
		case r := <-requests:
			var m struct {
				BitRate int `json:"bitRate"`
			}
			if json.Unmarshal([]byte(r), &m) == nil && m.BitRate > 0 {
				if m.BitRate >= 4_000_000 || m.BitRate < paceFloor {
					t.Fatalf("asked for %d", m.BitRate)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("the phone was never asked for a smaller picture")
		}
	}
}

func TestVideoOfAPhoneWithoutFramesStaysAsItWas(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.p.SetInitial(withScreen)
	id := e.running()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	requests := make(chan string, 1024)
	e.p.Device(id).HandleSocket("screen", movingScreen(ctx, requests, videoHeader, func(b []byte) []byte { return b }))
	ws, err := dialStream(t, e, "/api/v1/device/displays/0/video", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	if r := <-requests; strings.Contains(r, "framing") {
		t.Fatalf("request %s", r)
	}
	if err := ws.Write(ctx, websocket.MessageText, []byte(`{"type":"mark","id":1}`)); err != nil {
		t.Fatal(err)
	}
	for frames := 0; frames < 30; {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if typ == websocket.MessageBinary {
			frames++
		} else if bytes.Contains(b, []byte("mark")) || bytes.Contains(b, []byte("error")) {
			t.Fatalf("%s", b)
		}
	}
}
