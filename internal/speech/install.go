package speech

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/modelhttp"
)

// The models "Install local voice" downloads: Whisper small for dictation and commands, int8 on the CPU, and Kokoro for
// speech, both under licences that allow it (MIT and Apache-2.0).
const (
	LocalSTT   = "Systran/faster-whisper-small"
	LocalTTS   = "speaches-ai/Kokoro-82M-v1.0-ONNX"
	LocalVoice = "af_heart"
	localName  = "Local voice"
)

const (
	InstallNone        = "none"
	InstallRunning     = "installing"
	InstallReady       = "ready"
	InstallStopped     = "stopped"
	InstallFailed      = "failed"
	InstallUnavailable = "unavailable"
)

var (
	ErrBusy    = errors.New("speech: the local voice is being installed")
	ErrNoHost  = errors.New("speech: this server cannot run containers")
	ErrNoLocal = errors.New("speech: the local voice is not installed")
)

// Runtime runs the speech server: in production a container of the Speaches image next to Popcan.
type Runtime interface {
	// Up makes sure the server runs and answers with its base address for the OpenAI-compatible API.
	Up(ctx context.Context, image string) (string, error)
	// Present says whether the server exists and runs.
	Present(ctx context.Context) (exists, running bool, err error)
	Remove(ctx context.Context, models bool) error
}

// Connections is the part of the agent's connections the installer needs.
type Connections interface {
	Connect(ctx context.Context, n agent.NewConnection) (agent.ModelConnection, error)
	Connection(ctx context.Context, id string) (agent.ModelConnection, error)
	SetBaseURL(ctx context.Context, id, base string) (agent.ModelConnection, error)
	Disconnect(ctx context.Context, id string, dropSignIn bool) error
}

// Install is where installing the local voice stands.
type Install struct {
	State string `json:"state" enum:"none,installing,ready,stopped,failed,unavailable" doc:"unavailable: this server cannot run containers"`
	Step  string `json:"step,omitempty" enum:"server,start,models,connect" doc:"While installing: the image and container, waiting for it to answer, downloading the models, giving it the roles"`
	Error string `json:"error,omitempty" enum:"server,start,models,connect" doc:"The step that failed"`
}

type InstallerDeps struct {
	Runtime     Runtime
	Connections Connections
	Log         *slog.Logger
	// Client reaches the speech server; nil uses modelhttp's client for its address.
	Client func(base string) *http.Client
	// Wait is how long the server may take to answer after it starts.
	Wait time.Duration
}

// Installer runs "Install local voice": a speech server next to Popcan, a keyless connection to it that never
// becomes the agent's default, and the roles stt and tts on that connection.
type Installer struct {
	s *Service
	d InstallerDeps

	mu      sync.Mutex
	running bool
	step    string
	failed  string
}

// Installer joins voice to the runtime that runs its server. A nil runtime means the server cannot run containers.
func (s *Service) Installer(d InstallerDeps) *Installer {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Client == nil {
		d.Client = func(base string) *http.Client { return modelhttp.New(base, 30*time.Minute) }
	}
	if d.Wait == 0 {
		d.Wait = 3 * time.Minute
	}
	in := &Installer{s: s, d: d}
	s.install = in
	return in
}

func (in *Installer) State(ctx context.Context) Install {
	if in.d.Runtime == nil {
		return Install{State: InstallUnavailable}
	}
	in.mu.Lock()
	running, step, failed := in.running, in.step, in.failed
	in.mu.Unlock()
	switch {
	case running:
		return Install{State: InstallRunning, Step: step}
	case failed != "":
		return Install{State: InstallFailed, Error: failed}
	}
	if in.s.d.Settings.Get(ctx, "voice.connection") == "" {
		return Install{State: InstallNone}
	}
	exists, up, err := in.d.Runtime.Present(ctx)
	switch {
	case err != nil:
		return Install{State: InstallUnavailable}
	case !exists:
		return Install{State: InstallNone}
	case !up:
		return Install{State: InstallStopped}
	}
	return Install{State: InstallReady}
}

func (in *Installer) at(step string) {
	in.mu.Lock()
	in.step = step
	in.mu.Unlock()
}

// Start installs in the background; the owner follows it through State.
func (in *Installer) Start(ctx context.Context) error {
	if in.d.Runtime == nil {
		return ErrNoHost
	}
	in.mu.Lock()
	if in.running {
		in.mu.Unlock()
		return ErrBusy
	}
	in.running, in.failed, in.step = true, "", "server"
	in.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Hour)
		defer cancel()
		step, err := in.run(ctx)
		in.mu.Lock()
		in.running, in.step = false, ""
		if err != nil {
			in.failed = step
		}
		in.mu.Unlock()
		if err != nil {
			in.d.Log.Warn("voice: install failed", "step", step, "err", err)
		}
	}()
	return nil
}

func (in *Installer) run(ctx context.Context) (string, error) {
	base, err := in.d.Runtime.Up(ctx, in.s.d.Settings.Get(ctx, "voice.image"))
	if err != nil {
		return "server", err
	}
	in.at("start")
	c := in.d.Client(base)
	if err := in.healthy(ctx, c, base); err != nil {
		return "start", err
	}
	in.at("models")
	for _, m := range []string{LocalSTT, LocalTTS} {
		if err := in.download(ctx, c, base, m); err != nil {
			return "models", err
		}
	}
	in.at("connect")
	id, err := in.connect(ctx, base)
	if err != nil {
		return "connect", err
	}
	for role, model := range map[ai.Role]string{ai.STT: LocalSTT, ai.TTS: LocalTTS} {
		if _, err := in.s.d.Roles.Assign(ctx, role, id, model); err != nil {
			return "connect", err
		}
	}
	if in.s.d.Settings.Get(ctx, "voice.ttsVoice") == "" {
		if err := in.s.d.Settings.Set(ctx, "voice.ttsVoice", LocalVoice); err != nil {
			return "connect", err
		}
	}
	return "", nil
}

// root is the server's own address, where /health is, from the base of its API.
func root(base string) string { return strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1") }

func (in *Installer) healthy(ctx context.Context, c *http.Client, base string) error {
	ctx, cancel := context.WithTimeout(ctx, in.d.Wait)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, root(base)+"/health", nil)
		if err != nil {
			return err
		}
		if res, err := c.Do(req); err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(time.Second, in.d.Wait/20)):
		}
	}
}

// download asks the server for a model it keeps in its cache; one it has already is fine too.
func (in *Installer) download(ctx context.Context, c *http.Client, base, model string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/models/"+model, bytes.NewReader(nil))
	if err != nil {
		return err
	}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode != http.StatusConflict {
		return ErrFailed
	}
	return nil
}

// connect keeps one connection to the server: the one it made before, moved to the new address when the container
// got another, or a new one that never becomes the agent's default.
func (in *Installer) connect(ctx context.Context, base string) (string, error) {
	if id := in.s.d.Settings.Get(ctx, "voice.connection"); id != "" {
		c, err := in.d.Connections.Connection(ctx, id)
		switch {
		case err == nil && c.BaseURL == base:
			return id, nil
		case err == nil:
			if _, err := in.d.Connections.SetBaseURL(ctx, id, base); err != nil {
				return "", err
			}
			return id, nil
		case !errors.Is(err, agent.ErrConnNotFound):
			return "", err
		}
	}
	c, err := in.d.Connections.Connect(ctx, agent.NewConnection{Name: localName, Provider: agent.ProviderCompatible, Model: LocalSTT, BaseURL: base, Aside: true})
	if err != nil {
		return "", err
	}
	if err := in.s.d.Settings.Set(ctx, "voice.connection", c.ID); err != nil {
		_ = in.d.Connections.Disconnect(ctx, c.ID, false)
		return "", err
	}
	return c.ID, nil
}

// Resume brings an installed speech server back after Popcan started and follows its address.
func (in *Installer) Resume(ctx context.Context) error {
	id := in.s.d.Settings.Get(ctx, "voice.connection")
	if in.d.Runtime == nil || id == "" {
		return nil
	}
	exists, _, err := in.d.Runtime.Present(ctx)
	if err != nil || !exists {
		return err
	}
	base, err := in.d.Runtime.Up(ctx, in.s.d.Settings.Get(ctx, "voice.image"))
	if err != nil {
		return err
	}
	c, err := in.d.Connections.Connection(ctx, id)
	if err != nil || c.BaseURL == base {
		return err
	}
	_, err = in.d.Connections.SetBaseURL(ctx, id, base)
	return err
}

// Remove takes the speech server, its connection and the roles it had away; the downloaded models stay unless models.
func (in *Installer) Remove(ctx context.Context, models bool) error {
	if in.d.Runtime == nil {
		return ErrNoHost
	}
	in.mu.Lock()
	if in.running {
		in.mu.Unlock()
		return ErrBusy
	}
	in.failed = ""
	in.mu.Unlock()
	if err := in.d.Runtime.Remove(ctx, models); err != nil {
		return err
	}
	id := in.s.d.Settings.Get(ctx, "voice.connection")
	if id == "" {
		return nil
	}
	roles, err := in.s.d.Roles.Roles(ctx)
	if err != nil {
		return err
	}
	for _, r := range roles {
		if (r.Role == ai.STT || r.Role == ai.TTS) && r.Connection == id {
			if _, err := in.s.d.Roles.Clear(ctx, r.Role); err != nil {
				return err
			}
		}
	}
	if err := in.d.Connections.Disconnect(ctx, id, false); err != nil && !errors.Is(err, agent.ErrConnNotFound) {
		return err
	}
	return in.s.d.Settings.Set(ctx, "voice.connection", "")
}
