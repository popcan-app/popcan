package host

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	serverImage = "ghcr.io/popcan-app/popcan"
	mainImage   = serverImage + ":main"
)

// store is an engine whose names of images are files: RUNS is the image of the container, CHECKS says that it can check.
const store = `echo "$*" >>"$CALLS"
name() { printf '%s' "$NAMES/$(printf '%s' "$1" | tr '/:@' '___')"; }
case "$1 $2" in
"container inspect") [ "$5" = popcan ] && [ -n "${RUNS:-}" ] && echo "$RUNS" ;;
"image inspect")
	case "$4" in
	*Labels*) echo "${CHECKS:-}" ;;
	*RepoDigests*) printf '%s\n' "${DIGESTS:-}" ;;
	*) cat "$(name "$5")" 2>/dev/null ;;
	esac
	;;
"image exists") [ -e "$(name "$3")" ] ;;
"pull -q") [ -z "${OFFLINE:-}" ] && echo new >"$(name "$3")" ;;
"untag "*) rm -f "$(name "$2")" ;;
"tag "*) if [ "$2" = old ]; then echo old; else cat "$(name "$2")"; fi >"$(name "$3")" ;;
"run --rm")
	[ "${SAYS:-0}" = 0 ] || exit "$SAYS"
	echo "$FOUND"
	;;
esac`

const github = `echo "wget $*" >>"$CALLS"
case "${GITHUB:-}" in
knows) echo '{"attestations": [{"bundle": {}}]}' ;;
empty) echo '{"attestations": []}' ;;
"knows the second") case "$*" in *sha256:33*) echo '{"attestations": [{"bundle": {}}]}' ;; *) echo 'wget: server returned error: HTTP/1.1 404 Not Found' >&2; exit 1 ;; esac ;;
unknown) echo 'wget: server returned error: HTTP/1.1 404 Not Found' >&2; exit 1 ;;
*) echo 'wget: server returned error: HTTP/1.1 403 rate limit exceeded' >&2; exit 1 ;;
esac`

type fetched struct {
	code             int
	calls, out, main string
}

func fetchImage(t *testing.T, image, had string, env ...string) fetched {
	t.Helper()
	dir := t.TempDir()
	log, main := filepath.Join(dir, "calls"), filepath.Join(dir, strings.NewReplacer("/", "_", ":", "_").Replace(mainImage))
	write(t, log, "", 0o644)
	if had != "" {
		write(t, main, had+"\n", 0o644)
	}
	cmd := exec.Command("sh", sbin+"popcan-image", image)
	cmd.Env = append(programs(t, map[string]string{"podman": store, "wget": github}), append([]string{"CALLS=" + log, "NAMES=" + dir}, env...)...)
	out, _ := cmd.CombinedOutput()
	f := fetched{code: cmd.ProcessState.ExitCode(), calls: read(t, log), out: string(out)}
	if exec.Command("test", "-e", main).Run() == nil {
		f.main = strings.TrimSpace(read(t, main))
	}
	return f
}

func TestTheServerThatRunsChecksTheNextOne(t *testing.T) {
	t.Parallel()
	found := serverImage + "@" + newDigest
	running := []string{"RUNS=old", "CHECKS=1", "FOUND=" + found}
	f := fetchImage(t, mainImage, "old", running...)
	if f.code != 0 || f.main != "new" || !strings.Contains(f.calls, "pull -q "+found+"\n") || strings.Contains(f.calls, "pull -q "+mainImage) || strings.Contains(f.calls, "wget") {
		t.Errorf("%+v", f)
	}
	if !regexp.MustCompile(`(?m)^run --rm .*--cap-drop ALL --security-opt no-new-privileges --read-only old release find `+mainImage+`$`).MatchString(f.calls) || strings.Contains(f.calls, " -v ") {
		t.Errorf("the check has more than it needs: %s", f.calls)
	}
	if strings.Index(f.calls, "run --rm") > strings.Index(f.calls, "pull -q") {
		t.Errorf("fetched before it was checked: %s", f.calls)
	}
	for name, c := range map[string]struct {
		env  string
		code int
	}{
		"a false signature": {"SAYS=3", 3}, "no answer": {"SAYS=1", 1}, "a check that does not start": {"SAYS=126", 126},
		"no digest": {"FOUND=" + mainImage, 1}, "another image": {"FOUND=ghcr.io/other/popcan@" + newDigest, 1}, "no download": {"OFFLINE=1", 1},
	} {
		if f := fetchImage(t, mainImage, "old", append(running, c.env)...); f.code != c.code || f.main != "old" {
			t.Errorf("%s: %+v", name, f)
		}
	}
	if f := fetchImage(t, found, "old", running...); f.code != 0 || f.main != "old" || strings.Contains(f.calls, "\ntag ") {
		t.Errorf("by its digest: %+v", f)
	}
	if f := fetchImage(t, mainImage, "old", "CHECKS=1", "FOUND="+found); f.code != 0 || f.main != "new" || !strings.Contains(f.calls, " old release find ") {
		t.Errorf("after an uninstall the image that is still here does not check: %+v", f)
	}
}

func TestGitHubIsAskedAboutTheFirstImage(t *testing.T) {
	t.Parallel()
	digests := "DIGESTS=" + serverImage + "@" + newDigest + "\n" + serverImage + "@sha256:" + strings.Repeat("3", 64)
	for name, c := range map[string]struct {
		had, says string
		code      int
		main      string
	}{
		"known":                  {"", "knows", 0, "new"},
		"known by its list":      {"", "knows the second", 0, "new"},
		"unknown":                {"", "unknown", 3, ""},
		"known without a build":  {"", "empty", 3, ""},
		"an older one was here":  {"old", "unknown", 3, "old"},
		"it does not say":        {"", "busy", 0, "new"},
		"an update that is good": {"old", "knows", 0, "new"},
	} {
		f := fetchImage(t, mainImage, c.had, digests, "GITHUB="+c.says)
		if f.code != c.code || f.main != c.main || strings.Contains(f.calls, "run --rm") {
			t.Errorf("%s: %+v", name, f)
		}
		if (c.says == "busy") != strings.Contains(f.out, "does not say now") || (c.code == 3) != strings.Contains(f.out, "is not taken") {
			t.Errorf("%s: says %q", name, f.out)
		}
	}
	if f := fetchImage(t, mainImage, "new", digests, "GITHUB=unknown"); f.code != 0 || strings.Contains(f.calls, "wget") {
		t.Errorf("nothing new came, and it was asked about: %+v", f)
	}
	if f := fetchImage(t, mainImage, "", "OFFLINE=1"); f.code != 1 {
		t.Errorf("no download: %+v", f)
	}
	if f := fetchImage(t, mainImage, "", "GITHUB=knows"); f.code != 3 || f.main != "" {
		t.Errorf("an image without a digest: %+v", f)
	}
}

func TestAnImageOfTheOwnerIsTakenAsItIs(t *testing.T) {
	t.Parallel()
	if f := fetchImage(t, "localhost/popcan:mine", ""); f.code != 0 || f.calls != "" {
		t.Errorf("%+v", f)
	}
	for _, image := range []string{"registry.example/popcan:mine", "ghcr.io/somebody/popcan:main"} {
		if f := fetchImage(t, image, ""); f.code != 0 || f.calls != "pull -q "+image+"\n" {
			t.Errorf("%s: %+v", image, f)
		}
	}
	if f := fetchImage(t, "ghcr.io/popcan-app/popcan-more:main", ""); f.code != 3 || f.calls != "" {
		t.Errorf("a name of Popcan's that it has not: %+v", f)
	}
}

// refusing is the usual engine, where the version that runs refuses the next one.
var refusing = strings.Replace(podman, `"run --rm") `, `"image inspect") case "$4" in *Labels*) echo 1 ;; *) echo old ;; esac ;;
"run --rm") [ "${SAYS:-0}" = 0 ] || exit "$SAYS"; `, 1)

func TestAFalseImageLeavesTheServerAsItIs(t *testing.T) {
	t.Parallel()
	run := func(env ...string) (string, string, error) {
		dir := t.TempDir()
		conf, log := filepath.Join(dir, "conf"), filepath.Join(dir, "calls")
		write(t, conf, read(t, "popcan.conf")+"DATA="+filepath.Join(dir, "data")+"\n", 0o644)
		write(t, log, "", 0o644)
		cmd := exec.Command("sh", sbin+"popcan-server", conf)
		cmd.Env = append(programs(t, map[string]string{"podman": refusing, "getent": "echo docker:x:101:", "chown": "", "ip": ""}), append([]string{"CALLS=" + log, "LINK=", "HERE=1", "SAYS=3"}, env...)...)
		out, err := cmd.CombinedOutput()
		return read(t, log), string(out), err
	}
	calls, out, err := run()
	if err == nil || !strings.Contains(out, "the signature of "+mainImage+" does not fit") || !strings.Contains(out, "nothing changed") || strings.Contains(calls, "stop") || strings.Contains(calls, "create") {
		t.Errorf("%v %s\n%s", err, out, calls)
	}
	calls, out, err = run("KEPT=1")
	if err != nil || !strings.Contains(out, "does not fit, so it was not taken; going on with the one that is here") || strings.Contains(calls, "pull") || !strings.Contains(calls, mainImage+"\n") {
		t.Errorf("with the image of before: %v %s\n%s", err, out, calls)
	}
}

func TestAFalseWishIsLeftAlone(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	h.wish(t, newDigest)
	calls, out, err := h.run(t, "popcan-wishes", []string{h.conf, "once"}, "HERE=1", "FALSE=1")
	if err != nil {
		t.Fatal(err, out)
	}
	if strings.Contains(calls, "create") || strings.Contains(calls, "stop") || strings.Contains(calls, "pull") {
		t.Errorf("%s\n%s", out, calls)
	}
}
