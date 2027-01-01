package host

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// systemApk has one tool, which update changes, and a kernel, which only its name changes. $WORLD holds the versions.
const systemApk = `while :; do case "$1" in --wait | --cache-dir) shift 2 ;; --network=no) shift ;; *) break ;; esac; done
echo "apk $*" >>"$CALLS"
tool="$(cat "$WORLD/tool")" kernel="$(cat "$WORLD/kernel")"
case "$*" in
update) [ ! -e "$WORLD/offline" ] ;;
"info -e busybox") ;;
"info -e podman") exit 1 ;;
"list --upgradeable")
	[ "$tool" = 2 ] || echo "tool-1.2.0-r1 x86_64 {tools} (MIT AND BSD-2-Clause) [upgradable from: tool-1.1.0-r9]"
	[ "$kernel" = 2 ] || echo "linux-lts-7.3.12-r0 x86_64 {linux-lts} (GPL-2.0-only) [upgradable from: linux-lts-7.3.11-r0]"
	;;
"upgrade -s --ignore linux-lts") [ "$tool" = 2 ] || echo "( 1/16) Upgrading tool (1.1.0-r9 -> 1.2.0-r1)" ;;
"upgrade -s linux-lts") [ "$kernel" = 2 ] || echo "(1/1) Upgrading linux-lts (7.3.11-r0 -> 7.3.12-r0)" ;;
"upgrade "*" --ignore linux-lts")
	[ ! -e "$WORLD/broken" ] || exit 1
	echo 2 >"$WORLD/tool"; echo new >"$ROOT/usr/bin/tool"; echo new >"$ROOT/usr/bin/tool-more" ;;
"upgrade "*" linux-lts")
	echo 2 >"$WORLD/kernel"; rm -rf "$ROOT/lib/modules/old"; mkdir -p "$ROOT/lib/modules/new"
	echo new >"$ROOT/lib/modules/new/m"; echo new >"$ROOT/boot/vmlinuz-lts"; echo new >"$ROOT/usr/share/kernel/lts/kernel.release"
	echo "${BINDER:-CONFIG_ANDROID_BINDER_IPC=y}" >"$ROOT/boot/config-new"
	printf 'lib/modules/new/m\n' >"$ROOT/boot/initramfs-lts" ;;
"info -L tool") printf 'tool contains:\nusr/bin/tool\n'; [ "$tool" = 1 ] || echo usr/bin/tool-more ;;
"info -L linux-lts") printf 'linux-lts contains:\nboot/vmlinuz-lts\nusr/share/kernel/lts/kernel.release\n'
	if [ "$kernel" = 1 ]; then echo lib/modules/old/m; else printf 'lib/modules/new/m\nboot/config-new\n'; fi ;;
"info -v") echo "tool-$tool linux-lts-$kernel" ;;
"info -e "*) exit 1 ;;
esac`

// tarOf refuses to unpack while there is no room.
const tarOf = `case "$*" in *-xpf*) [ ! -e "$WORLD/full" ] || exit 1 ;; esac; exec /usr/bin/tar "$@"`

type aSystem struct{ root, conf, world, calls string }

func systemMachine(t *testing.T) aSystem {
	t.Helper()
	root := t.TempDir()
	m := aSystem{root, filepath.Join(root, "etc/conf.d/popcan"), filepath.Join(root, "world"), filepath.Join(root, "calls")}
	for path, text := range map[string]string{
		"etc/conf.d/popcan": "LISTEN=127.0.0.1:8080\nDATA=" + root + "/data\n", "etc/alpine-release": "3.25.1\n", "proc/devices": "10 binder\n", "proc/pressure/io": "",
		"world/tool": "1", "world/kernel": "1", "usr/bin/tool": "old\n", "lib/apk/db/installed": "old\n", "lib/modules/old/m": "old\n",
		"boot/vmlinuz-lts": "old\n", "boot/initramfs-lts": "lib/modules/old/m\n", "usr/share/kernel/lts/kernel.release": "old\n", "run/popcan-host/x": "",
	} {
		write(t, filepath.Join(root, path), text, 0o644)
	}
	return m
}

func (m aSystem) run(t *testing.T, word, number string, env ...string) (report, calls string) {
	t.Helper()
	return m.runs(t, sbin+"popcan-system", word, number, env...)
}

func (m aSystem) tellsFrom(t *testing.T, script string) string {
	t.Helper()
	report, calls := m.runs(t, script, "tell", "")
	if strings.Contains(calls, "apk update") {
		t.Error("it asked Alpine", calls)
	}
	return report
}

func (m aSystem) runs(t *testing.T, script, word, number string, env ...string) (report, calls string) {
	t.Helper()
	write(t, m.calls, "", 0o644)
	cmd := exec.Command("sh", script, word, m.conf, number, m.root)
	cmd.Env = append(programs(t, map[string]string{
		"apk": systemApk, "id": "echo 0", "flock": `[ "$*" != "-n 8" ] || { echo "disks rest" >>"$CALLS"; [ "$(grep -c "disks rest" "$CALLS")" -gt 2 ]; }`, "sleep": "", "sync": "", "uname": `echo "${RUNS:-old}"`, "reboot": `echo reboot >>"$CALLS"`,
		"timeout": `shift; exec "$@"`, "podman": `echo "podman $*" >>"$CALLS"; case "$*" in "container inspect"*) echo true ;; esac`,
		"wget": `[ -z "${SICK:-}" ] || ! grep -q "$SICK" "$ROOT/usr/bin/tool" "$ROOT/boot/vmlinuz-lts"`,
		"df":   `printf 'x\nx 1 1 %s 1 x\n' "${FREE:-9000000}"`, "zcat": `exec cat "$1"`, "cpio": "cat", "mkinitfs": "exit 1", "tar": tarOf,
		"rc-service": `echo "rc-service $*" >>"$CALLS"`, "grep": `case "$*" in *deleted*) exit 1 ;; esac; exec /usr/bin/grep "$@"`,
	}), append([]string{"CALLS=" + m.calls, "ROOT=" + m.root, "WORLD=" + m.world}, env...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(word, err, string(out), read(t, filepath.Join(m.root, "var/log/popcan-system.log")))
	}
	return read(t, filepath.Join(m.root, "run/popcan-host/system")), read(t, m.calls)
}

func (m aSystem) has(t *testing.T, path, want string) {
	t.Helper()
	if got := strings.TrimSpace(read(t, filepath.Join(m.root, path))); got != want {
		t.Errorf("%s has %q and not %q", path, got, want)
	}
}

func (m aSystem) gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(m.root, path)); err == nil {
		t.Errorf("%s is still there", path)
	}
}

func contains(t *testing.T, text string, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if !strings.Contains(text, l) {
			t.Errorf("no %q in\n%s", l, text)
		}
	}
}

func TestSystemTellsWhatWaits(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	report, _ := m.run(t, "look", "5")
	contains(t, report, "alpine 3.25.1\n", "kernel old\n", "wish look 5\n", "ended ok ", "package tool 1.1.0-r9 1.2.0-r1 tools\n", "package linux-lts 7.3.11-r0 7.3.12-r0 linux-lts\n")
	if _, calls := m.run(t, "look", "5"); calls != "" {
		t.Error("a number was done twice:", calls)
	}
	if _, calls := m.run(t, "daily", ""); calls != "" {
		t.Error("it asked twice a day:", calls)
	}
	write(t, filepath.Join(m.world, "offline"), "", 0o644)
	report, _ = m.run(t, "look", "6")
	contains(t, report, "failed ", "ended offline ", "package tool ")
	if report, _ = m.run(t, "settle", "", "RUNS=other"); !strings.Contains(report, "restart kernel\n") {
		t.Error("the running kernel has no modules:", report)
	}
}

func TestSystemInstallsAllButTheKernel(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	report, calls := m.run(t, "update", "7")
	contains(t, report, "ended ok ", "package linux-lts ")
	if strings.Contains(report, "package tool") || strings.Contains(calls, "reboot") {
		t.Error(report, calls)
	}
	m.has(t, "usr/bin/tool", "new")
	m.has(t, "boot/vmlinuz-lts", "old")
	m.gone(t, "var/lib/popcan-system/before")
}

func TestSystemPutsPackagesBackThatDoNotWork(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	report, calls := m.run(t, "update", "8", "SICK=new")
	contains(t, report, "ended went-back ", "back packages ")
	m.has(t, "usr/bin/tool", "old")
	m.gone(t, "usr/bin/tool-more")
	m.gone(t, "var/lib/popcan-system/trial")
	if strings.Contains(calls, "reboot") {
		t.Error(calls)
	}
}

func TestSystemChangesNothingWhenItCannot(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ word, env, code string }{
		{"update", "SICK=old", "unwell"},
		{"restart", "SICK=old", "unwell"},
		{"update", "FREE=1000", "disk-full"},
		{"restart", "FREE=1000", "boot-full"},
		{"restart", "BINDER=no", "no-kernel"},
	} {
		m := systemMachine(t)
		m.run(t, "look", "1")
		report, calls := m.run(t, tt.word, "9", tt.env)
		contains(t, report, "ended "+tt.code+" ")
		if strings.Contains(calls, "reboot") || strings.Contains(calls, "podman stop") {
			t.Errorf("%v: %s", tt, calls)
		}
		m.has(t, "usr/bin/tool", "old")
		m.has(t, "boot/vmlinuz-lts", "old")
		m.has(t, "lib/modules/old/m", "old")
		m.gone(t, "lib/modules/new")
	}
}

func TestSystemRestartsWithANewKernelAndKeepsItWhenAllWorks(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	m.run(t, "look", "1")
	report, calls := m.run(t, "restart", "10")
	contains(t, report, "doing restart\n")
	contains(t, calls, "reboot\n")
	if rest := strings.LastIndex(calls, "disks rest\ndisks rest\n"); rest < 0 || rest > strings.Index(calls, "podman stop") {
		t.Error("it does not wait for an order on a disk:", calls)
	}
	if server, phone := strings.Index(calls, "podman stop -t 30 popcan"), strings.Index(calls, "label=app.popcan.device"); server < 0 || phone < server {
		t.Error("the phone ends before the server:", calls)
	}
	m.has(t, "var/lib/popcan-system/trial", "kernel 7.3.12-r0")
	report, calls = m.run(t, "settle", "", "RUNS=new")
	contains(t, report, "ended ok ", "kernel new\n")
	if strings.Contains(calls, "reboot") || strings.Contains(report, "restart kernel") {
		t.Error(report, calls)
	}
	m.has(t, "boot/vmlinuz-lts", "new")
	m.gone(t, "var/lib/popcan-system/before")
}

func TestSystemGoesBackToTheKernelOfBefore(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	m.run(t, "look", "1")
	m.run(t, "restart", "11")
	_, calls := m.run(t, "settle", "", "RUNS=new", "SICK=new")
	contains(t, calls, "reboot\n")
	m.has(t, "boot/vmlinuz-lts", "old")
	m.has(t, "boot/initramfs-lts", "lib/modules/old/m")
	m.has(t, "lib/modules/old/m", "old")
	m.gone(t, "lib/modules/new")
	m.gone(t, "boot/config-new")
	report, calls := m.run(t, "settle", "")
	contains(t, report, "ended went-back ", "back 7.3.12-r0 ")
	if strings.Contains(calls, "reboot") {
		t.Error("it restarts again and again:", calls)
	}
}

func TestSystemKeepsTheOnlyWayBackUntilItWorked(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	m.run(t, "look", "1")
	full := filepath.Join(m.world, "full")
	write(t, full, "", 0o644)
	report, calls := m.run(t, "restart", "13", "BINDER=no")
	contains(t, report, "ended no-way-back ")
	m.has(t, "var/lib/popcan-system/before/names", "linux-lts")
	if strings.Contains(calls, "reboot") {
		t.Error("restarted into a kernel that runs no phone:", calls)
	}
	report, calls = m.run(t, "restart", "14", "BINDER=no")
	contains(t, report, "ended no-way-back ")
	if strings.Contains(calls, "reboot") || strings.Contains(calls, "apk upgrade") {
		t.Error(calls)
	}
	if err := os.Remove(full); err != nil {
		t.Fatal(err)
	}
	_, calls = m.run(t, "restart", "15", "BINDER=no")
	contains(t, calls, "reboot\n")
	m.has(t, "boot/vmlinuz-lts", "old")
	m.has(t, "lib/modules/old/m", "old")
	report, _ = m.run(t, "settle", "")
	contains(t, report, "ended went-back ", "back 7.3.12-r0 ")
	m.gone(t, "var/lib/popcan-system/before")
}

func TestSystemDoesNotReplaceTheFilesOfWorkThatIsNotOver(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	state := filepath.Join(m.root, "var/lib/popcan-system")
	write(t, filepath.Join(state, "trial"), "begun\n", 0o600)
	report, calls := m.run(t, "update", "16")
	contains(t, report, "ended cut-off ")
	if strings.Contains(calls, "apk upgrade") {
		t.Error(calls)
	}
	write(t, filepath.Join(state, "trial"), "kernel 7.3.12-r0\n", 0o600)
	if _, calls = m.run(t, "update", "17"); strings.Contains(calls, "apk upgrade") || !strings.Contains(calls, "reboot") {
		t.Error("a new kernel waits for its first start:", calls)
	}
	m.has(t, "var/lib/popcan-system/trial", "kernel 7.3.12-r0")
}

func TestSystemDoesAWishOnceAlsoAfterAnotherByHand(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	m.run(t, "restart", "18")
	m.run(t, "settle", "")
	m.run(t, "look", "")
	if _, calls := m.run(t, "restart", "18"); calls != "" {
		t.Error("the last wish of the server was done again:", calls)
	}
}

func TestSystemSaysThatAnUpdateWasCutOff(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	state := filepath.Join(m.root, "var/lib/popcan-system")
	write(t, filepath.Join(state, "wish"), "update 12\n", 0o600)
	write(t, filepath.Join(state, "trial"), "begun\n", 0o600)
	report, _ := m.run(t, "settle", "")
	contains(t, report, "ended cut-off ")
}

func TestWishesHandOnlyAWordAndANumberToTheSystem(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	for wish, want := range map[string]string{
		"look 1\n": "popcan-system look ", "update 1234567890123\n": "popcan-system update ", "restart 9\n": "popcan-system restart ",
		"restart\n": "", "restart 9 now\n": "", "restart $(reboot)\n": "", "update -1\n": "", "settle 1\n": "", "update 12345678901234567\n": "", "look 1\nupdate 2\n": "", "\n": "", "* 1\n": "",
	} {
		write(t, h.log, "", 0o644)
		write(t, filepath.Join(h.data, "host/system"), wish, 0o600)
		cmd := exec.Command("sh", sbin+"popcan-wishes", h.conf, "once")
		cmd.Env = append(programs(t, map[string]string{"setsid": `case "$1" in */popcan-disks) ;; *) echo "$*" >>"$CALLS" ;; esac`, "timeout": `shift; exec "$@"`, "rc-service": "exit 1", "podman": "exit 1", "sleep": "", "ip": ""}), "CALLS="+h.log)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		// The loop does not wait for it.
		for range 200 {
			if want == "" || read(t, h.log) != "" {
				break
			}
			if err := exec.Command("sleep", "0.02").Run(); err != nil {
				t.Fatal(err)
			}
		}
		if got := read(t, h.log); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: %q", wish, got)
		}
	}
}
