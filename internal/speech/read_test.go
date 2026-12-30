package speech_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/speech"
)

var answer = []string{
	"The first sentence says what was done today.",
	"The second sentence says what is still open.",
	"The third sentence asks what should be next.",
	"The fourth sentence wishes a pleasant night.",
	"The fifth sentence is one nobody listens to.",
}

type reader struct {
	t  *testing.T
	ws *websocket.Conn
}

func reading(t *testing.T, b *bench, start any) reader {
	t.Helper()
	if b.env.Server == nil {
		speech.Register(b.env.API, b.voice)
		b.env.Start()
		b.env.Owner()
	}
	ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(b.env.Server.URL, "http")+"/api/v1/voice/speak", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + b.env.Token}}})
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(1 << 20)
	t.Cleanup(func() { _ = ws.CloseNow() })
	r := reader{t, ws}
	r.say(start)
	return r
}

func (r reader) say(v any) {
	r.t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.ws.Write(r.t.Context(), websocket.MessageText, raw); err != nil {
		r.t.Fatal(err)
	}
}

func (r reader) next() speech.ReadOut {
	r.t.Helper()
	var o speech.ReadOut
	_, raw, err := r.ws.Read(r.t.Context())
	if err != nil || json.Unmarshal(raw, &o) != nil {
		r.t.Fatal(err, string(raw))
	}
	if o.Type == "sentence" {
		if typ, sound, err := r.ws.Read(r.t.Context()); err != nil || typ != websocket.MessageBinary || ai.AudioFormat(sound) != "wav" {
			r.t.Fatal(typ, err)
		}
	}
	return o
}

func texts(said []ai.SpeechCall) (out []string) {
	for _, s := range said {
		out = append(out, s.Text)
	}
	return out
}

func start(text string) speech.ReadIn { return speech.ReadIn{Type: "start", Text: text} }

func played() speech.ReadIn { return speech.ReadIn{Type: "played"} }

func TestAnAnswerIsReadTwoSentencesAhead(t *testing.T) {
	b := newBench(t)
	b.own.off = false
	r := reading(t, b, start(strings.Join(answer, " ")))
	for n := 1; n <= 2; n++ {
		if o := r.next(); o.Type != "sentence" || o.N != n || o.Of != 5 || o.Mime != "audio/wav" || o.Language != "lt" {
			t.Fatalf("%+v", o)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if got := texts(b.own.spoken()); !slices.Equal(got, answer[:2]) {
		t.Fatalf("%q was made before anything was heard", got)
	}
	for n := 3; n <= 5; n++ {
		r.say(played())
		if o := r.next(); o.N != n {
			t.Fatalf("%+v", o)
		}
		if got := len(b.own.spoken()); got != n {
			t.Fatalf("%d sentences are made and %d were heard", got, n-2)
		}
	}
	if o := r.next(); o.Type != "end" {
		t.Fatalf("%+v", o)
	}
	said := b.own.spoken()
	if said[0].After != "" || said[1].After != "lt" {
		t.Fatalf("%+v", said)
	}
}

func TestStopEndsTheWork(t *testing.T) {
	b := newBench(t)
	b.own.off, b.own.slow, b.own.left = false, make(chan struct{}), make(chan struct{})
	r := reading(t, b, start(strings.Join(answer, " ")))
	b.own.slow <- struct{}{}
	if o := r.next(); o.N != 1 {
		t.Fatalf("%+v", o)
	}
	for range 500 {
		if len(b.own.spoken()) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = r.ws.CloseNow()
	select {
	case <-b.own.left:
	case <-time.After(5 * time.Second):
		t.Fatal("the work goes on after a stop")
	}
	time.Sleep(20 * time.Millisecond)
	if got := len(b.own.spoken()); got != 2 {
		t.Fatalf("%d sentences were begun", got)
	}
}

func TestABrokenLineGoesOnFromTheNextSentence(t *testing.T) {
	b := newBench(t)
	b.own.off = false
	text := strings.Join(answer, " ")
	r := reading(t, b, start(text))
	r.next()
	r.next()
	_ = r.ws.CloseNow()
	again := start(text)
	again.From, again.Waiting, again.Language = 3, 1, "lt"
	r = reading(t, b, again)
	if o := r.next(); o.N != 3 {
		t.Fatalf("%+v", o)
	}
	time.Sleep(50 * time.Millisecond)
	said := b.own.spoken()
	if !slices.Equal(texts(said), answer[:3]) || said[2].After != "lt" {
		t.Fatalf("%+v", said)
	}
	again.From, again.Waiting = 6, 0
	if o := reading(t, b, again).next(); o.Type != "end" {
		t.Fatalf("%+v", o)
	}
}

func TestASentenceTheVoiceCannotReadIsLeftOut(t *testing.T) {
	b := newBench(t)
	b.own.off, b.own.refuse = false, "second"
	r := reading(t, b, start(strings.Join(answer[:3], " ")))
	for _, n := range []int{1, 3} {
		if o := r.next(); o.N != n {
			t.Fatalf("%+v", o)
		}
	}
	if o := r.next(); o.Type != "end" {
		t.Fatalf("%+v", o)
	}
	b.own.mu.Lock()
	b.own.refuse = "sentence"
	b.own.mu.Unlock()
	if o := reading(t, b, start(strings.Join(answer, " "))).next(); o.Type != "error" || o.Code != "refused" {
		t.Fatalf("%+v", o)
	}
}

func TestReadingSaysWhyItCannot(t *testing.T) {
	b := newBench(t)
	if o := reading(t, b, start("hello there")).next(); o.Type != "error" || o.Code != "unset" {
		t.Fatalf("%+v", o)
	}
	b.own.off = false
	if o := reading(t, b, start("```\nonly code\n```")).next(); o.Type != "end" {
		t.Fatalf("%+v", o)
	}
	for _, bad := range []any{"start", played(), map[string]any{"type": "start", "text": 5}} {
		if o := reading(t, b, bad).next(); o.Type != "error" || o.Code != "bad_input" {
			t.Fatalf("%v: %+v", bad, o)
		}
	}
	if len(b.own.spoken()) != 0 {
		t.Fatal("something was made")
	}
}

func TestReadingIsTheOwners(t *testing.T) {
	b := newBench(t)
	speech.Register(b.env.API, b.voice)
	b.env.Start()
	if code, _ := b.env.Do(http.MethodGet, "/api/v1/voice/speak", ""); code != http.StatusUnauthorized {
		t.Fatal(code)
	}
}
