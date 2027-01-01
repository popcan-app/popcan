package host

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type appsMachine struct{ root, conf, data, log string }

func forApps(t *testing.T) appsMachine {
	t.Helper()
	root := t.TempDir()
	m := appsMachine{root, filepath.Join(root, "conf"), filepath.Join(root, "data"), filepath.Join(root, "calls")}
	write(t, m.conf, read(t, "popcan.conf")+"DATA="+m.data+"\n", 0o644)
	write(t, filepath.Join(root, "proc/meminfo"), "MemTotal:        4194304 kB\nMemFree: 1 kB\n", 0o644)
	write(t, filepath.Join(root, "etc/resolv.conf"), "search lan\nnameserver 192.168.1.1\nnameserver fe80::1\nnameserver 8.8.8.8\n", 0o644)
	for _, d := range []string{"run/popcan-host", "sys/fs/cgroup/popcan-apps/engine"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func (m appsMachine) run(t *testing.T, script string, args []string, env ...string) (calls, out string, err error) {
	t.Helper()
	write(t, m.log, "", 0o644)
	cmd := exec.Command("sh", append([]string{"-c", `umask 077; exec sh "$@"`, "sh", script}, args...)...)
	note := func(name string) string { return `echo "` + name + ` $*" >>"$CALLS"; ` }
	cmd.Env = append(programs(t, map[string]string{
		"id": "echo 0", "timeout": `shift; exec "$@"`, "sleep": "", "chown": "",
		"nft":         note("nft") + `case "$1" in -f) cat >>"$CALLS"; [ "${NOFENCE:-}" != 1 ] ;; list) [ "${FENCED:-}" = 1 ] ;; esac`,
		"podman":      `echo "${PHONE:-}"`,
		"su-exec":     note("su-exec"),
		"setsid":      "",
		"rc-service":  note("rc-service") + `case "$*" in *status) [ "${RUNS:-}" = 1 ] ;; *start) [ "${BROKEN:-}" != 1 ] ;; esac`,
		"popcan-apps": "",
	}), append(env, "CALLS="+m.log)...)
	b, err := cmd.CombinedOutput()
	return read(t, m.log), string(b), err
}

func (m appsMachine) apps(t *testing.T, what string, env ...string) (calls, out string, err error) {
	t.Helper()
	return m.run(t, sbin+"popcan-apps", []string{what, m.conf, m.root}, env...)
}

func TestTheFenceKnowsTheMachinesAddresses(t *testing.T) {
	t.Parallel()
	m := forApps(t)
	write(t, filepath.Join(m.data, "host/addresses"), "203.0.114.7\n1.2.3.4 } accept\n999.1.1.1\nfe80::1\n1.2.3\n1.2.3.4.\n01.2.3.4\n$(id)\n203.0.114.7\n", 0o600)
	calls, out, err := m.apps(t, "fence")
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{
		"meta skuid { 2100, 1000000-2048575 } jump apps\n", "meta nfproto ipv6 reject\n", "ip daddr { 192.168.1.1,8.8.8.8 } meta l4proto { tcp, udp } th dport 53 accept\n",
		"fib daddr type { local, broadcast, anycast, multicast } reject\n", "ip daddr { 203.0.114.7 } reject\n", "192.168.0.0/16",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "1.2.3") || strings.Contains(calls, "999") || strings.Contains(calls, "$") {
		t.Errorf("a line that is no address:\n%s", calls)
	}
	if strings.Index(calls, "dport 53 accept") > strings.Index(calls, "fib daddr") {
		t.Error("names cannot be asked")
	}
	if err := os.Remove(filepath.Join(m.root, "etc/resolv.conf")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(m.data, "host/addresses")); err != nil {
		t.Fatal(err)
	}
	if calls, out, err := m.apps(t, "fence"); err != nil || strings.Contains(calls, "accept\n") || strings.Contains(calls, "{  }") || !strings.Contains(calls, "fib daddr") {
		t.Errorf("without a resolver: %v %s\n%s", err, out, calls)
	}
}

func TestNoFenceNoEngine(t *testing.T) {
	t.Parallel()
	m := forApps(t)
	if calls, out, err := m.apps(t, "engine"); err == nil || strings.Contains(calls, "su-exec") || !strings.Contains(out, "no fence") {
		t.Errorf("%v %s %s", err, out, calls)
	}
	calls, out, err := m.apps(t, "engine", "FENCED=1")
	if err != nil || !strings.Contains(calls, "su-exec popcan-apps env -i PATH=/usr/local/sbin:") {
		t.Errorf("%v %s %s", err, out, calls)
	}
	if !strings.Contains(read(t, "root/etc/init.d/popcan-apps"), "need popcan-apps-fence\n") {
		t.Error("the service starts without the fence")
	}
}

func TestAnEngineBeginsWithoutWhatIsLeftOfTheOneBefore(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		app  string
		ends bool
	}{"no app": {"populated 0\nfrozen 0\n", true}, "an app runs": {"populated 1\nfrozen 0\n", false}} {
		m := forApps(t)
		group := filepath.Join(m.root, "sys/fs/cgroup/popcan-apps")
		left := exec.Command("sleep", "60")
		if err := left.Start(); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(group, "engine/cgroup.procs"), strconv.Itoa(left.Process.Pid)+"\n", 0o644)
		write(t, filepath.Join(group, "e0123/cgroup.events"), c.app, 0o644)
		calls, out, err := m.apps(t, "engine", "FENCED=1")
		_ = left.Process.Signal(os.Interrupt)
		_ = left.Wait()
		if ended := strings.Contains(left.ProcessState.String(), "killed"); err != nil || ended != c.ends || strings.Contains(calls, "pause.pid\n") != c.ends || !strings.Contains(calls, "su-exec popcan-apps") {
			t.Errorf("%s: %v %s %v\n%s", name, err, out, left.ProcessState, calls)
		}
	}
}

func TestAfterAnEndTheNextEngineGetsACgroupOfItsOwn(t *testing.T) {
	t.Parallel()
	m := forApps(t)
	group := filepath.Join(m.root, "sys/fs/cgroup/popcan-apps")
	write(t, filepath.Join(group, "cgroup.kill"), "", 0o644)
	if err := os.Chmod(filepath.Join(group, "engine"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, out, err := m.apps(t, "kill")
	st, serr := os.Stat(filepath.Join(group, "engine"))
	if err != nil || serr != nil || st.Mode().Perm() != 0o755 || read(t, filepath.Join(group, "cgroup.kill")) != "1\n" {
		t.Errorf("%v %v %v %s", err, serr, st, out)
	}
}

func TestTheAppsLeaveThePhoneItsMemory(t *testing.T) {
	t.Parallel()
	most := func(m appsMachine) string {
		return read(t, filepath.Join(m.root, "sys/fs/cgroup/popcan-apps/memory.max"))
	}
	for phone, want := range map[string]string{"": "3328M\n", "id": "1536M\n"} {
		m := forApps(t)
		if _, out, err := m.apps(t, "memory", "PHONE="+phone); err != nil || most(m) != want {
			t.Errorf("phone %q: %v %s %q", phone, err, out, most(m))
		}
	}
	m := forApps(t)
	if _, _, err := m.apps(t, "memory"); err != nil || read(t, filepath.Join(m.root, "run/popcan-host/apps")) != "memory=3489660928\n" {
		t.Error(err, read(t, filepath.Join(m.root, "run/popcan-host/apps")))
	}
	if st, err := os.Stat(filepath.Join(m.root, "run/popcan-host/apps")); err != nil || st.Mode().Perm() != 0o644 {
		t.Errorf("the server cannot read it: %v %v", st, err)
	}
	write(t, filepath.Join(m.root, "proc/meminfo"), "MemTotal: 3000000 kB\n", 0o644)
	if _, out, err := m.apps(t, "memory", "PHONE=id"); err == nil || !strings.Contains(out, "too small") {
		t.Errorf("a small machine: %v %s", err, out)
	}
}

func TestTheWishForApps(t *testing.T) {
	t.Parallel()
	m := forApps(t)
	helpers := t.TempDir()
	write(t, filepath.Join(helpers, "popcan-wishes"), read(t, sbin+"popcan-wishes"), 0o755)
	write(t, filepath.Join(helpers, "popcan-apps"), `#!/bin/sh
echo "popcan-apps $1" >>"$CALLS"
case "$1" in fenced) [ "${FENCED:-}" = 1 ] ;; fence) [ "${NOFENCE:-}" != 1 ] ;; esac
`, 0o755)
	look := func(word string, env ...string) string {
		t.Helper()
		write(t, filepath.Join(m.data, "host/apps"), word, 0o600)
		calls, out, err := m.run(t, filepath.Join(helpers, "popcan-wishes"), []string{m.conf, "once", filepath.Join(m.root, "etc/resolv.conf")}, env...)
		if err != nil {
			t.Fatal(err, out)
		}
		return calls
	}
	if calls := look("on\n"); !strings.Contains(calls, "rc-service -q popcan-apps start\npopcan-apps fence\npopcan-apps memory\n") {
		t.Error(calls)
	}
	if calls := look("on\n", "BROKEN=1"); strings.Contains(calls, "popcan-apps memory") {
		t.Errorf("an engine that does not start: %s", calls)
	}
	if calls := look("on", "RUNS=1", "NOFENCE=1"); !strings.HasSuffix(calls, "popcan-apps fence\npopcan-apps kill\nrc-service -q popcan-apps stop\n") {
		t.Errorf("apps run on without the fence: %s", calls)
	}
	if calls := look("off\n", "RUNS=1"); !strings.HasSuffix(calls, "rc-service -q popcan-apps stop\n") {
		t.Error(calls)
	}
	for _, word := range []string{"", "off"} {
		if calls := look(word); strings.Contains(calls, "start") || strings.Contains(calls, "popcan-apps f") {
			t.Errorf("%q: %s", word, calls)
		}
	}
	for _, word := range []string{"on --privileged", "on\noff", "ON", "$(id)"} {
		if calls := look(word, "RUNS=1"); calls != "" {
			t.Errorf("%q: %s", word, calls)
		}
	}
}
