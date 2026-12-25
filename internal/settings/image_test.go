package settings

import (
	"regexp"
	"testing"
)

func TestAgentsImagesArePinned(t *testing.T) {
	for _, image := range []string{AgentsImage, ShellImage} {
		if !regexp.MustCompile(`^ghcr\.io/popcan-app/agents@sha256:[0-9a-f]{64}$`).MatchString(image) {
			t.Errorf("not pinned by digest: %s", image)
		}
	}
	if AgentsImage == ShellImage {
		t.Error("the shell runs in the image of skills")
	}
}
