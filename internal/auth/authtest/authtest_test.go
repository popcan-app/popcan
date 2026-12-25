package authtest

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
)

func TestPasswordsAreCheapHere(t *testing.T) {
	t.Parallel()
	h, err := auth.HashPassword("correct horse battery")
	if err != nil || !strings.Contains(h, "$m=64,t=1,p=1$") {
		t.Fatal(err, h[:min(len(h), 32)])
	}
	if !auth.CheckPassword(h, "correct horse battery") || auth.CheckPassword(h, "another long password") {
		t.Fatal("a cheap hash does not check the password")
	}
}

func TestNoProgramHashesCheaply(t *testing.T) {
	t.Parallel()
	const root = "github.com/popcan-app/popcan"
	for _, goos := range []string{"linux", "darwin"} {
		cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", root+"/cmd/...")
		cmd.Env = append(cmd.Environ(), "GOOS="+goos)
		cmd.WaitDelay = time.Second
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		deps := strings.Fields(string(out))
		if !slices.Contains(deps, root+"/internal/auth") {
			t.Fatal("the list has no internal/auth")
		}
		for _, d := range deps {
			if d == root+"/internal/auth/authtest" {
				t.Errorf("%s: a program contains %s", goos, d)
			}
		}
	}
}
