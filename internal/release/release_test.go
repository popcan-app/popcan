package release

import (
	"os"
	"regexp"
	"testing"
)

func TestEveryPartIsNamedByItsDigest(t *testing.T) {
	t.Parallel()
	pinned := regexp.MustCompile(`^ghcr\.io/popcan-app/(device|agents|voice)@sha256:[0-9a-f]{64}$`)
	for name, image := range map[string]string{"device": Tested.Device, "agents": Tested.Agents, "shell": Tested.Shell, "voice": Tested.Voice} {
		if !pinned.MatchString(image) {
			t.Errorf("%s is %q", name, image)
		}
	}
	if Tested.Agents == Tested.Shell {
		t.Error("the agents and their shell are one image")
	}
}

func TestResticIsTheOneInTheImage(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../images/popcan/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	for arg, want := range map[string]string{"VERSION": Tested.Restic.Version, "SHA256_amd64": Tested.Restic.AMD64, "SHA256_arm64": Tested.Restic.ARM64} {
		m := regexp.MustCompile(`(?m)^ARG RESTIC_` + arg + `=(.+)$`).FindSubmatch(b)
		if m == nil || string(m[1]) != want && "sha256:"+string(m[1]) != want {
			t.Errorf("RESTIC_%s is %q, the list says %q", arg, m, want)
		}
	}
}

func TestOnlyAReleaseHasAFixedPhone(t *testing.T) {
	t.Parallel()
	for version, want := range map[string]string{"1.2.3": Tested.Device, "0.1.0-rc.1": Tested.Device, "main-0123456789ab": movingDevice, "dev": movingDevice, "": movingDevice} {
		if got := Device(version); got != want {
			t.Errorf("%q: %s", version, got)
		}
	}
}

func TestTheOrderOfVersions(t *testing.T) {
	t.Parallel()
	order := []string{"0.1.0-rc.1", "0.1.0-rc.2", "0.1.0-rc.10", "0.1.0", "0.1.1", "0.2.0-rc.1", "0.10.0", "1.0.0"}
	for i, a := range order {
		for j, b := range order {
			if Newer(a, b) != (i > j) {
				t.Errorf("%s after %s: %v", a, b, i <= j)
			}
		}
	}
	for _, v := range []string{"main-0123456789ab", "dev", "", "1.0", "v1.0.0", "01.0.0", "1.0.0-beta", "1.0.0-rc.0", "1.0.0\n"} {
		if Is(v) || Final(v) || Newer(v, "0.0.1") || Newer("9.0.0", v) {
			t.Errorf("%q is a release", v)
		}
	}
	if Final("1.0.0-rc.1") || !Final("1.0.0") {
		t.Error("a candidate is no release")
	}
}
