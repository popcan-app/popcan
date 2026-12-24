package devicesapi

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestEncodeAudio(t *testing.T) {
	t.Parallel()
	b := EncodeAudio(deviceapi.AudioPacket{PTS: 20 * time.Millisecond, Data: []byte{7}})
	if len(b) != AudioHeaderSize+1 || binary.BigEndian.Uint64(b) != 20_000 || b[AudioHeaderSize] != 7 {
		t.Fatal(b)
	}
	if b := EncodeAudio(deviceapi.AudioPacket{PTS: -time.Second}); binary.BigEndian.Uint64(b) != 0 {
		t.Fatal(b)
	}
}

func TestAudio(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withFeatures(e, deviceapi.FeatureAudioOut)
	e.running()
	e.connected()
	hdr := http.Header{"Authorization": {"Bearer " + e.Token}}
	ws, err := dialStream(t, e, "/api/v1/device/audio", hdr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	ctx := t.Context()
	typ, b, err := ws.Read(ctx)
	var n audioNotice
	if err != nil || typ != websocket.MessageText || json.Unmarshal(b, &n) != nil || n.Type != "audio" || n.Codec != "opus" || string(n.OpusHead) != string(deviceapitest.OpusHead) {
		t.Fatalf("notice %s %v", b, err)
	}
	last := int64(-1)
	for range 5 {
		typ, b, err := ws.Read(ctx)
		if err != nil || typ != websocket.MessageBinary || len(b) <= AudioHeaderSize {
			t.Fatalf("packet %v %v", b, err)
		}
		pts := int64(binary.BigEndian.Uint64(b))
		if pts <= last {
			t.Fatal("pts went back", pts, last)
		}
		last = pts
	}
}

func TestAudioRefusals(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	e.connected()
	hdr := http.Header{"Authorization": {"Bearer " + e.Token}}
	ws, err := dialStream(t, e, "/api/v1/device/audio", hdr)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := ws.Read(t.Context())
	var n streamNotice
	if err != nil || json.Unmarshal(b, &n) != nil || n.Code != "unsupported" {
		t.Fatalf("without audioOut: %s %v", b, err)
	}
	_ = ws.CloseNow()
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "reader", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dialStream(t, e, "/api/v1/device/audio", http.Header{"Authorization": {"Bearer " + tok}}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("read-only token: %v", err)
	}
}
