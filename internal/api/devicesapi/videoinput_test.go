package devicesapi

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestSlowInputIsNoSlowLine(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.p.SetInitial(withFrames)
	id := e.running()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	requests := make(chan string, 1024)
	dev := e.p.Device(id)
	dev.HandleSocket("screen", movingScreen(ctx, requests, framedVideo, videoPiece))
	var mu sync.Mutex
	var order []string
	note := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		order = append(order, s)
	}
	swiping, tapped := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	dev.Handle("input.swipe", func(*deviceapitest.Call) (any, error) {
		close(swiping)
		<-release
		note("swipe")
		return map[string]any{}, nil
	})
	dev.Handle("input.tap", func(*deviceapitest.Call) (any, error) {
		note("tap")
		close(tapped)
		return map[string]any{}, nil
	})
	ws, err := dialStream(t, e, "/api/v1/device/displays/0/video", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	say := func(b string) {
		if err := ws.Write(ctx, websocket.MessageText, []byte(b)); err != nil {
			t.Fatal(err)
		}
	}
	marks, during := 0, 0
	for during < 15 {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("%d marks during the swipe: %v", during, err)
		}
		if typ == websocket.MessageBinary {
			continue
		}
		if bytes.Contains(b, []byte(`"quality"`)) {
			t.Fatalf("input that took long made the picture worse: %s", b)
		}
		if !bytes.HasPrefix(b, []byte(`{"type":"mark"`)) {
			continue
		}
		say(string(b))
		if marks++; marks == 3 {
			say(`{"type":"swipe","x":1,"y":2,"x2":3,"y2":4,"ms":1500}`)
			say(`{"type":"tap","x":1,"y":2}`)
		}
		select {
		case <-swiping:
			during++
		default:
		}
	}
	close(release)
	select {
	case <-tapped:
	case <-ctx.Done():
		t.Fatal("the tap after the swipe never came")
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(order, []string{"swipe", "tap"}) {
		t.Fatalf("order %v", order)
	}
}
