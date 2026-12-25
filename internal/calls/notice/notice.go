// Package notice holds the ready-made phrases that tell the other side of a call that it is recorded.
package notice

import (
	"embed"
	"encoding/json"
	"slices"
	"sync"

	"github.com/popcan-app/popcan/internal/audio"
)

type Kind string

const (
	Recorded    Kind = "recorded"
	Transcribed Kind = "transcribed"
	Voicemail   Kind = "voicemail"

	Fallback = "en"
)

func Kinds() []Kind { return []Kind{Recorded, Transcribed, Voicemail} }

//go:embed phrases
var files embed.FS

var texts = sync.OnceValue(func() map[string]map[Kind]string {
	out := map[string]map[Kind]string{}
	b, err := files.ReadFile("phrases/phrases.json")
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
})

func Languages() []string {
	out := make([]string, 0, len(texts()))
	for l := range texts() {
		out = append(out, l)
	}
	slices.Sort(out)
	return out
}

func Text(language string, kind Kind) string { return texts()[known(language)][kind] }

// Sound is a phrase as samples at audio.SampleRate, in English when the language is not known.
func Sound(language string, kind Kind) []int16 {
	if !slices.Contains(Kinds(), kind) {
		return nil
	}
	b, err := files.ReadFile("phrases/" + known(language) + "-" + string(kind) + ".ulaw")
	if err != nil {
		return nil
	}
	return audio.Decode(audio.PCMU, b, nil)
}

func known(language string) string {
	if _, ok := texts()[language]; ok {
		return language
	}
	return Fallback
}
