package settings

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestAgentsImageIsPinnedAndTheInstallerAgrees(t *testing.T) {
	if !regexp.MustCompile(`^ghcr\.io/popcan-app/agents@sha256:[0-9a-f]{64}$`).MatchString(AgentsImage) {
		t.Errorf("not pinned by digest: %s", AgentsImage)
	}
	b, err := os.ReadFile("../../deploy/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\nAGENTS_IMAGE=\""+AgentsImage+"\"\n") {
		t.Error("deploy/install.sh names another agents image")
	}
}
