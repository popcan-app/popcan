package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/release"
)

func TestAReleaseKeepsTheSpeechItWasTriedWith(t *testing.T) {
	version, image, err := voiceSourceOf("1.2.3").Newest(t.Context())
	if err != nil || image != release.Tested.Voice || !voiceTag.MatchString(version) {
		t.Errorf("%q %q %v", version, image, err)
	}
	for _, v := range []string{"main-0123456789ab", "dev"} {
		if _, ok := voiceSourceOf(v).(voiceReleases); !ok {
			t.Errorf("%s does not look for the newest", v)
		}
	}
}
