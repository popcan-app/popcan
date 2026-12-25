package deploy

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const uninstallEngine = `
docker() {
	case "$*" in
	"ps -aq --filter label="*) for a; do last="$a"; done; echo "id-${last#label=}" ;;
	"ps -a --filter label=app.popcan.tunnel.role=helper "*) echo helper.example/image ;;
	"volume ls -q --filter label="*) for a; do last="$a"; done; echo "vol-${last#label=}" ;;
	*) echo "DOCKER $*" >&3 ;;
	esac
}
xargs() { shift; while read -r x; do "$@" "$x"; done; }
rm() { :; }
systemctl() { :; }
purge_paths() { :; }
exec 3>&1`

func uninstalled(t *testing.T, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	env := append(os.Environ(), "POPCAN_DATA="+filepath.Join(dir, "data"), "POPCAN_SWAPFILE_PATH="+filepath.Join(dir, "swap"))
	code, out := runWith(t, env, uninstallEngine, "uninstall", args...)
	if code != 0 {
		t.Fatal(code, out)
	}
	return out
}

func TestUninstallTakesTheTunnelWithItsKey(t *testing.T) {
	t.Parallel()
	out := uninstalled(t)
	server := strings.Index(out, "DOCKER rm -f popcan\n")
	helper := strings.Index(out, "DOCKER rm -f -v id-app.popcan.tunnel.role=helper")
	fence := strings.Index(out, "DOCKER rm -f -v id-app.popcan.tunnel\n")
	if server < 0 || helper < server || fence < helper {
		t.Errorf("server %d, helper %d, fence %d: %s", server, helper, fence, out)
	}
	if !strings.Contains(out, "stay in your Cloudflare account") {
		t.Errorf("nothing says what stays at Cloudflare: %s", out)
	}
	if strings.Contains(out, "volume rm") {
		t.Errorf("named volumes go without --purge: %s", out)
	}
}

func TestPurgeTakesTheSpeechServer(t *testing.T) {
	t.Parallel()
	out := uninstalled(t, "--purge")
	for _, want := range []string{"rm -f -v id-app.popcan.voice", "volume rm vol-app.popcan.voice", "network rm popcan-voice", "image rm helper.example/image"} {
		if !strings.Contains(out, "DOCKER "+want+"\n") {
			t.Errorf("no %q: %s", want, out)
		}
	}
}

func TestUninstallKnowsEveryKindOfContainer(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../internal/devices/docker/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	names := map[string]string{}
	var used []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src := read(t, f)
		for _, m := range regexp.MustCompile(`(?m)^\s*(label\w+)\s*= "(app\.popcan\.[\w.]+)"`).FindAllStringSubmatch(src, -1) {
			names[m[1]] = m[2]
		}
		for _, m := range regexp.MustCompile(`map\[string\]string\{(label\w+):`).FindAllStringSubmatch(src, -1) {
			used = append(used, m[1])
		}
	}
	body := function(t, "uninstall")
	slices.Sort(used)
	for _, l := range slices.Compact(used) {
		if l != "labelRole" && (names[l] == "" || !strings.Contains(body, "label="+names[l]+" ")) {
			t.Errorf("uninstall leaves containers with %s %q", l, names[l])
		}
	}
}
