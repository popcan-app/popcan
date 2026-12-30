package app

import (
	"context"
	"regexp"

	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/release"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/speech"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/speech/local"
	"github.com/popcan-app/popcan/internal/speech/local/engine"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/upkeep"
)

// wireVoice gives the panel speech through the roles stt and tts, and Popcan's own speech where it can run containers.
func (a *App) wireVoice(ctx context.Context) error {
	ag := &a.Agents
	v := speech.New(speech.Deps{AI: ag.Models, Roles: ag.Models, Settings: a.Settings, Usage: a.Store.Q, Hide: a.hideText, Uses: speechUses{a}, Spare: spareCores})
	a.speech = v
	if a.Surfaces.Calls != nil {
		a.Surfaces.Calls.SetSpeaker(v)
	}
	speech.Register(a.API, v)
	dir := a.Config.Path("speech")
	o := local.Options{
		Q: a.Store.Q, Dir: dir, Releases: voiceSourceOf(Version), Log: a.Log,
		Fixed: func(ctx context.Context) bool { return a.Settings.Get(ctx, "voice.versions") == "fixed" },
	}
	var e *engine.Engine
	if a.Settings.Get(ctx, "devices.provider") != "fake" {
		owner, err := a.engineOwner(ctx)
		if err != nil {
			return err
		}
		used, trial := local.Sockets(dir)
		e = engine.New(engine.Options{Containers: docker.NewVoice(owner, a.engineConfig()), Sockets: used, Trial: trial, Log: a.Log})
		o.Programs = e
	}
	m, err := local.Open(ctx, o)
	if err != nil {
		return err
	}
	if e != nil {
		ag.Models.Speech(e.Speech(m))
	}
	a.localSpeech = m
	a.closers = append(a.closers, func() error { m.Close(); return nil })
	local.Register(a.API, m)
	speech.RegisterPlace(a.API, v, m, func() { a.Stats.Mark(stats.UsedDeviceSpeech) })
	a.background(ctx, m.Run)
	return nil
}

const (
	coresForWords = 4
	// quietCPU is the share of the last ten seconds in which something waited for a processor, in percent.
	quietCPU = 5
)

func spareCores() bool {
	p, ok := hostProbe.Pressure()
	return ok && p.CPU < quietCPU && hostProbe.Host().CPUs >= coresForWords
}

// speechUses is the consent for what may be written down besides the chat.
type speechUses struct{ a *App }

func (u speechUses) MayPhone(ctx context.Context) bool {
	return u.a.Settings.Bool(ctx, "a11y.captions")
}

func (u speechUses) MayCall(ctx context.Context) bool {
	return u.a.Surfaces.Calls != nil && u.a.Surfaces.Calls.MayCall(ctx)
}

func (u speechUses) CallEars(ctx context.Context, session string) (hear.Transcriber, error) {
	if u.a.Surfaces.Calls == nil {
		return nil, hear.ErrConsent
	}
	return u.a.Surfaces.Calls.CallEars(ctx, session)
}

const voiceSource = "ghcr.io/popcan-app/voice"

var voiceTag = regexp.MustCompile(`^[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)

// voiceSourceOf keeps a release at the program it was tried with. Every other server goes to the newest one.
func voiceSourceOf(version string) local.Releases {
	if release.Is(version) {
		return triedVoice{}
	}
	return voiceReleases{serverapps.NewRegistry()}
}

type triedVoice struct{}

func (triedVoice) Newest(context.Context) (version, image string, err error) {
	if version, image = local.Shipped(); version == "" {
		err = local.ErrSource
	}
	return version, image, err
}

type voiceRegistry interface {
	Tags(ctx context.Context, i spec.Image) ([]string, error)
	Digest(ctx context.Context, i spec.Image) (string, error)
}

// voiceReleases knows the published versions of the program from its registry. An image is named by its digest.
type voiceReleases struct{ r voiceRegistry }

func (v voiceReleases) Newest(ctx context.Context) (version, image string, err error) {
	tags, err := v.r.Tags(ctx, spec.Image{Source: voiceSource})
	if err != nil {
		return "", "", err
	}
	for _, t := range tags {
		if voiceTag.MatchString(t) && (version == "" || local.Newer(t, version)) {
			version = t
		}
	}
	if version == "" {
		return "", "", local.ErrSource
	}
	digest, err := v.r.Digest(ctx, spec.Image{Source: voiceSource, Tag: version})
	if err != nil {
		return "", "", err
	}
	return version, voiceSource + "@" + digest, nil
}

func (a *App) upkeepSpeech(ctx context.Context) (upkeep.Outcome, error) {
	if a.localSpeech == nil {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	began, err := a.localSpeech.Night(ctx)
	if err != nil {
		return upkeep.Outcome{}, err
	}
	if !began {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	return upkeep.Outcome{Count: 1}, nil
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
