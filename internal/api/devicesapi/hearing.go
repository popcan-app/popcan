package devicesapi

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	captionRead   = hear.Rate / 10 * 2
	maxCaption    = 2000
	sayChunk      = deviceapi.MicrophoneRate / 50
	sayTail       = deviceapi.MicrophoneRate / 5
	sayWait       = 3 * time.Minute
	sayDrainCheck = 20 * time.Millisecond
)

// Voice is the speech of the panel for the phone: captions of what it plays and typed text said into its microphone.
type Voice interface {
	// Captioning says whether the owner turned captions on (a11y.captions).
	Captioning(ctx context.Context) bool
	Captioner() hear.Transcriber
	SpeakPCM(ctx context.Context, text string, rate int) ([]int16, error)
}

// saying is the sound typed text became, on its way into the phone's microphone. While the panel's microphone is open it
// is mixed into what the panel sends, at the panel's pace; otherwise the say operation feeds the phone itself.
type saying struct {
	mu       sync.Mutex
	panel    bool
	speaking bool
	queue    []int16
}

func (s *saying) open(on bool) {
	s.mu.Lock()
	s.panel = on
	if !on {
		s.queue = nil
	}
	s.mu.Unlock()
}

// mix lays the next samples of the queue over one chunk of the panel's sound.
func (s *saying) mix(b []byte) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return b
	}
	n := min(len(b)/2, len(s.queue))
	out := make([]byte, len(b))
	copy(out, b)
	for i := range n {
		v := int32(int16(binary.LittleEndian.Uint16(b[2*i:]))) + int32(s.queue[i])
		binary.LittleEndian.PutUint16(out[2*i:], uint16(int16(max(min(v, 32767), -32768))))
	}
	s.queue = s.queue[n:]
	return out
}

func (s *saying) left() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

func (s *saying) start() (panel, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.speaking {
		return false, false
	}
	s.speaking = true
	return s.panel, true
}

func (s *saying) done() {
	s.mu.Lock()
	s.speaking, s.queue = false, nil
	s.mu.Unlock()
}

type SaidOut struct {
	Seconds float64 `json:"seconds" doc:"How long the phone's microphone heard the text"`
}

func sayErr(err error) error {
	switch {
	case errors.Is(err, hear.ErrUnset):
		return api.Coded(http.StatusConflict, "unset", "no model reads text aloud")
	case errors.Is(err, hear.ErrCloud):
		return api.Coded(http.StatusConflict, "cloud", "the model that reads text aloud is not on this server, and voice may not leave it")
	case errors.Is(err, hear.ErrEmpty), errors.Is(err, hear.ErrRefused):
		return api.Coded(http.StatusUnprocessableEntity, "refused", "the model could not read this text aloud")
	case errors.Is(err, context.DeadlineExceeded):
		return huma.Error504GatewayTimeout("the speech model did not answer in time")
	case errors.Is(err, hear.ErrFailed):
		return huma.Error502BadGateway(err.Error())
	}
	return Err(err)
}

func ownerOnly(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("this is for the owner's panel session")
	}
	return nil
}

func (h *Handler) registerHearing(s *api.Server) {
	api.Register(s, op("devices-microphone-say", http.MethodPost, "/api/v1/device/microphone/say", "Say typed text into the phone's microphone through the role tts (owner only)", scopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Text string `json:"text" minLength:"1" maxLength:"1000"`
			}
		},
		) (*struct{ Body SaidOut }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			if h.voice == nil {
				return nil, huma.Error501NotImplemented("voice is not available")
			}
			if !h.feature(ctx, deviceapi.FeatureMicrophone) {
				return nil, huma.Error501NotImplemented("the phone has no microphone feed")
			}
			ctx, cancel := context.WithTimeout(ctx, sayWait)
			defer cancel()
			panel, ok := h.said.start()
			if !ok {
				return nil, api.Coded(http.StatusConflict, "busy", "the phone's microphone is already saying something")
			}
			defer h.said.done()
			pcm, err := h.voice.SpeakPCM(ctx, in.Body.Text, deviceapi.MicrophoneRate)
			if err != nil {
				return nil, sayErr(err)
			}
			pcm = append(pcm, make([]int16, sayTail)...)
			out := &struct{ Body SaidOut }{Body: SaidOut{Seconds: float64(len(pcm)) / deviceapi.MicrophoneRate}}
			if panel && h.queueSaid(ctx, pcm) {
				return out, nil
			}
			if err := h.feedSaid(ctx, pcm); err != nil {
				return nil, Err(err)
			}
			return out, nil
		})
	s.Mux.Handle("GET /api/v1/device/captions", s.Raw(scopeWrite, h.captions))
}

// queueSaid hands the sound to the panel's open microphone and waits until it went out; false when the panel closed it
// first.
func (h *Handler) queueSaid(ctx context.Context, pcm []int16) bool {
	h.said.mu.Lock()
	if !h.said.panel {
		h.said.mu.Unlock()
		return false
	}
	h.said.queue = pcm
	h.said.mu.Unlock()
	t := time.NewTicker(sayDrainCheck)
	defer t.Stop()
	for {
		h.said.mu.Lock()
		left, open := len(h.said.queue), h.said.panel
		h.said.mu.Unlock()
		if left == 0 {
			return open
		}
		select {
		case <-ctx.Done():
			return true
		case <-t.C:
		}
	}
}

// feedSaid opens the phone's microphone for the sound alone and feeds it at real-time pace.
func (h *Handler) feedSaid(ctx context.Context, pcm []int16) error {
	h.m.Touch()
	_, release, err := h.m.Acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	octx, ocancel := context.WithTimeout(ctx, videoOpenWait)
	conn, err := h.m.Socket(octx, "microphone")
	if err != nil {
		ocancel()
		return err
	}
	mic, err := deviceapi.OpenMicrophone(octx, conn)
	ocancel()
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer mic.Close()
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	b := make([]byte, 2*sayChunk)
	for i := 0; i < len(pcm); i += sayChunk {
		part := pcm[i:min(i+sayChunk, len(pcm))]
		for j, v := range part {
			binary.LittleEndian.PutUint16(b[2*j:], uint16(v))
		}
		if err := mic.Write(b[:2*len(part)]); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// captions writes down what the phone plays, phrase by phrase, for the owner's panel. One stream at a time: it costs the
// role stt for as long as it runs.
func (h *Handler) captions(w http.ResponseWriter, r *http.Request) {
	if p, ok := api.PrincipalFrom(r.Context()); !ok || p.Kind != "owner" {
		http.Error(w, "captions are for the owner's panel session", http.StatusForbidden)
		return
	}
	if h.voice == nil {
		http.Error(w, "voice is not available", http.StatusNotImplemented)
		return
	}
	if !h.streams.try() {
		http.Error(w, "too many streams", http.StatusServiceUnavailable)
		return
	}
	defer h.streams.done()
	client, release, err := h.m.Acquire(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	defer release()
	defer h.m.Watch()()
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ctx := ws.CloseRead(r.Context())
	code := h.runCaptions(ctx, ws, client)
	if code != "" && ctx.Err() == nil {
		_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: code})
	}
	_ = ws.Close(websocket.StatusNormalClosure, code)
}

func (h *Handler) runCaptions(ctx context.Context, ws *websocket.Conn, c *deviceapi.Client) string {
	switch {
	case !h.voice.Captioning(ctx):
		return "off"
	case !c.Hello().Has(deviceapi.FeatureAudioOut):
		return "unsupported"
	case !h.captioning.CompareAndSwap(false, true):
		return "busy"
	}
	defer h.captioning.Store(false)
	octx, ocancel := context.WithTimeout(ctx, videoOpenWait)
	conn, err := h.m.Socket(octx, "audio")
	if err != nil {
		ocancel()
		if errors.Is(err, sidecar.ErrBusy) {
			return "busy"
		}
		return "failed"
	}
	a, err := deviceapi.OpenAudio(octx, conn, deviceapi.AudioRequest{Format: deviceapi.AudioPCM, SampleRate: hear.Rate, Channels: 1})
	ocancel()
	if err != nil {
		_ = conn.Close()
		if deviceapi.Code(err) == "busy" {
			return "busy"
		}
		return "failed"
	}
	defer a.Close()
	stop := context.AfterFunc(ctx, func() { _ = a.Close() })
	defer stop()
	top := &topApp{c: c}
	send := func(o hear.Out) {
		if o.Type == "transcript" {
			o.Text = cutText(o.Text, maxCaption)
			o.App = top.name(ctx)
		}
		b, err := json.Marshal(o)
		if err != nil {
			return
		}
		wctx, cancel := context.WithTimeout(ctx, frameWait)
		defer cancel()
		_ = ws.Write(wctx, websocket.MessageText, b)
	}
	sess := hear.NewCaptions(ctx, h.voice.Captioner(), send)
	defer sess.Close()
	buf := make([]byte, captionRead)
	for {
		if _, err := io.ReadFull(a, buf); err != nil {
			if ctx.Err() != nil {
				return ""
			}
			return "ended"
		}
		sess.Audio(buf)
	}
}

// topApp names the app on top of the main display, which is the best guess Android leaves at whose sound is heard.
type topApp struct {
	c      *deviceapi.Client
	mu     sync.Mutex
	labels map[string]string
	asked  time.Time
}

func (t *topApp) name(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	main := 0
	tasks, err := t.c.Tasks(ctx, &main)
	if err != nil {
		return ""
	}
	pkg := ""
	for _, k := range tasks {
		if k.Display == main && k.Package != "" {
			pkg = k.Package
			break
		}
	}
	if pkg == "" {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.labels[pkg]; !ok && time.Since(t.asked) > a11yLabelsEvery {
		t.asked = time.Now()
		if apps, err := t.c.Apps(ctx, true); err == nil {
			t.labels = make(map[string]string, len(apps))
			for _, a := range apps {
				t.labels[a.Package] = a.Label
			}
		}
	}
	if l := t.labels[pkg]; l != "" {
		return textcap.Line(l, 100)
	}
	return pkg
}

func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
