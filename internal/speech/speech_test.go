package speech_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/models"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/speech"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/usage"
)

// own is Popcan's own speech, as the router sees it.
type own struct {
	off      bool
	heard    int
	language string
	early    atomic.Int32
	// words lets it give words while somebody speaks.
	words bool

	mu   sync.Mutex
	said []ai.SpeechCall
	// refuse is a word the voice cannot read; slow holds each sentence until something comes or the caller leaves.
	refuse string
	slow   chan struct{}
	left   chan struct{}
}

func (o *own) Ready(context.Context, ai.Role) bool { return !o.off }

func (o *own) Transcribe(_ context.Context, r ai.AudioCall) (string, error) {
	pcm, rate, err := audio.DecodeWAV(r.Audio, ai.MaxAudio)
	if err != nil || rate != hear.Rate {
		return "", ai.ErrRejected
	}
	o.heard, o.language = o.heard+len(pcm), r.Language
	return "tap send", nil
}

func (o *own) Listen(_ context.Context, _ string, partial func(string)) (ai.Listening, error) {
	o.early.Add(1)
	if !o.words {
		return nil, ai.ErrFailed
	}
	return &live{partial: partial}, nil
}

type live struct {
	partial func(string)
	once    sync.Once
}

func (l *live) Audio([]int16) { l.once.Do(func() { l.partial("tap") }) }

func (*live) End(context.Context) (string, error) { return "tap live", nil }

func (*live) Close() {}

func (o *own) Speak(ctx context.Context, r ai.SpeechCall) (ai.Audio, error) {
	o.mu.Lock()
	o.said = append(o.said, r)
	refuse := o.refuse
	o.mu.Unlock()
	if o.slow != nil {
		select {
		case <-o.slow:
		case <-ctx.Done():
			close(o.left)
			return ai.Audio{}, ctx.Err()
		}
	}
	if refuse != "" && strings.Contains(r.Text, refuse) {
		return ai.Audio{}, ai.ErrRejected
	}
	return ai.Audio{Format: "wav", Data: audio.EncodedAt(24000, make([]int16, 2400)), Language: "lt"}, nil
}

func (o *own) spoken() []ai.SpeechCall {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.said)
}

type bench struct {
	env    *apitest.Env
	set    *settings.Store
	agent  *agent.Service
	router *models.Router
	voice  *speech.Service
	own    *own
	uses   uses
	spare  atomic.Bool
}

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{env: apitest.New(t), own: &own{off: true}}
	clock := time.Now
	q := b.env.Store.Q
	b.set = settings.New(q, clock, settings.Builtin)
	use := usage.New(q, clock, time.UTC)
	b.agent = agent.New(agent.Deps{
		Q: q, Usage: use, Now: clock, Secrets: memory.New(),
		Settings:  func(context.Context) agent.Settings { return agent.Settings{} },
		Providers: models.Providers,
	})
	t.Cleanup(func() { _ = b.agent.Close() })
	b.router = models.New(models.Deps{
		Q: q, Usage: use, Now: clock,
		Consent: func(context.Context) bool { return false },
		Budget:  func(context.Context) int64 { return 0 },
	})
	b.router.Connect(b.agent)
	b.voice = speech.New(speech.Deps{AI: b.router, Roles: b.router, Settings: b.set, Uses: &b.uses, Spare: b.spare.Load})
	b.router.Speech(b.own)
	return b
}

func voice(ms int) []int16 {
	out := make([]int16, ms*hear.Rate/1000)
	for i := range out {
		out[i] = int16(7000 * math.Sin(2*math.Pi*200*float64(i)/hear.Rate) * (0.6 + 0.4*math.Sin(2*math.Pi*4*float64(i)/hear.Rate)))
	}
	return out
}

func TestOurOwnSpeechWorksWhileNoModelHasTheRole(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	if st, err := b.voice.Status(ctx); err != nil || st.Listen.Ready || st.Listen.Problem != "unset" || st.Listen.Installed {
		t.Fatalf("%+v %v", st, err)
	}
	b.own.off = false
	st, err := b.voice.Status(ctx)
	if err != nil || !st.Listen.Ready || !st.Speak.Ready || !st.Listen.Local || !st.Listen.Installed || !st.Speak.Installed || st.Cloud {
		t.Fatalf("%+v %v", st, err)
	}
	if text, err := b.voice.Transcribe(ctx, voice(500)); err != nil || text != "tap send" || b.own.language != "" {
		t.Fatal(text, err, b.own.language)
	}
}

func TestAudioStaysHomeUnlessTheOwnerSaysSo(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	c, err := b.agent.Connect(ctx, agent.NewConnection{Name: "Cloud", Provider: agent.ProviderOpenAI, Model: "whisper-1", APIKey: "sk-test-not-real", Aside: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.router.Assign(ctx, ai.STT, c.ID, ""); err != nil {
		t.Fatal(err)
	}
	st, _ := b.voice.Status(ctx)
	if st.Listen.Ready || st.Listen.Problem != "cloud" || st.Listen.Local || st.Listen.Address != "api.openai.com" {
		t.Fatalf("%+v", st.Listen)
	}
	if _, err := b.voice.Transcribe(ctx, voice(300)); !errors.Is(err, speech.ErrCloud) {
		t.Fatal(err)
	}
	b.own.off = false
	if _, err := b.voice.Transcribe(ctx, voice(300)); !errors.Is(err, speech.ErrCloud) || b.own.heard != 0 {
		t.Fatal("a model the owner chose was passed over", err)
	}
	b.own.off = true
	if err := b.set.Set(ctx, "voice.cloud", "true"); err != nil {
		t.Fatal(err)
	}
	if st, _ := b.voice.Status(ctx); !st.Listen.Ready || !st.Cloud {
		t.Fatalf("%+v", st)
	}
	if _, err := b.voice.SpeakPCM(ctx, "hello", 16000); !errors.Is(err, speech.ErrUnset) {
		t.Fatal(err)
	}
}

func TestSpokenTextComesBackAsSamples(t *testing.T) {
	b := newBench(t)
	b.own.off = false
	ctx := t.Context()
	pcm, err := b.voice.SpeakPCM(ctx, "hello", 48000)
	if err != nil || len(pcm) != 4800 {
		t.Fatalf("%d %v", len(pcm), err)
	}
	if _, err := b.voice.SpeakPCM(ctx, "", 8000); !errors.Is(err, speech.ErrEmpty) {
		t.Fatal(err)
	}
	if _, err := b.voice.Captioner().Transcribe(ctx, voice(2000)); err != nil {
		t.Fatal(err)
	}
	if st, _ := b.voice.Status(ctx); st.CaptionSeconds != 2 {
		t.Fatalf("%+v", st)
	}
}

func TestCaptionsAskForNoLiveWords(t *testing.T) {
	b := newBench(t)
	b.own.off = false
	said := make(chan hear.Out, 64)
	s := hear.NewCaptions(t.Context(), b.voice.Captioner(), func(o hear.Out) { said <- o })
	defer s.Close()
	pcm := slices.Concat(make([]int16, hear.Rate/2), voice(1000), make([]int16, hear.Rate))
	for f := range slices.Chunk(pcm, hear.Rate/10) {
		buf := make([]byte, 2*len(f))
		for i, v := range f {
			binary.LittleEndian.PutUint16(buf[2*i:], uint16(v))
		}
		s.Audio(buf)
	}
	for o := range said {
		if o.Type == "partial" {
			t.Fatal("words came while somebody spoke")
		}
		if o.Type == "transcript" {
			break
		}
	}
	if n := b.own.early.Load(); n != 0 {
		t.Fatalf("%d phrases were asked for live words", n)
	}
}

func TestTheAPIIsTheOwners(t *testing.T) {
	b := newBench(t)
	speech.Register(b.env.API, b.voice)
	b.env.Start()
	if code, _ := b.env.Do(http.MethodGet, "/api/v1/voice", ""); code != http.StatusUnauthorized {
		t.Fatal(code)
	}
	b.env.Owner()
	b.own.off = false
	code, body := b.env.Do(http.MethodGet, "/api/v1/voice", "")
	if code != http.StatusOK || !strings.Contains(body, `"installed":true`) {
		t.Fatal(code, body)
	}
	ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(b.env.Server.URL, "http")+"/api/v1/voice/listen", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + b.env.Token}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	read := func(want string) map[string]any {
		t.Helper()
		for {
			_, raw, err := ws.Read(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			if m["type"] == want {
				return m
			}
		}
	}
	if m := read("ready"); m["endOfSpeechMs"] != float64(700) || m["rate"] != float64(hear.Rate) {
		t.Fatal(m)
	}
	_ = ws.Write(t.Context(), websocket.MessageText, []byte(`{"type":"start","phrase":9,"use":"chat"}`))
	pcm := voice(600)
	buf := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(buf[2*i:], uint16(v))
	}
	for i := 0; i < len(buf); i += 3200 {
		_ = ws.Write(t.Context(), websocket.MessageBinary, buf[i:min(i+3200, len(buf))])
	}
	_ = ws.Write(t.Context(), websocket.MessageText, []byte(`{"type":"end"}`))
	if m := read("transcript"); m["text"] != "tap send" || m["phrase"] != float64(9) {
		t.Fatal(m)
	}
}
