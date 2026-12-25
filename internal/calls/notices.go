package calls

import (
	"context"
	"net/http"
	"strconv"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/calls/notice"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	// NoticeVersion is the version of the text the owner agrees to before turning the notice off. A new meaning raises
	// it, and the notice is on again until the owner agrees to the new one.
	NoticeVersion = 1

	NoticeOn       = "on"
	NoticeNotWaits = "waits"
	NoticeOff      = "off"

	minPhrase     = audio.SampleRate
	maxPhrase     = 6 * audio.SampleRate
	maxPhraseFile = 200 << 10
	minSaid       = framesPerSecond / 2
)

type PhraseTexts struct {
	Language    string `json:"language"`
	Recorded    string `json:"recorded"`
	Transcribed string `json:"transcribed"`
}

type CallNotice struct {
	Scope   string        `json:"scope" enum:"on,waits,off" doc:"on: every recorded call is told; waits: calls you wait for are not told; off: no call is told"`
	Version int           `json:"version" doc:"The version of the text to agree to"`
	Own     bool          `json:"own" doc:"The owner recorded a phrase"`
	Phrases []PhraseTexts `json:"phrases"`

	ChangedAt int64  `json:"changedAt,omitempty" doc:"When the owner last turned it on or off"`
	Language  string `json:"language" doc:"The language of the ready-made phrase"`
	Kind      string `json:"kind" enum:"recorded,transcribed" doc:"Which ready-made phrase is played now"`
	Start     string `json:"start" enum:"after,once" doc:"Whether the recording starts after the phrase or together with it"`
}

type CallNoticeInput struct {
	Scope    string `json:"scope" enum:"on,waits,off"`
	Version  int    `json:"version,omitempty" doc:"The version the owner read; needed unless scope is on"`
	Accepted bool   `json:"accepted,omitempty" doc:"The owner ticked the text; needed unless scope is on"`
}

type CallPhraseInput struct {
	Sound []byte `json:"sound" doc:"A WAV file of 16-bit PCM, 1 to 6 seconds"`
}

// noticeScope is where the notice is off. Anything unclear means that it is on.
func (s *Service) noticeScope(ctx context.Context) string {
	c, err := s.st.Q.CallNoticeChoice(ctx)
	if err != nil || c.Version != NoticeVersion {
		return NoticeOn
	}
	return c.Scope
}

func (s *Service) ownPhrase(ctx context.Context) []int16 {
	b, err := s.st.Q.CallNoticePhrase(ctx)
	if err != nil {
		return nil
	}
	return audio.Decode(audio.PCMU, b, nil)
}

func (s *Service) Notice(ctx context.Context) CallNotice {
	out := CallNotice{Scope: s.noticeScope(ctx), Version: NoticeVersion, Own: len(s.ownPhrase(ctx)) > 0, Phrases: []PhraseTexts{}, Language: s.setting(ctx, KeyNoticeLanguage), Kind: "recorded", Start: "after"}
	if s.noticeKind(ctx) == notice.Transcribed {
		out.Kind = "transcribed"
	}
	if s.setting(ctx, KeyRecordStart) == StartOnce {
		out.Start = StartOnce
	}
	if c, err := s.st.Q.CallNoticeChoice(ctx); err == nil {
		out.ChangedAt = c.At
	}
	for _, l := range notice.Languages() {
		out.Phrases = append(out.Phrases, PhraseTexts{Language: l, Recorded: notice.Text(l, notice.Recorded), Transcribed: notice.Text(l, notice.Transcribed)})
	}
	return out
}

func (s *Service) SetNotice(ctx context.Context, in CallNoticeInput) (CallNotice, error) {
	switch in.Scope {
	case NoticeOn:
	case NoticeNotWaits, NoticeOff:
		if !in.Accepted || in.Version != NoticeVersion {
			return CallNotice{}, ErrInvalid
		}
	default:
		return CallNotice{}, ErrInvalid
	}
	if in.Scope != s.noticeScope(ctx) {
		if err := s.st.Q.CallNoticeChoose(ctx, db.CallNoticeChooseParams{Scope: in.Scope, Version: NoticeVersion, At: s.now().Unix()}); err != nil {
			return CallNotice{}, err
		}
		s.log.Info("recording notice changed", "scope", in.Scope)
	}
	return s.Notice(ctx), nil
}

func (s *Service) SetPhrase(ctx context.Context, wav []byte) error {
	pcm, err := phraseFrom(wav)
	if err != nil {
		return err
	}
	return s.st.Q.CallNoticePhrasePut(ctx, db.CallNoticePhrasePutParams{Sound: audio.Encode(audio.PCMU, pcm, nil), At: s.now().Unix()})
}

// phraseFrom reads the owner's own notice. Somebody has to speak in it, or it would tell nobody anything.
func phraseFrom(wav []byte) ([]int16, error) {
	if len(wav) > maxPhraseFile {
		return nil, ErrInvalid
	}
	pcm, rate, err := audio.DecodeWAV(wav, len(wav))
	if err != nil {
		return nil, ErrInvalid
	}
	pcm = audio.Resample(pcm, rate, audio.SampleRate)
	if len(pcm) < minPhrase || len(pcm) > maxPhrase {
		return nil, ErrInvalid
	}
	var levels []int32
	for i := 0; i+voice.FrameSamples <= len(pcm); i += voice.FrameSamples {
		levels = append(levels, audio.Level(pcm[i:i+voice.FrameSamples]))
	}
	said := 0
	for _, r := range audio.Speech(levels) {
		said += r.To - r.From
	}
	if said < minSaid {
		return nil, ErrInvalid
	}
	return pcm, nil
}

func registerNotice(s *api.Server, svc *Service, recent func(context.Context) error) {
	type body struct{ Body CallNotice }
	api.Register(s, op("calls-notice", http.MethodGet, "/api/v1/calls/notice", "Whether the other side is told that a call is recorded, and the phrases", "numbers.read"),
		func(ctx context.Context, _ *struct{}) (*body, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &body{svc.Notice(ctx)}, nil
		})
	api.Register(s, op("calls-notice-set", http.MethodPut, "/api/v1/calls/notice", "Turn the notice on, or off after agreeing to its text and a recent sign-in", "numbers.write"),
		func(ctx context.Context, in *struct{ Body CallNoticeInput }) (*body, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			if in.Body.Scope != NoticeOn {
				if err := recent(ctx); err != nil {
					return nil, err
				}
			}
			n, err := svc.SetNotice(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &body{n}, nil
		})
	api.Register(s, op("calls-notice-phrase-set", http.MethodPut, "/api/v1/calls/notice/phrase", "Keep a phrase the owner spoke, used instead of the ready-made one", "numbers.write"),
		func(ctx context.Context, in *struct{ Body CallPhraseInput }) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.SetPhrase(ctx, in.Body.Sound))
		})
	api.Register(s, op("calls-notice-phrase-delete", http.MethodDelete, "/api/v1/calls/notice/phrase", "Go back to the ready-made phrase", "numbers.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.st.Q.CallNoticePhraseDelete(ctx))
		})
	s.Mux.Handle("GET /api/v1/calls/notice/sound", s.Raw("numbers.read", svc.servePhrase))
}

// servePhrase plays the notice as the other side would hear it now.
func (s *Service) servePhrase(w http.ResponseWriter, r *http.Request) {
	if !ownerRequest(r) {
		http.Error(w, "only the owner's own session can do this", http.StatusForbidden)
		return
	}
	b := audio.Encoded(s.phrase(r.Context()))
	soundHeaders(w)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
}

func soundHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}
