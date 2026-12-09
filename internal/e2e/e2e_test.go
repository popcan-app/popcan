//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestInstalledServer(t *testing.T) {
	c := newClient(t)
	var state struct {
		HasOwner bool `json:"hasOwner"`
	}
	if err := c.do(t.Context(), http.MethodGet, "/api/v1/session", nil, &state); err != nil || !state.HasOwner {
		t.Fatalf("session: %v, hasOwner %v", err, state.HasOwner)
	}
	var page []byte
	if err := c.do(t.Context(), http.MethodGet, "/", nil, &page); err != nil || !bytes.Contains(page, []byte("<div id=\"root\"")) {
		t.Fatalf("panel: %v, %d bytes", err, len(page))
	}

	id := c.runningDevice(t)

	var shot []byte
	deadline := time.Now().Add(2 * time.Minute)
	for {
		err := c.do(t.Context(), http.MethodGet, "/api/v1/devices/"+id+"/displays/0/screenshot?format=jpeg", nil, &shot)
		if err == nil && bytes.HasPrefix(shot, []byte{0xff, 0xd8, 0xff}) && len(shot) > 4096 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("screenshot: %v, %d bytes", err, len(shot))
		}
		time.Sleep(3 * time.Second)
	}
	t.Logf("screenshot of display 0: %d bytes", len(shot))

	frames, keyframes, notice := readVideo(t, c, id, 15*time.Second)
	if notice.Width == 0 || notice.Codec == "" || keyframes == 0 {
		t.Fatalf("video: notice %+v, %d frames, %d keyframes", notice, frames, keyframes)
	}
	t.Logf("video of display 0: %s %dx%d, %d frames (%d keyframes) in 15 s", notice.Codec, notice.Width, notice.Height, frames, keyframes)
}

type videoNotice struct {
	Type   string `json:"type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Codec  string `json:"codec"`
}

func readVideo(t *testing.T, c *client, id string, d time.Duration) (frames, keyframes int, notice videoNotice) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, c.wsURL("/api/v1/devices/"+id+"/displays/0/video?maxSize=720&maxFps=30"), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.token}},
	})
	if err != nil {
		t.Fatalf("video dial: %v", err)
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(16 << 20)
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return frames, keyframes, notice
		}
		if typ == websocket.MessageText {
			var n videoNotice
			if json.Unmarshal(b, &n) == nil && n.Type == "video" {
				notice = n
			}
			continue
		}
		if len(b) > 9 {
			frames++
			if b[0] == 1 {
				keyframes++
			}
		}
	}
}
