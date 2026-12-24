package devicesapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestMicrophone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withFeatures(e, deviceapi.FeatureMicrophone)
	id := e.running()
	e.connected()
	ws, err := dialStream(t, e, "/api/v1/device/microphone", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	ctx := t.Context()
	_, b, err := ws.Read(ctx)
	var n streamNotice
	if err != nil || json.Unmarshal(b, &n) != nil || n.Type != "microphone" {
		t.Fatalf("%s %v", b, err)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if _, b, err = ws.Read(ctx); err != nil || json.Unmarshal(b, &n) != nil || n.Code != "bad_input" {
		t.Fatalf("an odd chunk: %s %v", b, err)
	}
	for range 3 {
		if err := ws.Write(ctx, websocket.MessageBinary, make([]byte, 1920)); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for e.p.Device(id).State().MicrophoneBytes < 3*1920 {
		if time.Now().After(deadline) {
			t.Fatal("the sound did not reach the phone", e.p.Device(id).State().MicrophoneBytes)
		}
		time.Sleep(time.Millisecond)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, make([]byte, deviceapi.MaxMicrophoneChunk+2)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.Read(ctx); err == nil {
		t.Fatal("an oversized chunk kept the microphone open")
	}
}

func TestMicrophoneRefusals(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	e.connected()
	ws, err := dialStream(t, e, "/api/v1/device/microphone", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := ws.Read(t.Context())
	var n streamNotice
	if err != nil || json.Unmarshal(b, &n) != nil || n.Code != "unsupported" {
		t.Fatalf("without the microphone feature: %s %v", b, err)
	}
	_ = ws.CloseNow()
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "writer", []string{"devices.write"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dialStream(t, e, "/api/v1/device/microphone", http.Header{"Authorization": {"Bearer " + tok}}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("an API token spoke into the phone: %v", err)
	}
}

func TestDictation(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.running()
	e.connected()
	for _, step := range []struct{ body, want string }{
		{`{"action":"type","text":"hello"}`, "hello"},
		{`{"action":"type","text":" there "}`, "hello there"},
		{`{"action":"type","text":", friend"}`, "hello there, friend"},
		{`{"action":"deleteWord"}`, "hello there, "},
		{`{"action":"newLine"}`, "hello there, \n"},
		{`{"action":"type","text":"bye"}`, "hello there, \nbye"},
		{`{"action":"deleteWord"}`, "hello there, \n"},
		{`{"action":"deleteWord"}`, "hello "},
	} {
		e.json(http.MethodPost, "/api/v1/device/text/dictate", step.body, http.StatusNoContent, nil)
		if got := e.p.Device(id).State().Editor; got != step.want {
			t.Fatalf("%s: %q, want %q", step.body, got, step.want)
		}
	}
	e.json(http.MethodPost, "/api/v1/device/text/dictate", `{"action":"send"}`, http.StatusNoContent, nil)
	if e.p.Device(id).State().EditorActions != 1 {
		t.Fatal("send did not press the field's action")
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/device/text/dictate", `{"action":"type","text":"  "}`); code != http.StatusUnprocessableEntity {
		t.Fatal(code)
	}
}

func TestSpacedAndWordBefore(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ before, text, want string }{
		{"", "hi", "hi"},
		{"a", "b", " b"},
		{"a ", "b", "b"},
		{"a", ".", "."},
		{"(", "b", "b"},
		{"привет", "мир", " мир"},
	} {
		if got := spaced(c.before, c.text); got != c.want {
			t.Errorf("spaced(%q, %q) = %q", c.before, c.text, got)
		}
	}
	for _, c := range []struct {
		before string
		want   int
	}{{"", 0}, {"one two", 3}, {"one two  ", 5}, {"   ", 3}, {"мир", 3}} {
		if got := wordBefore(c.before); got != c.want {
			t.Errorf("wordBefore(%q) = %d", c.before, got)
		}
	}
}
