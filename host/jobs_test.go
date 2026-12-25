package host

import (
	"bytes"
	"errors"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const sbin = "root/usr/local/sbin/"

func fill(t *testing.T, path string, size int, at time.Time) {
	t.Helper()
	b := bytes.Repeat([]byte("a"), size)
	if size > 0 {
		b[size-1] = 'z'
	}
	write(t, path, string(b), 0o644)
	if !at.IsZero() {
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

func usedKiB(t *testing.T, root string) int {
	t.Helper()
	out, err := exec.Command("du", "-sk", "--", root).Output()
	if err != nil {
		t.Fatal(err)
	}
	kb, err := strconv.Atoi(strings.Fields(string(out))[0])
	if err != nil {
		t.Fatal(err)
	}
	return kb
}

func TestTheLogsStayWithinTheirBudget(t *testing.T) {
	t.Parallel()
	const script = "root/etc/periodic/hourly/popcan-logs"
	logs := t.TempDir()
	old := time.Now().Add(-4 * 24 * time.Hour)
	for _, name := range []string{"syslog", "kern.log", "auth.log", "messages", "cloud-init.log", "cloud-init-output.log", "popcan-setup.log", "apk/history.log", "chrony/tracking.log", "podman/podman.log", "lima-guestagent.log", "daemon.log"} {
		fill(t, filepath.Join(logs, name), 600<<10, time.Time{})
	}
	fill(t, filepath.Join(logs, "btmp"), 1<<20, time.Time{})
	fill(t, filepath.Join(logs, "sysstat/sa19"), 300<<10, time.Time{})
	fill(t, filepath.Join(logs, "lastlog"), 10, old)
	fill(t, filepath.Join(logs, "crond.log"), 100<<10, old)
	fill(t, filepath.Join(logs, "wtmp"), 10<<10, old)
	for _, name := range []string{"messages.0", "syslog.1", "apk.log.2.gz", "kern.log.old"} {
		fill(t, filepath.Join(logs, name), 10, time.Time{})
	}
	quiet, err := os.Stat(filepath.Join(logs, "crond.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script, logs)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, gone := range []string{"messages.0", "syslog.1", "apk.log.2.gz", "kern.log.old"} {
		if _, err := os.Stat(filepath.Join(logs, gone)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s stayed", gone)
		}
	}
	for _, emptied := range []string{"crond.log", "wtmp"} {
		st, err := os.Stat(filepath.Join(logs, emptied))
		if err != nil {
			t.Fatalf("%s was deleted, not emptied in place: %v", emptied, err)
		}
		if st.Size() != 0 {
			t.Errorf("%s untouched for 3 days kept %d bytes", emptied, st.Size())
		}
	}
	if st, _ := os.Stat(filepath.Join(logs, "crond.log")); !os.SameFile(quiet, st) {
		t.Error("crond.log is a new file; a daemon holding the old one writes into a deleted inode")
	}
	if b := read(t, filepath.Join(logs, "lastlog")); len(b) != 10 {
		t.Error("lastlog changed")
	}
	if used := usedKiB(t, logs); used > 2048 {
		t.Errorf("%d KiB of logs, want at most 2048", used)
	}
	cut := 0
	for _, name := range []string{"syslog", "kern.log", "auth.log", "messages"} {
		b := read(t, filepath.Join(logs, name))
		if len(b) > 0 && b[len(b)-1] != 'z' {
			t.Errorf("%s lost its newest lines", name)
		}
		if len(b) > 0 && len(b) < 600<<10 {
			cut++
		}
	}
	if cut == 0 {
		t.Error("no text log kept its newest lines")
	}
	if matches, _ := filepath.Glob(filepath.Join(logs, "*.trim")); len(matches) != 0 {
		t.Error("temporary files left", matches)
	}

	small := t.TempDir()
	fill(t, filepath.Join(small, "messages"), 900<<10, time.Time{})
	cmd = exec.Command("sh", script, small)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if b := read(t, filepath.Join(small, "messages")); len(b) != 900<<10 {
		t.Error("cut a log while all logs fit")
	}
}

func TestTheDailyCleaning(t *testing.T) {
	t.Parallel()
	tmp, done := t.TempDir(), filepath.Join(t.TempDir(), "done")
	old := time.Now().Add(-4 * 24 * time.Hour)
	clean := func() {
		t.Helper()
		cmd := exec.Command("sh", "root/etc/periodic/hourly/popcan-clean", tmp, done)
		cmd.Env = programs(t, map[string]string{"podman": "", "fstrim": "", "rm": ""})
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	fill(t, filepath.Join(tmp, "stale"), 0, old)
	fill(t, filepath.Join(tmp, "fresh"), 0, time.Now())
	clean()
	if _, err := os.Stat(filepath.Join(tmp, "stale")); !errors.Is(err, os.ErrNotExist) {
		t.Error("stale temporary file stayed")
	}
	if _, err := os.Stat(filepath.Join(tmp, "fresh")); err != nil {
		t.Error("fresh temporary file went")
	}

	fill(t, filepath.Join(tmp, "later"), 0, old)
	clean()
	if _, err := os.Stat(filepath.Join(tmp, "later")); err != nil {
		t.Error("it cleaned twice in a day")
	}
	if err := os.Chtimes(done, old, old); err != nil {
		t.Fatal(err)
	}
	clean()
	if _, err := os.Stat(filepath.Join(tmp, "later")); !errors.Is(err, os.ErrNotExist) {
		t.Error("it did not clean on the next day")
	}
}

func TestPodmanSockKeepsEveryNewSocketOpenToTheGroup(t *testing.T) {
	t.Parallel()
	g, err := user.LookupGroupId(strconv.Itoa(os.Getgid()))
	if err != nil {
		t.Skip(err)
	}
	dir, err := os.MkdirTemp("", "pc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	rundir := filepath.Join(dir, "podman")
	if err := os.Mkdir(rundir, 0o755); err != nil {
		t.Fatal(err)
	}
	sock, link := filepath.Join(rundir, "podman.sock"), filepath.Join(dir, "docker.sock")
	listen := func() net.Listener {
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(sock, 0o600); err != nil {
			t.Fatal(err)
		}
		return ln
	}
	ln := listen()
	cmd := exec.Command("sh", sbin+"popcan-podman-sock", rundir, link, g.Name)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	opened := func(what string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			st, err := os.Stat(sock)
			target, _ := os.Readlink(link)
			if err == nil && st.Mode().Perm() == 0o660 && target == sock {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: socket %v %v, link %q", what, st.Mode(), err, target)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	opened("first start")
	ln.Close()
	os.Remove(sock)
	os.Remove(link)
	ln = listen()
	defer ln.Close()
	opened("after Podman made a new socket")
}

func TestPodmanSockRunsBesidePodman(t *testing.T) {
	t.Parallel()
	got := read(t, "root/etc/init.d/podman-sock")
	if strings.Contains(got, "need podman") {
		t.Error("podman-sock needs podman, so one container that fails in podman's start_post keeps the socket 0600 root:root")
	}
	for _, want := range []string{"\tafter podman\n", "supervisor=supervise-daemon\n", "command=/usr/local/sbin/popcan-podman-sock\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("podman-sock lacks %q", want)
		}
	}
}
