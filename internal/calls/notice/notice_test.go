package notice

import (
	"testing"

	"github.com/popcan-app/popcan/internal/audio"
)

func TestEveryLanguageHasEveryPhrase(t *testing.T) {
	t.Parallel()
	if len(Languages()) != 7 {
		t.Fatal(Languages())
	}
	for _, l := range Languages() {
		for _, k := range Kinds() {
			pcm := Sound(l, k)
			if Text(l, k) == "" || len(pcm) < audio.SampleRate || len(pcm) > 6*audio.SampleRate {
				t.Errorf("%s %s: %q, %d samples", l, k, Text(l, k), len(pcm))
			}
			loud := 0
			for i := 0; i+audio.FrameSamples <= len(pcm); i += audio.FrameSamples {
				if audio.Level(pcm[i:i+audio.FrameSamples]) > 500 {
					loud++
				}
			}
			if loud*audio.FrameSamples < len(pcm)/2 {
				t.Errorf("%s %s is mostly silent", l, k)
			}
		}
	}
}

func TestAnUnknownLanguageIsEnglish(t *testing.T) {
	t.Parallel()
	if got := Sound("../../x", Recorded); len(got) != len(Sound("en", Recorded)) || Text("xx", Recorded) != Text("en", Recorded) {
		t.Fatal(len(got))
	}
	if Sound("en", "../en-recorded") != nil {
		t.Fatal("an unknown phrase has a sound")
	}
}
