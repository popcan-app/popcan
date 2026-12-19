// Package speech is the voice of the panel: what the owner says, through the role stt, as text, and replies through
// the role tts as sound.
package speech

import (
	"context"
	"errors"
	"slices"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/models"
	"github.com/popcan-app/popcan/internal/speech/hear"
)

const caller = "voice"

var (
	ErrUnset   = hear.ErrUnset
	ErrCloud   = hear.ErrCloud
	ErrEmpty   = hear.ErrEmpty
	ErrFailed  = hear.ErrFailed
	ErrRefused = hear.ErrRefused
)

// Settings is the part of the settings store voice reads and writes.
type Settings interface {
	Get(ctx context.Context, key string) string
	Set(ctx context.Context, key, value string) error
}

// Roles is the part of the router of models voice needs.
type Roles interface {
	Roles(ctx context.Context) ([]models.ModelRole, error)
	Assign(ctx context.Context, role ai.Role, connection, model string) (models.ModelRole, error)
	Clear(ctx context.Context, role ai.Role) (models.ModelRole, error)
}

type Deps struct {
	AI       ai.Service
	Roles    Roles
	Settings Settings
	// Usage keeps the captions' daily count; nil keeps it in memory.
	Usage Usage
}

// Service turns what the owner says into text and text into sound, through the roles stt and tts. Popcan is the
// caller: the owner's word for voice is voice.cloud, asked before every request, so audio leaves the server only
// when the owner said so.
type Service struct {
	d         Deps
	install   *Installer
	captioned minutes
}

func New(d Deps) *Service {
	s := &Service{d: d}
	s.captioned.q = d.Usage
	return s
}

// consent lets audio and text reach a model on this server or the home network, and others only with voice.cloud.
func (s *Service) consent(ctx context.Context, local bool) bool {
	return local || s.d.Settings.Get(ctx, "voice.cloud") == "true"
}

func (s *Service) language(ctx context.Context) string {
	if l := s.d.Settings.Get(ctx, "voice.language"); l != "auto" {
		return l
	}
	return ""
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, ai.ErrUnset), errors.Is(err, ai.ErrExternal), errors.Is(err, ai.ErrKey):
		return ErrUnset
	case errors.Is(err, ai.ErrConsent):
		return ErrCloud
	case errors.Is(err, ai.ErrInvalid), errors.Is(err, ai.ErrTooLarge), errors.Is(err, ai.ErrSecret), errors.Is(err, ai.ErrAssignment), errors.Is(err, ai.ErrRejected):
		return ErrRefused
	}
	return ErrFailed
}

// Transcribe sends one phrase, 16 kHz mono, to the role stt.
func (s *Service) Transcribe(ctx context.Context, pcm []int16) (string, error) {
	if len(pcm) == 0 {
		return "", ErrEmpty
	}
	if len(pcm) > hear.MaxPhrase {
		pcm = pcm[:hear.MaxPhrase]
	}
	text, _, err := s.d.AI.Transcribe(ctx, ai.Caller{Popcan: caller, Consent: s.consent}, ai.AudioCall{Audio: audio.EncodedAt(hear.Rate, pcm), Language: s.language(ctx)})
	return text, mapErr(err)
}

// Speak reads text aloud through the role tts, in the voice of voice.ttsVoice.
func (s *Service) Speak(ctx context.Context, text string) (ai.Audio, error) {
	if text == "" {
		return ai.Audio{}, ErrEmpty
	}
	text = cut(text, ai.MaxSpeech)
	out, _, err := s.d.AI.Speak(ctx, ai.Caller{Popcan: caller, Consent: s.consent}, ai.SpeechCall{Text: text, Voice: s.d.Settings.Get(ctx, "voice.ttsVoice")})
	return out, mapErr(err)
}

// cut keeps at most n bytes of text without splitting a character.
func cut(text string, n int) string {
	if len(text) <= n {
		return text
	}
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n]
}

// Side is one direction of voice: listening (stt) or speaking (tts).
type Side struct {
	Ready      bool   `json:"ready"`
	Problem    string `json:"problem,omitempty" enum:"unset,external,key,cloud" doc:"Why voice cannot use the role now: unset, external (an agent CLI), key, or cloud (not local while voice.cloud is off)"`
	Connection string `json:"connection,omitempty" doc:"The name of the connection"`
	Model      string `json:"model,omitempty"`
	Address    string `json:"address,omitempty" doc:"The host that gets the audio or the text"`
	Local      bool   `json:"local" doc:"The host is on this server or the home network"`
	Installed  bool   `json:"installed" doc:"The role goes to the speech server Popcan installed"`
}

type Status struct {
	Listen  Side    `json:"listen"`
	Speak   Side    `json:"speak"`
	Cloud   bool    `json:"cloud" doc:"voice.cloud: audio and text may go to models outside this server and the home network"`
	Install Install `json:"install"`
	// CaptionSeconds is the sound sent for captions today, of the phone and of calls.
	CaptionSeconds int `json:"captionSeconds" doc:"Seconds of sound sent to the role stt for captions today, of the phone and of calls"`
}

func (s *Service) side(ctx context.Context, roles []models.ModelRole, role ai.Role, ours string) Side {
	i := slices.IndexFunc(roles, func(r models.ModelRole) bool { return r.Role == role })
	if i < 0 {
		return Side{Problem: "unset"}
	}
	r := roles[i]
	out := Side{Connection: r.ConnectionName, Model: r.UsedModel, Address: r.Address, Local: r.Local, Installed: ours != "" && r.Connection == ours}
	switch {
	case r.Problem == "unset" || r.Problem == "external" || r.Problem == "key":
		out.Problem = r.Problem
	case !s.consent(ctx, r.Local):
		out.Problem = "cloud"
	default:
		out.Ready = true
	}
	return out
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	roles, err := s.d.Roles.Roles(ctx)
	if err != nil {
		return Status{}, err
	}
	ours := s.d.Settings.Get(ctx, "voice.connection")
	out := Status{Listen: s.side(ctx, roles, ai.STT, ours), Speak: s.side(ctx, roles, ai.TTS, ours), Cloud: s.d.Settings.Get(ctx, "voice.cloud") == "true", CaptionSeconds: s.CaptionSeconds()}
	if s.install != nil {
		out.Install = s.install.State(ctx)
	} else {
		out.Install = Install{State: InstallUnavailable}
	}
	return out, nil
}
