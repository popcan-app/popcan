package devicesapi

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/speech/hear"
)

type fakeVoice struct {
	mu   sync.Mutex
	on   bool
	said []string
	err  error
}

func (v *fakeVoice) Captioning(context.Context) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.on
}

func (v *fakeVoice) Captioner() hear.Transcriber { return v }

func (v *fakeVoice) Transcribe(context.Context, []int16) (string, error) {
	return "the bus is late", nil
}

func (v *fakeVoice) SpeakPCM(_ context.Context, text string, rate int) ([]int16, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.said = append(v.said, text)
	return make([]int16, rate/10), v.err
}

func spoken() []byte {
	n := 1500 * hear.Rate / 1000
	b := make([]byte, 0, 4*n)
	for i := range 2 * n {
		v := 0.0
		if i >= n/2 && i < n {
			v = 8000 * (0.6 + 0.4*math.Sin(2*math.Pi*4*float64(i)/hear.Rate)) * math.Sin(2*math.Pi*180*float64(i)/hear.Rate)
		}
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(v)))
	}
	return b
}

func TestCaptionsWriteDownWhatThePhonePlays(t *testing.T) {
	t.Parallel()
	v := &fakeVoice{}
	e := newEnvWith(t, Options{MaxStreams: 4, Voice: v})
	e.p.SetInitial(func() deviceapitest.State {
		s := deviceapitest.Default()
		s.Features = append(s.Features, deviceapi.FeatureAudioOut)
		s.AudioPCM = spoken()
		s.Tasks = []deviceapi.Task{{TaskID: 2, Display: 0, Package: "com.example.notes"}}
		return s
	})
	e.running()
	e.connected()
	hdr := http.Header{"Authorization": {"Bearer " + e.Token}}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	read := func(ws *websocket.Conn, typ string) hear.Out {
		t.Helper()
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for %s: %v", typ, err)
			}
			var o hear.Out
			if json.Unmarshal(b, &o) == nil && o.Type == typ {
				return o
			}
		}
	}
	ws, err := dialStream(t, e, "/api/v1/device/captions", hdr)
	if err != nil {
		t.Fatal(err)
	}
	if o := read(ws, "error"); o.Code != "off" {
		t.Fatalf("%+v", o)
	}
	v.mu.Lock()
	v.on = true
	v.mu.Unlock()
	ws, err = dialStream(t, e, "/api/v1/device/captions", hdr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	read(ws, "ready")
	second, err := dialStream(t, e, "/api/v1/device/captions", hdr)
	if err != nil {
		t.Fatal(err)
	}
	if o := read(second, "error"); o.Code != "busy" {
		t.Fatalf("a second stream: %+v", o)
	}
	if o := read(ws, "transcript"); o.Text != "the bus is late" || o.App != "Notes" {
		t.Fatalf("%+v", o)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "writer", []string{"devices.write"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dialStream(t, e, "/api/v1/device/captions", http.Header{"Authorization": {"Bearer " + tok}}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("a token heard the phone: %v", err)
	}
}

func TestTypedTextIsSaidIntoTheMicrophone(t *testing.T) {
	t.Parallel()
	v := &fakeVoice{}
	e := newEnvWith(t, Options{MaxStreams: 4, Voice: v})
	withFeatures(e, deviceapi.FeatureMicrophone)
	id := e.running()
	e.connected()
	var out SaidOut
	e.json(http.MethodPost, "/api/v1/device/microphone/say", `{"text":"I am deaf, please text me"}`, http.StatusOK, &out)
	if out.Seconds < 0.29 || out.Seconds > 0.31 {
		t.Fatal(out)
	}
	want := 2 * (deviceapi.MicrophoneRate/10 + sayTail)
	deadline := time.Now().Add(5 * time.Second)
	for e.p.Device(id).State().MicrophoneBytes < want {
		if time.Now().After(deadline) {
			t.Fatal("the phone heard", e.p.Device(id).State().MicrophoneBytes)
		}
		time.Sleep(time.Millisecond)
	}
	ws, err := dialStream(t, e, "/api/v1/device/microphone", http.Header{"Authorization": {"Bearer " + e.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	if _, _, err := ws.Read(t.Context()); err != nil {
		t.Fatal(err)
	}
	done := make(chan SaidOut)
	go func() {
		var o SaidOut
		e.json(http.MethodPost, "/api/v1/device/microphone/say", `{"text":"yes"}`, http.StatusOK, &o)
		done <- o
	}()
	for {
		select {
		case <-done:
			if e.h.said.left() != 0 {
				t.Fatal("said before the sound went out")
			}
			return
		case <-time.After(5 * time.Second):
			t.Fatal("the panel's microphone never took the sound")
		default:
		}
		if err := ws.Write(t.Context(), websocket.MessageBinary, make([]byte, 1920)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSayingIsMixedIntoThePanelsSound(t *testing.T) {
	t.Parallel()
	var s saying
	s.open(true)
	s.queue = []int16{100, 32000}
	in := make([]byte, 6)
	binary.LittleEndian.PutUint16(in[2:], uint16(int16(1000)))
	binary.LittleEndian.PutUint16(in[4:], 7)
	out := s.mix(in)
	if int16(binary.LittleEndian.Uint16(out)) != 100 || int16(binary.LittleEndian.Uint16(out[2:])) != 32767 || int16(binary.LittleEndian.Uint16(out[4:])) != 7 || s.left() != 0 {
		t.Fatal(out)
	}
	s.open(false)
	if s.left() != 0 {
		t.Fatal("a closed microphone kept the queue")
	}
}

func (s *saying) left() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}
