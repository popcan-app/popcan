package settings

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestAgentsImagesArePinnedAndTheInstallerAgrees(t *testing.T) {
	b, err := os.ReadFile("../../deploy/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, image := range map[string]string{"AGENTS_IMAGE": AgentsImage, "SHELL_IMAGE": ShellImage} {
		if !regexp.MustCompile(`^ghcr\.io/popcan-app/agents@sha256:[0-9a-f]{64}$`).MatchString(image) {
			t.Errorf("not pinned by digest: %s", image)
		}
		if !strings.Contains(string(b), "\n"+name+"=\""+image+"\"\n") {
			t.Errorf("deploy/install.sh has another %s", name)
		}
	}
	if AgentsImage == ShellImage || strings.Count(string(b), "$SHELL_IMAGE") != 1 {
		t.Error("the shell's image is pulled for an agent's first command, and the installer only removes it")
	}
}
