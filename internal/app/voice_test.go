package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/speech"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/store"
)

type loudspeaker struct{ said chan string }

func (loudspeaker) Ready(context.Context, ai.Role) bool { return true }

func (loudspeaker) Transcribe(context.Context, ai.AudioCall) (string, error) {
	return "", ai.ErrFailed
}

func (loudspeaker) Listen(context.Context, string, func(string)) (ai.Listening, error) {
	return nil, ai.ErrFailed
}

func (l loudspeaker) Speak(_ context.Context, r ai.SpeechCall) (ai.Audio, error) {
	l.said <- r.Text
	return ai.Audio{Format: "wav", Data: audio.EncodedAt(16000, make([]int16, 160))}, nil
}

// Neither half of a value is one the server knows, so it has to be found before the answer is cut into sentences.
func TestAValueIsNotReadAloudInHalves(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	const first, second = "Violet-harbour!", "Seven-lanterns-31"
	e.a.Surfaces.Secrets.Add(first+" "+second, time.Now().Add(time.Hour))
	l := loudspeaker{said: make(chan string, 8)}
	e.a.Agents.Models.Speech(l)
	ws, res, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(e.srv.URL, "http")+"/api/v1/voice/speak", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + e.owner}}})
	if res != nil && res.Body != nil {
		_ = res.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	text := "The new word for the door of the office is " + first + " " + second + " and it holds from Monday on."
	b, err := json.Marshal(speech.ReadIn{Type: "start", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.Write(t.Context(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
	for {
		typ, b, err := ws.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var o speech.ReadOut
		if typ == websocket.MessageText && json.Unmarshal(b, &o) == nil && o.Type != "sentence" {
			if o.Type != "end" {
				t.Fatalf("%+v", o)
			}
			break
		}
	}
	close(l.said)
	var all []string
	for s := range l.said {
		all = append(all, s)
	}
	if said := strings.Join(all, " "); !strings.Contains(said, "from Monday on") || strings.Contains(said, "Violet") || strings.Contains(said, "lanterns") {
		t.Fatalf("%q", all)
	}
}

func TestADeviceSaysOnceADayThatItWroteSpeechDown(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	do := func(method, path string) int {
		r, err := http.NewRequestWithContext(t.Context(), method, e.srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+e.owner)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	entries := func() (n int) {
		t.Helper()
		if err := e.a.Store.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM audit").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := entries()
	for range 3 {
		if c := do(http.MethodPost, "/api/v1/speech/place/used"); c != http.StatusNoContent {
			t.Fatal(c)
		}
	}
	if n := entries(); n != before {
		t.Fatalf("%d new entries in the list of activity", n-before)
	}
	if c := do(http.MethodGet, "/api/v1/speech/place"); c != http.StatusOK {
		t.Fatal(c)
	}
	if err := e.a.Stats.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	conn, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.DB.ExecContext(t.Context(), "ATTACH DATABASE '"+e.a.Config.Path(stats.File)+"' AS s"); err != nil {
		t.Fatal(err)
	}
	key, ok := ingest.Lookup(ingest.KeyUsedDeviceSpeech)
	if !ok {
		t.Fatal("the statistics do not know it")
	}
	var days int
	var yes int64
	if err := conn.DB.QueryRowContext(t.Context(), "SELECT count(*), max(total) FROM s.stats_totals WHERE name = ?", ingest.KeyUsedDeviceSpeech).Scan(&days, &yes); err != nil || days != 1 || key.Round(yes) != 1 {
		t.Fatal(days, yes, err)
	}
}
