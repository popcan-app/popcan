package speech_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// speaches is a fake speech server with the routes Speaches has.
type speaches struct {
	mu        sync.Mutex
	downloads []string
	rate      uint32
	language  string
	voice     string
	model     string
	healthy   int
	hits      int
}

func (f *speaches) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits++
	switch {
	case r.URL.Path == "/health":
		if f.healthy > 0 {
			f.healthy--
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	case strings.HasPrefix(r.URL.Path, "/v1/models/") && r.Method == http.MethodPost:
		f.downloads = append(f.downloads, strings.TrimPrefix(r.URL.Path, "/v1/models/"))
		w.WriteHeader(http.StatusCreated)
	case r.URL.Path == "/v1/audio/transcriptions":
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		mr := multipart.NewReader(r.Body, params["boundary"])
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			switch p.FormName() {
			case "file":
				if len(b) > 28 && string(b[:4]) == "RIFF" {
					f.rate = binary.LittleEndian.Uint32(b[24:])
				}
			case "language":
				f.language = string(b)
			case "model":
				f.model = string(b)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"text": "tap send"})
	case r.URL.Path == "/v1/audio/speech":
		var q struct{ Voice, Model, Input string }
		_ = json.NewDecoder(r.Body).Decode(&q)
		f.voice, f.model = q.Voice, q.Model
		_, _ = w.Write(audio.EncodedAt(24000, make([]int16, 2400)))
	default:
		http.NotFound(w, r)
	}
}

type runtime struct {
	mu      sync.Mutex
	base    string
	exists  bool
	removed bool
	fail    error
}

func (r *runtime) Up(_ context.Context, image string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail != nil {
		return "", r.fail
	}
	if image != settings.VoiceImage {
		return "", errors.New("wrong image")
	}
	r.exists = true
	return r.base, nil
}

func (r *runtime) Present(context.Context) (bool, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exists, r.exists, nil
}

func (r *runtime) Remove(context.Context, bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.exists, r.removed = false, true
	return nil
}

type bench struct {
	env    *apitest.Env
	set    *settings.Store
	agent  *agent.Service
	router *models.Router
	voice  *speech.Service
	in     *speech.Installer
	fake   *speaches
	rt     *runtime
}

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{env: apitest.New(t), fake: &speaches{healthy: 2}}
	srv := httptest.NewServer(b.fake)
	t.Cleanup(srv.Close)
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
	b.voice = speech.New(speech.Deps{AI: b.router, Roles: b.router, Settings: b.set})
	b.rt = &runtime{base: srv.URL + "/v1"}
	b.in = b.voice.Installer(speech.InstallerDeps{Runtime: b.rt, Connections: b.agent, Wait: 5 * time.Second})
	return b
}

func (b *bench) installed(t *testing.T) {
	t.Helper()
	if err := b.in.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for b.in.State(t.Context()).State == speech.InstallRunning {
		if time.Now().After(deadline) {
			t.Fatal("the install did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := b.in.State(t.Context()); st.State != speech.InstallReady {
		t.Fatalf("%+v", st)
	}
}

func voice(ms int) []int16 {
	out := make([]int16, ms*hear.Rate/1000)
	for i := range out {
		out[i] = int16(7000 * math.Sin(2*math.Pi*200*float64(i)/hear.Rate) * (0.6 + 0.4*math.Sin(2*math.Pi*4*float64(i)/hear.Rate)))
	}
	return out
}

func TestInstallLocalVoice(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	if st := b.in.State(ctx); st.State != speech.InstallNone {
		t.Fatal(st)
	}
	b.installed(t)
	if strings.Join(b.fake.downloads, ",") != speech.LocalSTT+","+speech.LocalTTS {
		t.Fatal(b.fake.downloads)
	}
	st, err := b.voice.Status(ctx)
	if err != nil || !st.Listen.Ready || !st.Speak.Ready || !st.Listen.Local || !st.Listen.Installed || st.Listen.Model != speech.LocalSTT || st.Speak.Model != speech.LocalTTS {
		t.Fatalf("%+v %v", st, err)
	}
	conns, _ := b.agent.Connections(ctx)
	if len(conns) != 1 || conns[0].Default || conns[0].Provider != agent.ProviderCompatible {
		t.Fatalf("the voice connection became the agent's default: %+v", conns)
	}
	if b.set.Get(ctx, "voice.ttsVoice") != speech.LocalVoice {
		t.Fatal("no voice was picked")
	}

	text, err := b.voice.Transcribe(ctx, voice(500))
	if err != nil || text != "tap send" || b.fake.rate != hear.Rate || b.fake.language != "en" || b.fake.model != speech.LocalSTT {
		t.Fatal(text, err, b.fake.rate, b.fake.language)
	}
	a, err := b.voice.Speak(ctx, "Opening WhatsApp")
	if err != nil || a.Format != "wav" || b.fake.voice != speech.LocalVoice || b.fake.model != speech.LocalTTS {
		t.Fatal(a.Format, err, b.fake.voice)
	}

	b.rt.base = strings.Replace(b.rt.base, "127.0.0.1", "localhost", 1)
	if err := b.in.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if c, _ := b.agent.Connection(ctx, b.set.Get(ctx, "voice.connection")); c.BaseURL != b.rt.base {
		t.Fatal("the connection did not follow the server's new address", c.BaseURL)
	}
	b.installed(t)
	if conns, _ := b.agent.Connections(ctx); len(conns) != 1 {
		t.Fatal("a second install made a second connection")
	}

	if err := b.in.Remove(ctx, false); err != nil || !b.rt.removed {
		t.Fatal(err)
	}
	st, _ = b.voice.Status(ctx)
	if st.Listen.Problem != "unset" || st.Speak.Problem != "unset" || st.Install.State != speech.InstallNone || b.set.Get(ctx, "voice.connection") != "" {
		t.Fatalf("%+v", st)
	}
	if conns, _ := b.agent.Connections(ctx); len(conns) != 0 {
		t.Fatal("the connection stays")
	}
}

func TestAFailedInstallSaysWhere(t *testing.T) {
	b := newBench(t)
	b.rt.fail = errors.New("no docker")
	if err := b.in.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for b.in.State(t.Context()).State == speech.InstallRunning && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if st := b.in.State(t.Context()); st.State != speech.InstallFailed || st.Error != "server" {
		t.Fatalf("%+v", st)
	}
	none := speech.New(speech.Deps{AI: b.router, Roles: b.router, Settings: b.set}).Installer(speech.InstallerDeps{})
	if err := none.Start(t.Context()); !errors.Is(err, speech.ErrNoHost) || none.State(t.Context()).State != speech.InstallUnavailable {
		t.Fatal(err)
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
	if err := b.set.Set(ctx, "voice.cloud", "true"); err != nil {
		t.Fatal(err)
	}
	if st, _ := b.voice.Status(ctx); !st.Listen.Ready || !st.Cloud {
		t.Fatalf("%+v", st)
	}
	if _, err := b.voice.Speak(ctx, "hello"); !errors.Is(err, speech.ErrUnset) {
		t.Fatal(err)
	}
}

func TestSpokenTextComesBackAsSamples(t *testing.T) {
	b := newBench(t)
	b.installed(t)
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

func TestTheAPIIsTheOwners(t *testing.T) {
	b := newBench(t)
	speech.Register(b.env.API, b.voice)
	b.env.Start()
	if code, _ := b.env.Do(http.MethodGet, "/api/v1/voice", ""); code != http.StatusUnauthorized {
		t.Fatal(code)
	}
	b.env.Owner()
	if code, body := b.env.Do(http.MethodPost, "/api/v1/voice/speak", `{"text":"hi"}`); code != http.StatusConflict {
		t.Fatal(code, body)
	}
	if code, body := b.env.Do(http.MethodPost, "/api/v1/voice/local", ""); code != http.StatusOK || !strings.Contains(body, "installing") {
		t.Fatal(code, body)
	}
	deadline := time.Now().Add(10 * time.Second)
	for b.in.State(t.Context()).State == speech.InstallRunning && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	code, body := b.env.Do(http.MethodGet, "/api/v1/voice", "")
	if code != http.StatusOK || !strings.Contains(body, `"state":"ready"`) {
		t.Fatal(code, body)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, b.env.Server.URL+"/api/v1/voice/speak", strings.NewReader(`{"text":"hello"}`))
	req.Header.Set("Authorization", "Bearer "+b.env.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := b.env.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	wav, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "audio/wav" || ai.AudioFormat(wav) != "wav" {
		t.Fatal(res.StatusCode, res.Header.Get("Content-Type"))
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
	_ = ws.Write(t.Context(), websocket.MessageText, []byte(`{"type":"start","mode":"pushToTalk"}`))
	pcm := voice(600)
	buf := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(buf[2*i:], uint16(v))
	}
	for i := 0; i < len(buf); i += 3200 {
		_ = ws.Write(t.Context(), websocket.MessageBinary, buf[i:min(i+3200, len(buf))])
	}
	_ = ws.Write(t.Context(), websocket.MessageText, []byte(`{"type":"end"}`))
	if m := read("transcript"); m["text"] != "tap send" {
		t.Fatal(m)
	}

	if code, _ := b.env.Do(http.MethodDelete, "/api/v1/voice/local", ""); code != http.StatusOK {
		t.Fatal(code)
	}
}
