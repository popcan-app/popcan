package ai_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/ai"
)

func long(n int) string { return strings.Repeat("a", n) }

func TestChecks(t *testing.T) {
	pic := ai.Picture{MIME: "image/jpeg", Data: []byte("x")}
	many := make([]ai.Picture, ai.MaxImages+1)
	wav := []byte("RIFF....WAVE")
	texts := make([]string, ai.MaxTexts+1)
	for i := range texts {
		texts[i] = "a"
	}
	cases := []struct {
		name string
		got  error
		want error
	}{
		{"text", ai.TextCall{Role: ai.Fast, Prompt: "a"}.Check(), nil},
		{"vision", ai.TextCall{Role: ai.Vision, Prompt: "a", Images: []ai.Picture{pic}}.Check(), nil},
		{"no prompt", ai.TextCall{Role: ai.Fast}.Check(), ai.ErrInvalid},
		{"no role", ai.TextCall{Prompt: "a"}.Check(), ai.ErrInvalid},
		{"a media role", ai.TextCall{Role: ai.Image, Prompt: "a"}.Check(), ai.ErrInvalid},
		{"vision without a picture", ai.TextCall{Role: ai.Vision, Prompt: "a"}.Check(), ai.ErrInvalid},
		{"negative tokens", ai.TextCall{Role: ai.Fast, Prompt: "a", MaxTokens: -1}.Check(), ai.ErrInvalid},
		{"tokens", ai.TextCall{Role: ai.Fast, Prompt: "a", MaxTokens: ai.MaxTokens + 1}.Check(), ai.ErrTooLarge},
		{"prompt", ai.TextCall{Role: ai.Fast, Prompt: long(ai.MaxPrompt + 1)}.Check(), ai.ErrTooLarge},
		{"system", ai.TextCall{Role: ai.Fast, Prompt: "a", System: long(ai.MaxSystem + 1)}.Check(), ai.ErrTooLarge},
		{"pictures", ai.TextCall{Role: ai.Vision, Prompt: "a", Images: many}.Check(), ai.ErrTooLarge},
		{"picture size", ai.TextCall{Role: ai.Vision, Prompt: "a", Images: []ai.Picture{{Data: make([]byte, ai.MaxImageBytes+1)}}}.Check(), ai.ErrTooLarge},
		{"drawing", ai.ImageCall{Prompt: "a", Shape: "wide"}.Check(), nil},
		{"shape", ai.ImageCall{Prompt: "a", Shape: "4096x4096"}.Check(), ai.ErrInvalid},
		{"drawing size", ai.ImageCall{Prompt: long(ai.MaxDrawing + 1)}.Check(), ai.ErrTooLarge},
		{"audio", ai.AudioCall{Audio: wav, Language: "pt-BR"}.Check(), nil},
		{"not audio", ai.AudioCall{Audio: []byte("%PDF-1.7 and more")}.Check(), ai.ErrInvalid},
		{"language", ai.AudioCall{Audio: wav, Language: "en\r\nX: y"}.Check(), ai.ErrInvalid},
		{"audio size", ai.AudioCall{Audio: append(wav, make([]byte, ai.MaxAudio)...)}.Check(), ai.ErrTooLarge},
		{"speech", ai.SpeechCall{Text: "a", Voice: "Kore"}.Check(), nil},
		{"voice", ai.SpeechCall{Text: "a", Voice: "a b"}.Check(), ai.ErrInvalid},
		{"speech size", ai.SpeechCall{Text: long(ai.MaxSpeech + 1)}.Check(), ai.ErrTooLarge},
		{"texts", ai.CheckTexts([]string{"a"}), nil},
		{"no texts", ai.CheckTexts(nil), ai.ErrInvalid},
		{"an empty text", ai.CheckTexts([]string{"a", ""}), ai.ErrInvalid},
		{"many texts", ai.CheckTexts(texts), ai.ErrTooLarge},
		{"a long text", ai.CheckTexts([]string{long(ai.MaxEmbedText + 1)}), ai.ErrTooLarge},
	}
	for _, c := range cases {
		if !errors.Is(c.got, c.want) {
			t.Errorf("%s: %v", c.name, c.got)
		}
	}
}

func FuzzAudioFormat(f *testing.F) {
	for _, s := range []string{"RIFF....WAVE", "ID3", "\xff\xfb\x90\x00", "OggS", "fLaC", "\x1a\x45\xdf\xa3", "....ftypM4A ", "", "RIFF", "<html>"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		switch got := ai.AudioFormat(b); got {
		case "", "wav", "mp3", "ogg", "flac", "webm", "m4a":
		default:
			t.Fatal(got)
		}
	})
}
