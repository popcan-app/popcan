package npm

import (
	"os/exec"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	s := Install(map[string]Archive{
		"x86_64":  {Path: "x/-/x-1.tgz", Sum: sum, Dir: "package/vendor/x"},
		"aarch64": {Path: "x/-/x-2.tgz", Sum: sum, Dir: "package"},
	})
	if out, err := exec.CommandContext(t.Context(), "sh", "-n", "-c", s).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if !strings.Contains(s, "x86_64) from=x/-/x-1.tgz archive="+sum+" dir=package/vendor/x ;;") || strings.Count(s, "https://") != 1 {
		t.Fatal(s)
	}
	check, unpack := strings.Index(s, "sha256sum -c -"), strings.Index(s, "tar -xzf")
	if check < 0 || unpack < check {
		t.Fatal("it unpacks what it has not checked")
	}
}
