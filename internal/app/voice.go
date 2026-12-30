package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/speech"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/speech/local"
)

// voiceRuntime runs the local speech server as a container next to Popcan.
type voiceRuntime struct{ v *docker.Voice }

func (r voiceRuntime) Up(ctx context.Context, image string) (string, error) {
	return r.v.Up(ctx, image)
}

func (r voiceRuntime) Present(ctx context.Context) (bool, bool, error) {
	st, err := r.v.State(ctx)
	return st.Exists, st.Running, err
}

func (r voiceRuntime) Remove(ctx context.Context, models bool) error { return r.v.Remove(ctx, models) }

// wireVoice gives the panel speech through the roles stt and tts, and "Install local voice" where Popcan can run
// containers.
func (a *App) wireVoice(ctx context.Context) {
	ag := &a.Agents
	v := speech.New(speech.Deps{AI: ag.Models, Roles: ag.Models, Settings: a.Settings, Usage: a.Store.Q})
	a.speech = v
	if a.Surfaces.Calls != nil {
		a.Surfaces.Calls.SetSpeaker(v)
	}
	var rt speech.Runtime
	if a.Settings.Get(ctx, "devices.provider") != "fake" {
		rt = voiceRuntime{docker.NewVoice(a.engineConfig())}
	}
	in := v.Installer(speech.InstallerDeps{Runtime: rt, Connections: ag.Agent, Log: a.Log})
	speech.Register(a.API, v)
	local.Register(a.API, local.NotBuilt{})
	go func() {
		if err := in.Resume(ctx); err != nil {
			a.Log.Warn("voice: the local speech server did not come back", "err", err)
		}
	}()
}

// lateVoice is the phone's captions and typed speech before the models are wired: the device API is registered first.
type lateVoice struct{ a *App }

func (v lateVoice) Captioning(ctx context.Context) bool {
	return v.a.speech != nil && v.a.Settings.Bool(ctx, "a11y.captions")
}

func (v lateVoice) Captioner() hear.Transcriber {
	if s := v.a.speech; s != nil {
		return s.Captioner()
	}
	return unwired{}
}

func (v lateVoice) SpeakPCM(ctx context.Context, text string, rate int) ([]int16, error) {
	if s := v.a.speech; s != nil {
		return s.SpeakPCM(ctx, text, rate)
	}
	return nil, speech.ErrUnset
}

type unwired struct{}

func (unwired) Transcribe(context.Context, []int16) (string, error) { return "", speech.ErrUnset }
