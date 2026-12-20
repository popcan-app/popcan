package host

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentcli"
)

func installedShims(t *testing.T, withBun bool) (home, path string) {
	t.Helper()
	home = t.TempDir()
	install := exec.CommandContext(t.Context(), "sh", "-c", "set -e\n"+shimInstall())
	install.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	if out, err := install.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	bin := t.TempDir()
	if withBun {
		fake := "#!/bin/sh\nprintf '%s|' \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "bun"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return home, filepath.Join(home, ShimDir) + ":" + bin + ":/usr/bin:/bin"
}

func shimmed(t *testing.T, home, path, tool string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), filepath.Join(home, ShimDir, tool), args...)
	cmd.Env = []string{"PATH=" + path}
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), errOut.String(), code
}

func TestShimsHandCommonCommandsToBun(t *testing.T) {
	home, path := installedShims(t, true)
	for _, tc := range []struct {
		tool string
		args []string
		want string
	}{
		{"npm", []string{"i"}, "install|"},
		{"npm", []string{"install", "--production"}, "install|--production|"},
		{"npm", []string{"i", "date-fns@3.6.0"}, "add|date-fns@3.6.0|"},
		{"npm", []string{"install", "-D", "zod"}, "add|-D|zod|"},
		{"npm", []string{"add", "zod"}, "add|zod|"},
		{"npm", []string{"ci"}, "install|--frozen-lockfile|"},
		{"npm", []string{"uninstall", "zod"}, "remove|zod|"},
		{"npm", []string{"rm", "zod"}, "remove|zod|"},
		{"npm", []string{"run", "build", "--", "-w"}, "run|build|--|-w|"},
		{"npm", []string{"run-script", "build"}, "run|build|"},
		{"npm", []string{"test"}, "test|"},
		{"npm", []string{"t", "a.test.ts"}, "test|a.test.ts|"},
		{"npm", []string{"exec", "tsc"}, "x|tsc|"},
		{"npx", []string{"tsc", "--noEmit"}, "x|tsc|--noEmit|"},
		{"pnpx", []string{"cowsay", "hi there"}, "x|cowsay|hi there|"},
		{"pnpm", []string{"install"}, "install|"},
		{"pnpm", []string{"add", "zod"}, "add|zod|"},
		{"pnpm", []string{"dlx", "tsc"}, "x|tsc|"},
		{"pnpm", []string{"run", "dev"}, "run|dev|"},
		{"yarn", nil, "install|"},
		{"yarn", []string{"install"}, "install|"},
		{"yarn", []string{"add", "zod"}, "add|zod|"},
		{"yarn", []string{"remove", "zod"}, "remove|zod|"},
		{"yarn", []string{"dlx", "tsc"}, "x|tsc|"},
		{"yarn", []string{"test"}, "test|"},
		{"yarn", []string{"run", "build"}, "run|build|"},
		{"yarn", []string{"build", "--watch"}, "run|build|--watch|"},
	} {
		out, errOut, code := shimmed(t, home, path, tc.tool, tc.args...)
		if code != 0 || out != tc.want {
			t.Errorf("%s %v: %q %q %d, want bun %q", tc.tool, tc.args, out, errOut, code, tc.want)
		}
	}
}

func TestShimsRefuseTheRest(t *testing.T) {
	home, path := installedShims(t, true)
	for _, tc := range [][]string{
		{"npm"},
		{"npm", "publish"},
		{"npm", "config", "set", "registry", "x"},
		{"npm", "--version"},
		{"npm", "uninstall"},
		{"npm", "run"},
		{"npm", "exec"},
		{"pnpm", "build"},
		{"npx"},
		{"yarn", "--version"},
		{"yarn", "add"},
		{"yarn", "dlx"},
	} {
		out, errOut, code := shimmed(t, home, path, tc[0], tc[1:]...)
		if code != 1 || out != "" || !strings.Contains(errOut, tc[0]+": Bun is the only package manager") {
			t.Errorf("%v: %q %q %d", tc, out, errOut, code)
		}
	}
}

func TestShimsSayWhenThereIsNoBun(t *testing.T) {
	home, path := installedShims(t, false)
	_, errOut, code := shimmed(t, home, path, "npm", "install")
	if code != 127 || !strings.Contains(errOut, "has no bun") {
		t.Fatalf("%q %d", errOut, code)
	}
}

func TestEveryAgentContainerFindsTheShimsThenBun(t *testing.T) {
	r := agentcli.Recipe{Install: "true", Programs: map[string]string{"x86_64": "0"}, Program: "bin/x", Path: "bin"}
	script := verify(r)
	shims, bun, check := strings.Index(script, shimInstall()), strings.Index(script, bunInstall(Bun)), strings.LastIndex(script, "sha256sum")
	if shims < 0 || bun < shims || check < bun {
		t.Fatalf("the install does not write the shims, then Bun, before the program's check: %s", script)
	}
	want := "/opt/agent/.popcan-shims:/opt/agent/.popcan-bun/bin:/opt/agent/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	if got := runPath(agentcli.ProgramDir, r); got != want || !slices.Equal(Shims, []string{"npm", "npx", "pnpm", "pnpx", "yarn"}) {
		t.Fatal(got)
	}
	if recipeStamp(r) == "" {
		t.Fatal("no stamp")
	}
}
