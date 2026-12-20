package host

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/antigravity"
	"github.com/popcan-app/popcan/internal/agentcli/claude"
	"github.com/popcan-app/popcan/internal/agentcli/codex"
	"github.com/popcan-app/popcan/internal/agentcli/copilot"
	"github.com/popcan-app/popcan/internal/npmget"
)

const fakeBun = "#!/bin/sh\nprintf '%s:%s|' \"${0##*/}\" \"$*\"\n"

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func bunArchive(t *testing.T, program string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	w := tar.NewWriter(z)
	for name, body := range map[string]string{"package/package.json": "{}", "package/bin/bun": program} {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// testRelease is a release whose archive is served by a node that copies a file, on a machine that says x86_64.
func testRelease(archive []byte) BunRelease {
	return BunRelease{Version: "9.9.9", Builds: map[string]BunBuild{"x86_64": {
		Path: "@oven/bun-linux-x64-baseline/-/bun-linux-x64-baseline-9.9.9.tgz", Archive: sum(archive), Program: sum([]byte(fakeBun)),
	}}}
}

func installBun(t *testing.T, r BunRelease, archive []byte, machine string) (home string, out string, code int) {
	t.Helper()
	home, bin, tmp := t.TempDir(), t.TempDir(), t.TempDir()
	served := filepath.Join(tmp, "served.tgz")
	if err := os.WriteFile(served, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	tools := map[string]string{
		"node":  "#!/bin/sh\ncase $3 in https://registry.npmjs.org/@oven/*) cp \"" + served + "\" \"$4\" ;; *) exit 4 ;; esac\n",
		"uname": "#!/bin/sh\necho " + machine + "\n",
	}
	tools["sha256sum"] = "#!/bin/sh\nexec shasum -a 256 \"$@\"\n"
	if real, err := exec.LookPath("sha256sum"); err == nil {
		tools["sha256sum"] = "#!/bin/sh\nexec " + real + " \"$@\"\n"
	}
	for name, body := range tools {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "sh", "-c", "set -e\n"+shimInstall()+bunInstall(r))
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + filepath.Join(tmp, "t"), "PATH=" + bin + ":/usr/bin:/bin"}
	if err := os.Mkdir(filepath.Join(tmp, "t"), 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := cmd.CombinedOutput()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return home, string(b), code
}

func TestTheInstallPutsBunWhereTheShimsFindIt(t *testing.T) {
	archive := bunArchive(t, fakeBun)
	home, out, code := installBun(t, testRelease(archive), archive, "x86_64")
	if code != 0 {
		t.Fatalf("%d: %s", code, out)
	}
	if got, _ := os.ReadFile(filepath.Join(home, BunDir, Bunfig)); string(got) != BunConfig() {
		t.Fatalf("bunfig %q", got)
	}
	r := agentcli.Recipe{Path: "bin"}
	path := runPath(home, r)
	for _, tc := range []struct {
		tool string
		args []string
		want string
	}{
		{"npm", []string{"i", "zod"}, "bun:add zod|"},
		{"npx", []string{"tsc", "--noEmit"}, "bun:x tsc --noEmit|"},
		{"bunx", []string{"tsc"}, "bunx:tsc|"},
	} {
		found := ""
		for dir := range strings.SplitSeq(path, ":") {
			if _, err := os.Stat(filepath.Join(dir, tc.tool)); err == nil {
				found = filepath.Join(dir, tc.tool)
				break
			}
		}
		if !strings.HasPrefix(found, home+"/") {
			t.Fatalf("%s is not on the PATH of a run: %q", tc.tool, found)
		}
		cmd := exec.CommandContext(t.Context(), found, tc.args...)
		cmd.Env = []string{"PATH=" + path}
		got, err := cmd.Output()
		if err != nil || string(got) != tc.want {
			t.Errorf("%s %v: %q %v, want %q", tc.tool, tc.args, got, err, tc.want)
		}
	}
}

func TestAWrongChecksumKeepsNoBun(t *testing.T) {
	archive := bunArchive(t, fakeBun)
	other := bunArchive(t, fakeBun+"# changed\n")
	for name, tc := range map[string]struct {
		r       BunRelease
		archive []byte
		machine string
	}{
		"archive": {testRelease(archive), other, "x86_64"},
		"program": {testRelease(other), other, "x86_64"},
		"machine": {testRelease(archive), archive, "riscv64"},
	} {
		home, out, code := installBun(t, tc.r, tc.archive, tc.machine)
		if code == 0 {
			t.Errorf("%s: installed: %s", name, out)
		}
		if _, err := os.Stat(filepath.Join(home, BunDir)); !os.IsNotExist(err) {
			t.Errorf("%s: something of Bun was kept: %v", name, err)
		}
	}
}

func TestAnotherBunInstallsAgain(t *testing.T) {
	r := agentcli.Recipe{Install: "true", Programs: map[string]string{"x86_64": "0"}, Program: "bin/x"}
	before := recipeStamp(r)
	was := Bun
	t.Cleanup(func() { Bun = was })
	Bun = BunRelease{Version: "1.4.4", Builds: maps.Clone(was.Builds)}
	if recipeStamp(r) == before {
		t.Fatal("a new version of Bun keeps the stamp")
	}
	Bun.Version = was.Version
	b := Bun.Builds["aarch64"]
	b.Program = strings.Repeat("0", 64)
	Bun.Builds["aarch64"] = b
	if recipeStamp(r) == before {
		t.Fatal("a new checksum of Bun keeps the stamp")
	}
	Bun.Builds = was.Builds
	if recipeStamp(r) != before {
		t.Fatal("the same Bun changes the stamp")
	}
}

func TestBunIsPinned(t *testing.T) {
	for _, m := range []string{"x86_64", "aarch64"} {
		b, ok := Bun.Builds[m]
		if !ok || len(b.Archive) != 64 || len(b.Program) != 64 || !strings.HasPrefix(b.Path, "@oven/bun-linux-") || !strings.HasSuffix(b.Path, "-"+Bun.Version+".tgz") {
			t.Errorf("%s: %+v", m, b)
		}
		if strings.Contains(b.Path, "musl") {
			t.Errorf("%s: the images are glibc ones", m)
		}
	}
	for _, a := range (agentcli.Registry{claude.New(), antigravity.New(), codex.New(), copilot.New()}) {
		if img := a.Recipe().Image; !strings.HasPrefix(img, "node:") || !strings.Contains(img, "-bookworm") {
			t.Errorf("%s: %s may not be a glibc image", a.Info().ID, img)
		}
	}
}

func TestBunfigKeepsTheGuardsOfNpmget(t *testing.T) {
	c := BunConfig()
	for _, line := range []string{
		"[install]", `registry = "https://registry.npmjs.org"`, "exact = true", "ignoreScripts = true",
		"minimumReleaseAge = 604800", "telemetry = false",
	} {
		if !strings.Contains(c, "\n"+line+"\n") && !strings.HasPrefix(c, line+"\n") {
			t.Errorf("no %q in %s", line, c)
		}
	}
	if strings.Index(c, "telemetry") > strings.Index(c, "[install]") {
		t.Error("telemetry must stand before the first table")
	}
	if strings.Contains(c, "trustedDependencies") || MinReleaseAge != npmget.MinAge {
		t.Error("lifecycle scripts or release age differ from npmget")
	}
	if got := bunfigCopy(agentcli.Recipe{Home: "/home/node"}); strings.Join(got, " ") != "cp -- /opt/agent/.popcan-bun/.bunfig.toml /home/node/.bunfig.toml" {
		t.Fatal(got)
	}
}

func TestTheRegistryJoinsTheWayOut(t *testing.T) {
	for _, tc := range []struct {
		hosts agentcli.Hosts
		raw   string
		want  agentcli.Hosts
	}{
		{agentcli.Hosts{"api.example.com"}, "https://registry.npmjs.org", agentcli.Hosts{"api.example.com", "registry.npmjs.org"}},
		{agentcli.Hosts{"api.example.com"}, "https://Mirror.Example.org:8443/npm/", agentcli.Hosts{"api.example.com", "mirror.example.org"}},
		{agentcli.Hosts{".example.org"}, "https://mirror.example.org", agentcli.Hosts{".example.org"}},
		{nil, "https://registry.npmjs.org", nil},
		{agentcli.Hosts{"api.example.com"}, "http://registry.npmjs.org", agentcli.Hosts{"api.example.com"}},
		{agentcli.Hosts{"api.example.com"}, "https://user:pw@registry.npmjs.org", agentcli.Hosts{"api.example.com"}},
	} {
		got := withHost(tc.hosts, registryHost(tc.raw))
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%v %s: %v", tc.hosts, tc.raw, got)
		}
	}
}
