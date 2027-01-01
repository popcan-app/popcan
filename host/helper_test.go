package host

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	oldDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	newDigest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
)

type aHelper struct{ conf, data, log string }

func helperMachine(t *testing.T) aHelper {
	t.Helper()
	dir := t.TempDir()
	h := aHelper{filepath.Join(dir, "conf"), filepath.Join(dir, "data"), filepath.Join(dir, "calls")}
	write(t, h.conf, read(t, "helper.conf")+"DATA="+h.data+"\n", 0o644)
	write(t, h.log, "", 0o644)
	if err := os.MkdirAll(filepath.Join(h.data, "machine"), 0o755); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h aHelper) run(t *testing.T, script string, args []string, env ...string) (calls, out string, err error) {
	t.Helper()
	write(t, h.log, "", 0o644)
	cmd := exec.Command("sh", append([]string{sbin + script}, args...)...)
	cmd.Env = append(programs(t, map[string]string{
		"podman":  `if [ -n "${FALSE:-}" ]; then echo "$*" >>"$CALLS"; case "$1 $2" in "container inspect") echo old ;; "image inspect") echo 1 ;; "image exists") exit 1 ;; "run --rm") exit 3 ;; esac; exit 0; fi; ` + strings.Replace(podman, `"logs popcan") `, `"logs popcan") [ "${SILENT:-}" != 1 ] || grep -qx 'rename popcan-before popcan' "$CALLS" || exit 0; `, 1),
		"getent":  "echo docker:x:101:",
		"chown":   "",
		"id":      "echo 0",
		"sleep":   "",
		"setsid":  "",
		"timeout": `shift; exec "$@"`,
	}), append([]string{"CALLS=" + h.log, "LINK="}, env...)...)
	b, err := cmd.CombinedOutput()
	return read(t, h.log), string(b), err
}

func (h aHelper) wish(t *testing.T, text string) {
	t.Helper()
	write(t, filepath.Join(h.data, "host/image"), text, 0o600)
}

func TestAHelperHasNoPortAndNoPanel(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	calls, out, err := h.run(t, "popcan-server", []string{h.conf})
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{"pull -q ghcr.io/popcan-app/popcan:main\n", "--cap-drop ALL --security-opt no-new-privileges --read-only", "--group-add 101", "-v " + h.data + ":/data", " ghcr.io/popcan-app/popcan:main helper\n"} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in\n%s", want, calls)
		}
	}
	if strings.Contains(calls, " -p ") || strings.Contains(calls, "doctor") {
		t.Error(calls)
	}
	if at := read(t, h.conf+".address"); !strings.HasSuffix(at, ":8080\n") || !strings.Contains(calls, "-v "+h.conf+".address:/etc/conf.d/popcan.address:ro") {
		t.Errorf("it does not know where its panel would be: %q", at)
	}
	write(t, h.conf, read(t, h.conf)+"LISTEN=:9090\n", 0o644)
	if _, out, err := h.run(t, "popcan-server", []string{h.conf}); err != nil || !strings.HasSuffix(read(t, h.conf+".address"), ":9090\n") {
		t.Error(err, out, read(t, h.conf+".address"))
	}
	if !strings.Contains(out, "popcan-join") {
		t.Errorf("it does not say what comes next: %s", out)
	}
}

func TestJoinRunsOnceAndThenStartsTheHelper(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	write(t, h.conf+".image", oldDigest+"\n", 0o644)
	calls, out, err := h.run(t, "popcan-join", []string{"https://panel.example.com", "PCJ1-X", h.conf})
	if err != nil {
		t.Fatal(err, out)
	}
	join, start := strings.Index(calls, " ghcr.io/popcan-app/popcan:main helper join https://panel.example.com PCJ1-X\n"), strings.Index(calls, "\nstart popcan\n")
	if join < 0 || start < join || !strings.Contains(calls, "run --rm ") || strings.Contains(calls, oldDigest) {
		t.Error(calls)
	}
	if stop := strings.Index(calls, "stop -t 30 popcan\n"); stop < 0 || stop > join {
		t.Errorf("a helper of before runs while the machine joins: %s", calls)
	}
	write(t, h.conf+".image", oldDigest+"\n", 0o644)
	calls, _, err = h.run(t, "popcan-join", []string{"https://panel.example.com", "PCJ1-X", h.conf}, "HERE=1", "NOJOIN=1")
	if err == nil || !strings.HasSuffix(calls, "\nstart popcan\n") || strings.Contains(calls, "create") || read(t, h.conf+".image") != oldDigest+"\n" {
		t.Errorf("after a join that failed: %v %s", err, calls)
	}
	if calls, out, err = h.run(t, "popcan-join", []string{"https://panel.example.com", "PCJ1-X", "--delete-phone", h.conf}); err != nil || !strings.Contains(calls, " helper join https://panel.example.com PCJ1-X --delete-phone\n") {
		t.Errorf("%v %s %s", err, out, calls)
	}
	write(t, h.conf, read(t, "popcan.conf"), 0o644)
	if calls, out, err = h.run(t, "popcan-join", []string{"https://panel.example.com", "PCJ1-X", h.conf}); err == nil || calls != "" || !strings.Contains(out, "a Popcan of its own") {
		t.Errorf("a server joined another one: %v %s %s", err, out, calls)
	}
}

func TestAServerThatWasReplacedJoinsAfterAQuestion(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	write(t, h.conf, read(t, "popcan.conf")+"DATA="+h.data+"\n", 0o644)
	at := filepath.Join(h.data, "machine/role.json")
	join := func(more ...string) (string, string, error) {
		return h.run(t, "popcan-join", append([]string{"https://panel.example.com", "PCJ1-X"}, append(more, h.conf)...), "HERE=1")
	}
	for _, r := range []string{`{"state":"helps"}`, `{"state":"waits","job":"a"}`, `{"state":"given","code":""}`} {
		write(t, at, r, 0o600)
		if calls, out, err := join("--replaced"); err == nil || calls != "" || !strings.Contains(out, "a Popcan of its own") {
			t.Errorf("%s joined: %v %s %s", r, err, out, calls)
		}
	}
	write(t, at, `{"state":"replaced","since":1}`, 0o600)
	calls, out, err := join()
	if err == nil || calls != "" || !strings.Contains(out, h.data+"/replaced") || !strings.Contains(out, "--replaced") {
		t.Errorf("without an answer: %v %s %s", err, out, calls)
	}
	if calls, out, err = h.run(t, "popcan-join", []string{"https://panel.example.com", "PCJ1-X", "--replaced", h.conf}, "HERE=1", "NOJOIN=1"); err == nil || !strings.HasSuffix(calls, "\nstart popcan\n") {
		t.Errorf("after a join that failed: %v %s %s", err, out, calls)
	}
	if _, err := os.Stat(h.conf + ".role"); err == nil {
		t.Error("a join that failed made it a helper")
	}
	calls, out, err = join("--delete-phone", "--replaced")
	if err != nil || !strings.Contains(calls, " helper join https://panel.example.com PCJ1-X --delete-phone\n") || !strings.Contains(calls, " helper\n") || read(t, h.conf+".role") != "helper\n" {
		t.Errorf("%v %s %s", err, out, calls)
	}
	if err := os.Remove(h.conf + ".role"); err != nil {
		t.Fatal(err)
	}
	write(t, at, `{"state":"waits","code":"cleared"}`, 0o600)
	if calls, out, err = join(); err != nil || !strings.Contains(calls, " helper join ") {
		t.Errorf("after it was cut off: %v %s %s", err, out, calls)
	}
}

func TestTheAddressIsWrittenWhileTheHelperStandsStill(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	write(t, h.conf+".image", oldDigest+"\n", 0o644)
	for _, fails := range []string{"NOJOIN=0", "NOJOIN=1"} {
		calls, out, err := h.run(t, "popcan-address", []string{"https://panel.example.com", h.conf}, "HERE=1", fails)
		if (err == nil) != (fails == "NOJOIN=0") {
			t.Errorf("%s: %v %s", fails, err, out)
		}
		stop, says, start := strings.Index(calls, "stop -t 30 popcan\n"), strings.Index(calls, "popcan@"+oldDigest+" helper address https://panel.example.com\n"), strings.Index(calls, "\nstart popcan\n")
		if stop < 0 || says < stop || start < says || strings.Contains(calls, "create") || strings.Contains(calls, "pull") {
			t.Errorf("%s: %s", fails, calls)
		}
	}
	write(t, h.conf, read(t, "popcan.conf")+"DATA="+h.data+"\n", 0o644)
	if calls, out, err := h.run(t, "popcan-address", []string{"https://panel.example.com", h.conf}); err == nil || calls != "" {
		t.Errorf("a server was given another address: %v %s %s", err, out, calls)
	}
	for kept, file := range map[string]string{"helper\n": h.conf + ".role", "{}": filepath.Join(h.data, "machine/role.json")} {
		write(t, file, kept, 0o644)
		if calls, out, err := h.run(t, "popcan-address", []string{"https://panel.example.com", h.conf}, "HERE=1", "NOJOIN=0"); err != nil || !strings.Contains(calls, " helper address https://panel.example.com\n") {
			t.Errorf("%s: %v %s %s", file, err, out, calls)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAWishForAnImageIsCarriedOut(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	h.wish(t, newDigest+"\n")
	look := func(env ...string) (string, string) {
		t.Helper()
		calls, out, err := h.run(t, "popcan-wishes", []string{h.conf, "once"}, env...)
		if err != nil {
			t.Fatal(err, out)
		}
		return calls, out
	}
	if calls, _ := look(); strings.Contains(calls, "create") {
		t.Errorf("a machine without a helper, after an uninstall, got one: %s", calls)
	}
	if calls, _ := look("HERE=1", "OFFLINE=1"); strings.Contains(calls, "create") || strings.Contains(calls, "stop") {
		t.Errorf("the helper was touched before the image was here: %s", calls)
	}
	calls, out := look("HERE=1")
	if !strings.Contains(calls, "pull -q ghcr.io/popcan-app/popcan@"+newDigest+"\n") || !strings.Contains(calls, "rm -f popcan-before\n") || read(t, h.conf+".image") != newDigest+"\n" {
		t.Fatalf("%s\n%s", out, calls)
	}
	if calls, _ = look("HERE=1"); calls != "" {
		t.Errorf("done twice: %s", calls)
	}
	if calls, _, _ = h.run(t, "popcan-server", []string{h.conf}, "HERE=1"); !strings.Contains(calls, "popcan@"+newDigest+" helper\n") {
		t.Errorf("a later start takes another image: %s", calls)
	}
}

func TestAHelperThatDoesNotWorkGoesBack(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"BROKEN=1", "SILENT=1"} {
		h := helperMachine(t)
		write(t, h.conf+".image", oldDigest+"\n", 0o644)
		h.wish(t, newDigest)
		calls, out, err := h.run(t, "popcan-wishes", []string{h.conf, "once"}, "HERE=1", fault)
		if err != nil || !strings.HasSuffix(calls, "rm -f popcan\nrename popcan-before popcan\nstart popcan\n") || read(t, h.conf+".image") != oldDigest+"\n" {
			t.Errorf("%s: %v %s\n%s", fault, err, out, calls)
		}
	}
	h := helperMachine(t)
	h.wish(t, newDigest)
	if calls, out, err := h.run(t, "popcan-wishes", []string{h.conf, "once"}, "ASIDE=1"); err != nil || !strings.Contains(calls, "\nrename popcan-before popcan\n") || !strings.Contains(calls, "\nstart popcan\n") {
		t.Errorf("cut off between two names: %v %s\n%s", err, out, calls)
	}
	h = helperMachine(t)
	if calls, out, err := h.run(t, "popcan-server", []string{h.conf}, "HERE=1", "ASIDE=1", "RUNS=true"); err != nil || !strings.Contains(calls, "rm -f popcan\nrename popcan-before popcan\n") {
		t.Errorf("cut off before the new one showed that it works: %v %s\n%s", err, out, calls)
	}
}

func TestAHostileWishDoesNothing(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"a name": "ghcr.io/other/image:main", "a short digest": "sha256:22", "more words": newDigest + " --privileged", "two lines": newDigest + "\n" + newDigest,
		"a command": "$(touch /tmp/x)", "capitals": strings.Replace(newDigest, "2", "A", 1), "nothing": "", "a zero": newDigest + "\x00", "far too long": strings.Repeat(newDigest, 1000),
	} {
		h := helperMachine(t)
		h.wish(t, text)
		if calls, out, err := h.run(t, "popcan-wishes", []string{h.conf, "once"}, "HERE=1"); err != nil || calls != "" {
			t.Errorf("%s: %v %s %s", name, err, out, calls)
		}
	}
	for _, link := range []string{"host", "host/image"} {
		h := helperMachine(t)
		away := t.TempDir()
		write(t, filepath.Join(away, "image"), newDigest, 0o644)
		target := away
		if link != "host" {
			target = filepath.Join(away, "image")
			if err := os.MkdirAll(filepath.Join(h.data, "host"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(target, filepath.Join(h.data, link)); err != nil {
			t.Fatal(err)
		}
		if calls, out, err := h.run(t, "popcan-wishes", []string{h.conf, "once"}, "HERE=1"); err != nil || calls != "" {
			t.Errorf("a link at %s was followed: %v %s %s", link, err, out, calls)
		}
	}
	h := helperMachine(t)
	write(t, h.conf, read(t, "popcan.conf")+"DATA="+h.data+"\n", 0o644)
	h.wish(t, newDigest)
	if calls, out, err := h.run(t, "popcan-wishes", []string{h.conf, "once"}, "HERE=1"); err != nil || calls != "" {
		t.Errorf("a server took a wish: %v %s %s", err, out, calls)
	}
}

func TestAMachineKeepsItsRole(t *testing.T) {
	t.Parallel()
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"popcan", "helper"} {
		dir := t.TempDir()
		if out, err := setup(t, "here='"+here+"' install_files", dir, role); err != nil || read(t, filepath.Join(dir, "etc/conf.d/popcan")) != read(t, role+".conf") {
			t.Fatalf("%s: %v %s", role, err, out)
		}
		for _, next := range []string{"popcan", "helper"} {
			if out, err := setup(t, "check_role", dir, next); (err == nil) != (next == role) {
				t.Errorf("%s set up again as %s: %v %s", role, next, err, out)
			}
		}
	}
	turned := t.TempDir()
	write(t, filepath.Join(turned, "etc/conf.d/popcan"), read(t, "popcan.conf"), 0o644)
	write(t, filepath.Join(turned, "etc/conf.d/popcan.role"), "helper\n", 0o644)
	if out, err := setup(t, "check_role", turned, "helper"); err != nil {
		t.Errorf("a server that helps now does not take the command of the panel: %v %s", err, out)
	}
	if out, err := setup(t, "check_role", t.TempDir(), "helper"); err != nil {
		t.Errorf("a fresh machine: %v %s", err, out)
	}
}

func TestServerAppsGoOnWhenTheMachineIsUpdated(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APK_ROOT", dir)
	calls := filepath.Join(dir, "calls")
	t.Setenv("CALLS", calls)
	write(t, filepath.Join(dir, "installed"), "podman-6.0.1-r0\n", 0o644)
	write(t, filepath.Join(dir, "etc/popcan/apps.conf"), "a\n", 0o644)
	write(t, filepath.Join(dir, "usr/local/sbin/popcan-apps"), "#!/bin/sh\necho \"popcan-apps $*\" >>\"$CALLS\"\n", 0o755)
	before, err := setup(t, "apps_state", dir)
	if err != nil {
		t.Fatal(err, before)
	}
	did := func(runs string) string {
		t.Helper()
		t.Setenv("RUNS", runs)
		write(t, calls, "", 0o644)
		if out, err := setup(t, "renew_apps", dir, strings.TrimSpace(before)); err != nil {
			t.Fatal(err, out)
		}
		return strings.ReplaceAll(strings.TrimSpace(read(t, calls)), "\n", ", ")
	}
	const ground, again = "popcan-apps-ground start, popcan-apps ground", ", popcan-apps restart"
	if got := did("yes"); got != ground {
		t.Error("nothing changed:", got)
	}
	write(t, filepath.Join(dir, "etc/popcan/apps.conf"), "b\n", 0o644)
	if got := did("yes"); got != ground+again {
		t.Error("another setting:", got)
	}
	if got := did(""); got != ground {
		t.Error("they do not run:", got)
	}
	write(t, filepath.Join(dir, "etc/popcan/apps.conf"), "a\n", 0o644)
	write(t, filepath.Join(dir, "usr/local/sbin/popcan-apps"), "#!/bin/sh\necho \"popcan-apps $*\" >>\"$CALLS\"\nmkdir -p \"$APK_ROOT/proc/self\"; echo '40 20 0:40 / /var/lib/popcan-disks ro - tmpfs x ro' >\"$APK_ROOT/proc/self/mountinfo\"\n", 0o755)
	if got := did("yes"); got != ground+again {
		t.Error("an engine from before the folder for disks goes on without it:", got)
	}
	if got := did("yes"); got != ground {
		t.Error("the folder was there already:", got)
	}
}

func TestPodmanRestartsOnlyWhenItChanged(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APK_ROOT", dir)
	write(t, filepath.Join(dir, "etc/conf.d/podman"), "a\n", 0o644)
	write(t, filepath.Join(dir, "etc/containers/containers.conf.d/popcan-engine.conf"), "b\n", 0o644)
	write(t, filepath.Join(dir, "installed"), "podman-6.0.1-r0\nmusl-1.2.6-r0\n", 0o644)
	note := func() {
		t.Helper()
		out, err := setup(t, "engine_state", dir)
		if err != nil {
			t.Fatal(err, out)
		}
		write(t, filepath.Join(dir, "run/popcan-engine"), out, 0o644)
	}
	changed := func(what string, want bool) {
		t.Helper()
		if out, err := setup(t, "engine_changed", dir); (err == nil) != want || out != "" {
			t.Errorf("%s: %v %s", what, err, out)
		}
	}
	changed("no note", true)
	note()
	changed("nothing", false)
	write(t, filepath.Join(dir, "installed"), "podman-6.0.1-r0\nmusl-1.2.7-r0\n", 0o644)
	changed("another package", false)
	write(t, filepath.Join(dir, "installed"), "podman-6.0.2-r0\n", 0o644)
	changed("a new Podman", true)
	note()
	write(t, filepath.Join(dir, "etc/containers/containers.conf.d/popcan-engine.conf"), "c\n", 0o644)
	changed("a new setting", true)
}

func TestUninstallOfAHelper(t *testing.T) {
	t.Parallel()
	m := aMachine(t)
	write(t, m.conf, read(t, "helper.conf")+"DATA="+m.data+"\n", 0o644)
	write(t, m.conf+".image", oldDigest, 0o644)
	if err := os.Remove(filepath.Join(m.data, "popcan.db")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(m.data, "machine/main.json"), "{}", 0o600)
	if _, out, err := m.uninstall(t, ""); err != nil || !strings.Contains(out, "in the panel of its Popcan") {
		t.Fatal(err, out)
	}
	if _, out, err := m.uninstall(t, "--purge"); err != nil {
		t.Fatal(err, out)
	}
	for _, gone := range []string{m.data, m.conf, m.conf + ".image", filepath.Join(m.root, "etc/init.d/popcan-wishes"), filepath.Join(m.root, "usr/local/sbin/popcan-join")} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s stays", gone)
		}
	}
}

func TestAHelperBecomesAServerOnTheSameImageAndBack(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	role := filepath.Join(h.data, "host/role")
	write(t, h.conf+".image", oldDigest+"\n", 0o644)
	write(t, filepath.Join(h.data, "machine/role.json"), "{}", 0o600)
	look := func(env ...string) string {
		t.Helper()
		calls, out, err := h.run(t, "popcan-wishes", []string{h.conf, "once"}, append([]string{"HERE=1", "RUNS=sha256id"}, env...)...)
		if err != nil {
			t.Fatal(err, out)
		}
		return calls
	}
	write(t, role, "server\n", 0o600)
	for _, fault := range []string{"BROKEN=1", "SILENT=1"} {
		if calls := look(fault); !strings.HasSuffix(calls, "rm -f popcan\nrename popcan-before popcan\nstart popcan\n") {
			t.Errorf("%s: %s", fault, calls)
		}
		if _, err := os.Stat(h.conf + ".role"); !os.IsNotExist(err) {
			t.Error("a server that never ran is kept", err)
		}
	}
	calls := look()
	for _, want := range []string{" -p 0.0.0.0:8080:8080 ", " -p 0.0.0.0:8081:8081 ", " -p 0.0.0.0:20000:20000/udp ", " -p 0.0.0.0:20001:20001/udp ", " -p 0.0.0.0:8100-8163:8100-8163 ", " sha256id\n"} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "pull") || strings.Contains(calls, "doctor") || read(t, h.conf+".role") != "server\n" {
		t.Error(calls)
	}
	if calls = look(); strings.Contains(calls, "create") {
		t.Errorf("done twice: %s", calls)
	}
	h.wish(t, newDigest)
	if calls = look(); !strings.Contains(calls, " ghcr.io/popcan-app/popcan@"+newDigest+"\n") || !strings.Contains(calls, " -p ") {
		t.Errorf("a server that stands aside does not follow the version of the main one: %s", calls)
	}
	write(t, role, "helper\n", 0o600)
	if calls = look(); !strings.Contains(calls, " sha256id helper\n") || strings.Contains(calls, " -p ") || read(t, h.conf+".role") != "helper\n" {
		t.Error(calls)
	}
	for _, text := range []string{"server helper", "root", "server\nhelper", ""} {
		write(t, role, text, 0o600)
		if calls = look(); strings.Contains(calls, "create") {
			t.Errorf("%q: %s", text, calls)
		}
	}
}

func TestTheMainServerOfAHelpersMachineIsAnOrdinaryOne(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	write(t, h.conf+".role", "server\n", 0o644)
	write(t, h.conf+".image", oldDigest+"\n", 0o644)
	calls, out, err := h.run(t, "popcan-server", []string{h.conf})
	if err != nil || !strings.Contains(calls, "pull -q ghcr.io/popcan-app/popcan:main\n") || strings.Contains(calls, oldDigest) || !strings.Contains(calls, "doctor") {
		t.Errorf("%v %s\n%s", err, out, calls)
	}
	if calls, out, err = h.run(t, "popcan-join", []string{"https://panel.example.com", "PCJ1-X", h.conf}); err == nil || calls != "" {
		t.Errorf("the main server joined another one: %v %s\n%s", err, out, calls)
	}
}
