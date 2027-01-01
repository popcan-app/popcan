package host

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// filesPodman is the podman of the other tests with an image that has files for the machine.
var filesPodman = `case "$*" in "$HOLD_AT"*) echo >"$HOLD.in"; until [ -e "$HOLD.go" ]; do /bin/sleep 0.05; done ;; esac
` + strings.Replace(podman, `case "$1 $2" in`, `case "$1 $2" in
"image mount") echo "$IMAGE_AT" ;;
"image unmount") ;;
"image inspect") echo sha256:abc ;;`, 1)

type aMachineWithFiles struct{ root, conf, image, calls string }

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	if err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		st, err := d.Info()
		if err == nil {
			rel, _ := filepath.Rel(from, p)
			write(t, filepath.Join(to, rel), read(t, p), st.Mode())
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

const newLine = "# of the new image\n"

// withFiles is a machine set up with the files of this folder, and an image that brings another popcan-apps, an unknown
// script, newer settings of the kernel and, against the rule, settings of the owner.
func withFiles(t *testing.T) aMachineWithFiles {
	t.Helper()
	dir := t.TempDir()
	m := aMachineWithFiles{filepath.Join(dir, "root"), filepath.Join(dir, "root/etc/conf.d/popcan"), filepath.Join(dir, "image"), filepath.Join(dir, "calls")}
	host := filepath.Join(m.image, "usr/local/share/popcan/host")
	for _, to := range []string{m.root, host} {
		copyTree(t, "root", to)
		write(t, filepath.Join(to, "usr/local/lib/popcan/packages"), read(t, "packages"), 0o644)
		// These need root and a kernel. What counts is that they are called.
		for _, s := range []string{"popcan-apps", "popcan-system"} {
			write(t, filepath.Join(to, "usr/local/sbin", s), "#!/bin/sh\necho \"$(basename \"$0\") $*\" >>\"$CALLS\"\n", 0o755)
		}
	}
	write(t, filepath.Join(host, "usr/local/sbin/popcan-apps"), read(t, filepath.Join(host, "usr/local/sbin/popcan-apps"))+newLine, 0o755)
	write(t, filepath.Join(host, "usr/local/sbin/popcan-more"), "#!/bin/sh\n", 0o755)
	write(t, filepath.Join(host, "etc/sysctl.d/popcan.conf"), "vm.new=1\n", 0o644)
	write(t, filepath.Join(host, "etc/conf.d/popcan"), "LISTEN=:1\n", 0o644)
	server := filepath.Join(host, "usr/local/sbin/popcan-server")
	write(t, server, strings.Replace(read(t, server), "set -eu\n", "set -eu\necho \"new $*\" >>\"$CALLS\"\n", 1), 0o755)
	write(t, m.conf, read(t, "popcan.conf")+"DATA="+filepath.Join(dir, "data")+"\n", 0o644)
	for _, d := range []string{"run", "var/log", "../data/machine"} {
		if err := os.MkdirAll(filepath.Join(m.root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func (m aMachineWithFiles) cmd(t *testing.T, script string, args []string, env ...string) *exec.Cmd {
	t.Helper()
	write(t, m.calls, "", 0o644)
	cmd := exec.Command("sh", append([]string{"-c", `umask 077; exec sh "$@"`, "sh", filepath.Join(m.root, "usr/local/sbin", script)}, args...)...)
	stubs := map[string]string{
		"podman": filesPodman, "getent": "echo docker:x:101:", "chown": "", "sync": "", "sleep": "", "apk": "", "timeout": `shift; exec "$@"`,
		"ip":         "[ \"$1 $2\" != '-o addr' ] || echo '2: eth0    inet 192.0.2.7/24 scope global eth0'",
		"rc-service": `echo "rc-service $*" >>"$CALLS"`,
		"mv":         `case "$*" in *" $NO_MV") exit 1 ;; esac; exec /bin/mv "$@"`,
		"cp":         `case "$*" in *"$NO_CP") exit 1 ;; esac; exec /bin/cp "$@"`,
	}
	if runtime.GOOS == "darwin" {
		// A Mac has none. This asks for the same lock on the same file.
		stubs["flock"] = `how=2; [ "$1" != -n ] || { how=6; shift; }; exec perl -e 'open(F, $ARGV[0] =~ /^\d+$/ ? ">&=" : ">>", $ARGV[0]) && flock(F, $ARGV[1]) or exit 1' "$1" "$how"`
	}
	cmd.Env = append(programs(t, stubs), append([]string{"CALLS=" + m.calls, "IMAGE_AT=" + m.image, "KEPT=1", "LINK=", "NO_MV=none", "NO_CP=none", "HOLD=", "HOLD_AT=none"}, env...)...)
	return cmd
}

func (m aMachineWithFiles) server(t *testing.T, env ...string) (calls, out string, err error) {
	t.Helper()
	b, err := m.cmd(t, "popcan-server", []string{m.conf}, env...).CombinedOutput()
	return read(t, m.calls), string(b), err
}

func (m aMachineWithFiles) tree(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, d := range []string{"etc", "usr"} {
		if err := filepath.WalkDir(filepath.Join(m.root, d), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			st, err := d.Info()
			if err == nil {
				rel, _ := filepath.Rel(m.root, p)
				out[rel] = st.Mode().String() + "\n" + read(t, p)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	for f := range out {
		// popcan-server writes these itself.
		if strings.HasPrefix(f, "etc/conf.d/popcan.") {
			delete(out, f)
		}
	}
	return out
}

func sameTree(t *testing.T, when string, got, want map[string]string) {
	t.Helper()
	for f := range want {
		if got[f] != want[f] {
			t.Errorf("%s: %s is another", when, f)
		}
	}
	for f := range got {
		if _, ok := want[f]; !ok {
			t.Errorf("%s: %s is too much", when, f)
		}
	}
}

func (m aMachineWithFiles) isNew(t *testing.T, when string) {
	t.Helper()
	apps := filepath.Join(m.root, "usr/local/sbin/popcan-apps")
	if !strings.HasSuffix(read(t, apps), newLine) {
		t.Errorf("%s: the files are those of before", when)
	}
	for f, want := range map[string]fs.FileMode{"usr/local/sbin/popcan-apps": 0o755, "usr/local/sbin/popcan-more": 0o755, "etc/sysctl.d/popcan.conf": 0o644} {
		if st, err := os.Stat(filepath.Join(m.root, f)); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: %s: %v %v", when, f, st, err)
		}
	}
	m.nothingKept(t, when)
}

func (m aMachineWithFiles) nothingKept(t *testing.T, when string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(m.root, "var/lib/popcan-files/*")); len(left) > 0 {
		t.Errorf("%s: %v is left", when, left)
	}
	_ = filepath.WalkDir(m.root, func(p string, _ fs.DirEntry, _ error) error {
		if strings.HasSuffix(p, ".popcan-new") {
			t.Errorf("%s: %s is left", when, p)
		}
		return nil
	})
}

func TestAnUpdateBringsTheFilesOfTheMachine(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	settings := read(t, m.conf)
	calls, out, err := m.server(t, "HERE=1")
	if err != nil {
		t.Fatal(err, out, calls)
	}
	m.isNew(t, "an update")
	if read(t, m.conf) != settings {
		t.Error("the owner's settings changed")
	}
	order := []string{"pull -q", "image mount sha256:abc\n", "new " + m.conf + "   sha256:abc locked\n", "popcan-apps ground " + m.conf + " " + m.root + "\n", "popcan-system tell ", "create ", "stop -t 30 popcan\n", "rename popcan-new popcan\nstart popcan\n"}
	at := 0
	for _, step := range order {
		i := strings.Index(calls[at:], step)
		if i < 0 {
			t.Fatalf("no %q in its place in\n%s", step, calls)
		}
		at += i + len(step)
	}
	if strings.Count(calls, "pull -q") != 1 || strings.Contains(calls, "rc-service") {
		t.Error(calls)
	}
	if got := read(t, filepath.Join(m.root, "run/popcan-setup")); got != "etc/sysctl.d/popcan.conf\n" {
		t.Errorf("what waits for setup.sh: %q", got)
	}
	read(t, filepath.Join(m.root, "run/popcan-engine"))
	calls, out, err = m.server(t, "HERE=1")
	if err != nil || !strings.HasPrefix(calls, "new ") || strings.Count(calls, "sha256:abc locked") > 0 || !strings.Contains(calls, "popcan-apps ground ") {
		t.Errorf("once more with the same files: %v %s\n%s", err, out, calls)
	}
}

func TestTheFilesGoBackWithTheServer(t *testing.T) {
	t.Parallel()
	for _, helper := range []bool{false, true} {
		for _, fault := range []string{"BROKEN=1", "REFUSED=1"} {
			m := withFiles(t)
			write(t, filepath.Join(m.root, "run/popcan-setup"), "etc/conf.d/podman\n", 0o644)
			if helper {
				write(t, m.conf, read(t, m.conf)+"ROLE=helper\n", 0o644)
			}
			before := m.tree(t)
			calls, out, err := m.server(t, "HERE=1", fault)
			if err == nil || !strings.Contains(calls, "new ") {
				t.Fatal(fault, err, out, calls)
			}
			sameTree(t, fault, m.tree(t), before)
			m.nothingKept(t, fault)
			if got := read(t, filepath.Join(m.root, "run/popcan-setup")); got != "etc/conf.d/podman\n" {
				t.Errorf("%s: what waits for setup.sh: %q", fault, got)
			}
			if fault == "BROKEN=1" && !strings.HasSuffix(calls, "rename popcan-before popcan\nstart popcan\ncontainer exists popcan-before\npopcan-system tell "+m.conf+"  "+m.root+"/.\n") {
				t.Errorf("%s:\n%s", fault, calls)
			}
		}
	}
	m := withFiles(t)
	if _, out, err := m.server(t, "BROKEN=1"); err == nil {
		t.Fatal(out)
	}
	m.isNew(t, "a first server that does not start stays, and so do its files")
}

func TestAllFilesComeOrNone(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	before := m.tree(t)
	calls, out, err := m.server(t, "HERE=1", "NO_CP=usr/local/sbin/popcan-more.popcan-new")
	if err == nil || !strings.Contains(out, "nothing changed") || strings.Contains(calls, "create") || strings.Contains(calls, "stop ") {
		t.Fatal(err, out, calls)
	}
	sameTree(t, "a full disk", m.tree(t), before)
	m.nothingKept(t, "a full disk")
}

func TestAnUpdateThatWasCutOffIsEnded(t *testing.T) {
	t.Parallel()
	cut := func(t *testing.T) (aMachineWithFiles, map[string]string) {
		t.Helper()
		m := withFiles(t)
		before := m.tree(t)
		// The machine goes off between two names.
		if out, err := m.cmd(t, "popcan-files", []string{"take", "sha256:abc", m.root}, "NO_MV="+m.root+"/usr/local/sbin/popcan-more").CombinedOutput(); err == nil {
			t.Fatal(string(out))
		}
		if got := m.tree(t); strings.HasSuffix(got["usr/local/sbin/popcan-apps"], newLine) == (got["usr/local/sbin/popcan-more"] != "") {
			t.Fatal("it was not cut off in the middle")
		}
		return m, before
	}
	m, _ := cut(t)
	if calls, out, err := m.server(t, "HERE=1", "RUNS=true"); err != nil {
		t.Fatal(err, out, calls)
	}
	m.isNew(t, "the next run")
	m, before := cut(t)
	if _, out, err := m.server(t, "HERE=1", "RUNS=true", "BROKEN=1"); err == nil {
		t.Fatal(out)
	}
	sameTree(t, "the next run, whose server does not start", m.tree(t), before)
	m, _ = cut(t)
	if out, err := m.cmd(t, "popcan-wishes", []string{m.conf, "once"}, "HERE=1", "RUNS=true").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	m.isNew(t, "the next start of the machine")
	if st, err := os.Stat(filepath.Join(m.root, "var/log/popcan-setup.log")); err != nil || st.Mode().Perm() != 0o600 {
		t.Error("the setup link is in a log everybody reads", st, err)
	}
}

func TestAServerLeftAsideByACutComesBackAtTheNextStart(t *testing.T) {
	t.Parallel()
	for _, busy := range []bool{false, true} {
		m := withFiles(t)
		if err := os.RemoveAll(filepath.Join(m.image, "usr")); err != nil {
			t.Fatal(err)
		}
		hold := filepath.Join(t.TempDir(), "hold")
		first := m.cmd(t, "popcan-server", []string{m.conf}, "HERE=1", "HOLD_AT=create ", "HOLD="+hold)
		if busy {
			if err := first.Start(); err != nil {
				t.Fatal(err)
			}
			appears(t, "it did not begin", func() bool { _, err := os.Stat(hold + ".in"); return err == nil })
		}
		if out, err := m.cmd(t, "popcan-wishes", []string{m.conf, "once"}, "ASIDE=1").CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		if came := strings.Contains(read(t, m.calls), "rename popcan-before popcan\n"); came == busy {
			t.Errorf("while an update runs: %v, it came back: %v", busy, came)
		}
		if out, err := m.cmd(t, "popcan-wishes", []string{m.conf, "once"}, "ASIDE=1", "RUNS=no").CombinedOutput(); err != nil || strings.Contains(read(t, m.calls), "rename ") {
			t.Errorf("what popcan-off turned off came back: %v %s", err, out)
		}
		if busy {
			write(t, hold+".go", "", 0o644)
			if err := first.Wait(); err != nil {
				t.Error(err)
			}
		}
	}
}

func TestANewServerThatWorkedKeepsItsFilesAfterACut(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	if out, err := m.cmd(t, "popcan-files", []string{"take", "sha256:abc", m.root}).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	now := m.tree(t)
	if _, out, err := m.server(t, "HERE=1", "ASIDE=1", "RUNS=true", "REFUSED=1"); err == nil {
		t.Fatal(out)
	}
	sameTree(t, "the server of before the cut runs", m.tree(t), now)
}

func appears(t *testing.T, what string, there func() bool) {
	t.Helper()
	for range 600 {
		if there() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error(what)
}

func TestAnUpdateSomebodyBreaksOffLeavesNothing(t *testing.T) {
	t.Parallel()
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGHUP, syscall.SIGTERM} {
		for _, at := range []string{"image mount", "create "} {
			m := withFiles(t)
			before := m.tree(t)
			hold := filepath.Join(t.TempDir(), "hold")
			cmd := m.cmd(t, "popcan-server", []string{m.conf}, "HERE=1", "HOLD_AT="+at, "HOLD="+hold)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			appears(t, "it did not begin", func() bool { _, err := os.Stat(hold + ".in"); return err == nil })
			if err := syscall.Kill(-cmd.Process.Pid, sig); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil {
				t.Error("it did not end")
			}
			when := sig.String() + " at " + at
			sameTree(t, when, m.tree(t), before)
			m.nothingKept(t, when)
		}
	}
}

func TestTwoUpdatesAtOnceTakeTurns(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	hold := filepath.Join(t.TempDir(), "hold")
	first := m.cmd(t, "popcan-server", []string{m.conf}, "HERE=1", "HOLD_AT=image mount", "HOLD="+hold)
	var said strings.Builder
	first.Stdout, first.Stderr = &said, &said
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	appears(t, "the first did not begin", func() bool { _, err := os.Stat(hold + ".in"); return err == nil })
	second := m.cmd(t, "popcan-server", []string{m.conf}, "HERE=1")
	out := filepath.Join(filepath.Dir(m.root), "second")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	second.Stdout, second.Stderr = f, f
	if err := second.Start(); err != nil {
		t.Fatal(err)
	}
	appears(t, "the second does not wait", func() bool { return strings.Contains(read(t, out), "waits for it") })
	if calls := read(t, m.calls); strings.Contains(calls, "pull") || strings.Contains(calls, "create") {
		t.Error("both work at once", calls)
	}
	write(t, hold+".go", "", 0o644)
	if err := first.Wait(); err != nil {
		t.Error(err, said.String())
	}
	if err := second.Wait(); err != nil {
		t.Error(err, read(t, out))
	}
	m.isNew(t, "two at once")
}

func TestFilesThatDoNotEvenStartGoBack(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{"a program with a slip": "#!/bin/sh\nif\n", "one that ends in the middle": "#!/bin/sh\nkill -9 $$\n"} {
		m := withFiles(t)
		host := filepath.Join(m.image, "usr/local/share/popcan/host/usr/local/sbin")
		write(t, filepath.Join(host, "popcan-server"), text, 0o755)
		write(t, filepath.Join(host, "popcan-files"), text, 0o755)
		before := m.tree(t)
		if _, out, err := m.server(t, "HERE=1"); err == nil {
			t.Fatal(name, out)
		}
		sameTree(t, name, m.tree(t), before)
		m.nothingKept(t, name)
	}
}

func TestTheFilesGoBackOnAFullDisk(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	before := m.tree(t)
	if out, err := m.cmd(t, "popcan-files", []string{"take", "sha256:abc", m.root}).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	if out, err := m.cmd(t, "popcan-files", []string{"back", m.root}, "NO_CP=.popcan-new").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	sameTree(t, "a full disk", m.tree(t), before)
	m.nothingKept(t, "a full disk")
}

func TestWhatACutLeftBesideTheFilesGoes(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	write(t, filepath.Join(m.root, "var/lib/popcan-files/next/list"), "usr/local/sbin/popcan-docs\n", 0o644)
	write(t, filepath.Join(m.root, "usr/local/sbin/popcan-docs.popcan-new"), "half", 0o644)
	if _, out, err := m.server(t, "HERE=1"); err != nil {
		t.Fatal(out)
	}
	m.isNew(t, "after a cut before the first name")
}

func TestAnImageWithMoreThanPlainFilesIsNotTaken(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, m aMachineWithFiles, host string) error{
		"a link": func(_ *testing.T, _ aMachineWithFiles, host string) error {
			return os.Symlink("/etc/passwd", filepath.Join(host, "etc/more"))
		},
		"a link to a folder": func(_ *testing.T, _ aMachineWithFiles, host string) error {
			return os.Symlink("/etc", filepath.Join(host, "usr/more"))
		},
		"a pipe": func(_ *testing.T, _ aMachineWithFiles, host string) error {
			return syscall.Mkfifo(filepath.Join(host, "etc/more"), 0o644)
		},
		"a name of two lines": func(t *testing.T, _ aMachineWithFiles, host string) error {
			write(t, filepath.Join(host, "etc/a\nb"), "", 0o644)
			return nil
		},
		"a folder that leads out": func(t *testing.T, m aMachineWithFiles, host string) error {
			out := filepath.Join(filepath.Dir(m.root), "out")
			return errors.Join(os.Rename(host, out), os.Symlink(out, host))
		},
		"a file where a folder is": func(_ *testing.T, m aMachineWithFiles, _ string) error {
			return os.MkdirAll(filepath.Join(m.root, "usr/local/sbin/popcan-more"), 0o755)
		},
	} {
		m := withFiles(t)
		if err := change(t, m, filepath.Join(m.image, "usr/local/share/popcan/host")); err != nil {
			t.Fatal(err)
		}
		before := m.tree(t)
		calls, out, err := m.server(t, "HERE=1")
		if err == nil || !strings.Contains(out, "nothing changed") || strings.Contains(calls, "create") {
			t.Errorf("%s: %v %s\n%s", name, err, out, calls)
		}
		sameTree(t, name, m.tree(t), before)
		m.nothingKept(t, name)
	}
}

func TestAStrangeModeInTheImageDoesNotCome(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	if err := os.Chmod(filepath.Join(m.image, "usr/local/share/popcan/host/usr/local/sbin/popcan-more"), 0o777|fs.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	if _, out, err := m.server(t, "HERE=1"); err != nil {
		t.Fatal(out)
	}
	m.isNew(t, "a strange mode")
	if st, err := os.Stat(filepath.Join(m.root, "usr/local/sbin/popcan-more")); err != nil || st.Mode() != 0o755 {
		t.Error(st.Mode(), err)
	}
}

func TestAnOlderImageBringsItsFilesBack(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	apps := filepath.Join(m.root, "usr/local/sbin/popcan-apps")
	older := read(t, apps)
	if _, out, err := m.server(t, "HERE=1"); err != nil {
		t.Fatal(out)
	}
	write(t, filepath.Join(m.image, "usr/local/share/popcan/host/usr/local/sbin/popcan-apps"), older, 0o755)
	if _, out, err := m.server(t, "HERE=1"); err != nil {
		t.Fatal(out)
	}
	if read(t, apps) != older {
		t.Error("the files of the newer image stayed")
	}
	m.nothingKept(t, "the way back")
}

func TestEveryFileOfTheMachineCanComeWithAnImage(t *testing.T) {
	t.Parallel()
	if err := filepath.WalkDir("root", func(p string, d fs.DirEntry, err error) error {
		if err == nil && (!d.IsDir() && !d.Type().IsRegular() || strings.Trim(d.Name(), "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-") != "") {
			t.Errorf("popcan-files refuses an image with %s", p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAnImageWithoutFilesLeavesTheMachine(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	if err := os.RemoveAll(filepath.Join(m.image, "usr")); err != nil {
		t.Fatal(err)
	}
	before := m.tree(t)
	if _, out, err := m.server(t, "HERE=1"); err != nil {
		t.Fatal(out)
	}
	sameTree(t, "an image of before", m.tree(t), before)
}

func TestTheFilesComeForEveryKindOfMachineAndImage(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{"an image of the owner": "IMAGE=localhost/mine:1\n", "another name": "IMAGE=registry.example.com/mine:1\n", "a helper": "ROLE=helper\n"} {
		m := withFiles(t)
		write(t, m.conf, read(t, m.conf)+change, 0o644)
		if calls, out, err := m.server(t, "HERE=1"); err != nil {
			t.Fatal(name, err, out, calls)
		}
		m.isNew(t, name)
	}
	m := withFiles(t)
	write(t, m.conf, read(t, m.conf)+"ROLE=helper\n", 0o644)
	write(t, filepath.Join(filepath.Dir(m.root), "data/host/image"), newDigest+"\n", 0o600)
	if out, err := m.cmd(t, "popcan-wishes", []string{m.conf, "once"}, "HERE=1").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	m.isNew(t, "a wish")
	if read(t, m.conf+".image") != newDigest+"\n" {
		t.Error("the wish was cut off")
	}
}

func TestTheWishesGoOnAsTheNewScript(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	at := filepath.Join(m.image, "usr/local/share/popcan/host/usr/local/sbin/popcan-wishes")
	write(t, at, strings.Replace(read(t, at), "set -eu\n", "set -eu\necho 'new wishes' >>\"$CALLS\"\n", 1), 0o755)
	write(t, m.conf, read(t, m.conf)+"ROLE=helper\n", 0o644)
	write(t, filepath.Join(filepath.Dir(m.root), "data/host/image"), newDigest+"\n", 0o600)
	if out, err := m.cmd(t, "popcan-wishes", []string{m.conf, "once"}, "HERE=1").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	calls := read(t, m.calls)
	if i := strings.Index(calls, "new wishes\n"); i < strings.Index(calls, "start popcan\n") || strings.Count(calls, "new wishes\n") != 1 || strings.Contains(calls, "popcan-wishes restart") {
		t.Errorf("%d\n%s", i, calls)
	}
}

func TestAServiceReadsItsNewFiles(t *testing.T) {
	t.Parallel()
	m := withFiles(t)
	host := filepath.Join(m.image, "usr/local/share/popcan/host")
	for _, f := range []string{"usr/local/sbin/popcan-podman-sock", "etc/ssh/sshd_config.d/popcan.conf"} {
		write(t, filepath.Join(host, f), read(t, filepath.Join(host, f))+newLine, 0o755)
	}
	calls, out, err := m.server(t, "HERE=1")
	if err != nil {
		t.Fatal(out)
	}
	contains(t, calls, "rc-service -q podman-sock restart\n", "rc-service -q sshd reload\n")
	if strings.Contains(calls, "rc-service -q podman restart") || strings.Contains(calls, "popcan-apps restart") {
		t.Error("what runs was stopped", calls)
	}
}

func TestASettingOfServerAppsThatCameWithAnUpdateCountsAfterSetup(t *testing.T) {
	t.Parallel()
	s := read(t, "setup.sh")
	before, after, ok := strings.Cut(s, "! grep -qsx etc/popcan/apps.conf /run/popcan-setup || apps_before=\n")
	if !ok || !strings.Contains(before, `apps_before="$(apps_state "")"`) || !strings.Contains(after, `read_settings "$apps_before"`) || !strings.Contains(s, `renew_apps "" "$1"`) {
		t.Error("setup.sh takes the new settings for the old ones")
	}
	if !strings.Contains(s, "rc-service -q podman-sock restart\n\trm -f /run/popcan-setup\n}\n") {
		t.Error("the panel goes on asking for setup.sh")
	}
	_, last, ok := strings.Cut(after, "\n\t/usr/local/sbin/popcan-server || failed=1\n")
	if !ok || !strings.Contains(last, "if [ -e /run/popcan-setup ]; then\n") || !strings.Contains(last, "\t\tread_settings \"$apps_before\"\n\t\t/usr/local/sbin/popcan-system tell\n") {
		t.Error("settings of the image that differ from this folder make the panel ask for setup.sh for ever")
	}
}

func TestTheImageHasTheFilesOfTheMachine(t *testing.T) {
	t.Parallel()
	_, last, _ := strings.Cut(read(t, "../images/popcan/Dockerfile"), "\nFROM ${RUNTIME_IMAGE}\n")
	contains(t, last, "\nCOPY host/root /usr/local/share/popcan/host\n", "\nCOPY host/packages /usr/local/share/popcan/host/usr/local/lib/popcan/packages\n")
	if _, err := os.Stat("root/etc/conf.d/popcan"); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the image would bring settings of the owner", err)
	}
}

func TestSystemSaysWhatSetupIsNeededFor(t *testing.T) {
	t.Parallel()
	m := systemMachine(t)
	lib := filepath.Join(m.root, "usr/local/lib/popcan")
	for _, x := range []struct {
		want   string
		change func()
	}{
		{"parts", func() { copyTree(t, "root/usr", filepath.Join(m.root, "usr")) }},
		{"parts", func() { write(t, filepath.Join(lib, "packages"), "busybox\n", 0o644) }},
		{"none", func() {
			for s := range strings.Lines(read(t, filepath.Join(lib, "services"))) {
				write(t, filepath.Join(m.root, "etc/runlevels/default", strings.TrimSpace(s)), "", 0o755)
			}
		}},
		{"settings", func() { write(t, filepath.Join(m.root, "run/popcan-setup"), "etc/sysctl.d/popcan.conf\n", 0o644) }},
		{"parts", func() { write(t, filepath.Join(lib, "packages"), "busybox\npodman\n", 0o644) }},
	} {
		x.change()
		if report := m.tellsFrom(t, filepath.Join(m.root, "usr/local/sbin/popcan-system")); !strings.Contains(report, "\nsetup "+x.want+"\n") {
			t.Errorf("no %s in\n%s", x.want, report)
		}
	}
}
