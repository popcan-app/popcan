package deploy

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func shell(t *testing.T) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	return sh
}

func run(t *testing.T, fn string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(shell(t), append([]string{"-c", `. "$0"; "$@"`, "./install.sh", fn}, args...)...)
	cmd.Env = append(os.Environ(), "POPCAN_INSTALL_LIB=1")
	out, err := cmd.CombinedOutput()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return ee.ExitCode(), string(out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, string(out)
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSourcingRunsNothing(t *testing.T) {
	if code, out := run(t, "true"); code != 0 || out != "" {
		t.Fatalf("%d %q", code, out)
	}
}

func TestDaemonJSONMerge(t *testing.T) {
	cases := []struct {
		name    string
		before  string
		changed bool
		keep    map[string]any
	}{
		{name: "absent", changed: true},
		{name: "empty", before: "\n", changed: true},
		{name: "empty object", before: "{ }\n", changed: true},
		{name: "other keys", before: `{"data-root": "/srv/docker", "features": {"buildkit": true}}`, changed: true, keep: map[string]any{"data-root": "/srv/docker", "features": map[string]any{"buildkit": true}}},
		{name: "pretty", before: "{\n  \"live-restore\": true,\n  \"dns\": [\"192.0.2.53\"]\n}\n", changed: true, keep: map[string]any{"live-restore": true, "dns": []any{"192.0.2.53"}}},
		{name: "own driver", before: `{"log-driver": "journald"}`},
		{name: "own options", before: `{"log-opts": {"max-size": "50m"}}`},
		{name: "not an object", before: `["x"]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "docker", "daemon.json")
			if c.name != "absent" {
				if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(f, []byte(c.before), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			code, out := run(t, "merge_daemon_json", f)
			if (code == 0) != c.changed {
				t.Fatalf("exit %d %s", code, out)
			}
			got := read(t, f)
			if !c.changed {
				if got != c.before {
					t.Fatalf("changed a file it should keep: %q", got)
				}
				return
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(got), &m); err != nil {
				t.Fatalf("not JSON: %v\n%s", err, got)
			}
			opts, _ := m["log-opts"].(map[string]any)
			if m["log-driver"] != "json-file" || opts["max-size"] != "512k" || opts["max-file"] != "2" {
				t.Fatalf("no caps: %s", got)
			}
			for k, v := range c.keep {
				a, _ := json.Marshal(m[k])
				b, _ := json.Marshal(v)
				if !bytes.Equal(a, b) {
					t.Fatalf("lost %s: %s", k, got)
				}
			}
			if code, _ := run(t, "merge_daemon_json", f); code == 0 || read(t, f) != got {
				t.Fatal("second run changed the file again")
			}
		})
	}
}

func TestJournaldDropIn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "journald.conf.d")
	if code, out := run(t, "write_journald_caps", dir); code != 0 {
		t.Fatal(out)
	}
	got := read(t, filepath.Join(dir, "popcan.conf"))
	for _, want := range []string{"[Journal]\n", "SystemMaxUse=3M\n", "RuntimeMaxUse=3M\n", "SystemMaxFileSize=1M\n", "RuntimeMaxFileSize=1M\n", "MaxRetentionSec=3day\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestPodmanDropIn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "containers.conf.d")
	if code, out := run(t, "write_podman_log_caps", dir); code != 0 {
		t.Fatal(out)
	}
	got := read(t, filepath.Join(dir, "popcan-logs.conf"))
	if !strings.Contains(got, "[containers]\nlog_size_max = 1048576\n") || !strings.Contains(got, "[engine]\nevents_logfile_max_size = \"1m\"\n") {
		t.Fatal(got)
	}
}

func TestBusyboxSyslog(t *testing.T) {
	cases := []struct {
		name, before, after string
		changed             bool
	}{
		{name: "absent", after: "SYSLOGD_OPTS=\"-t -s 512 -b 1\"\n", changed: true},
		{name: "alpine default", before: "# options\nSYSLOGD_OPTS=\"-t\"\n", after: "# options\nSYSLOGD_OPTS=\"-t -s 512 -b 1\"\n", changed: true},
		{name: "no options line", before: "# options\n", after: "# options\nSYSLOGD_OPTS=\"-t -s 512 -b 1\"\n", changed: true},
		{name: "own size", before: "SYSLOGD_OPTS=\"-t -s 2048 -b 3\"\n", after: "SYSLOGD_OPTS=\"-t -s 2048 -b 3\"\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "conf.d", "syslog")
			if c.before != "" {
				if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(f, []byte(c.before), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			code, out := run(t, "cap_busybox_syslog", f)
			if (code == 0) != c.changed {
				t.Fatalf("exit %d %s", code, out)
			}
			if got := read(t, f); got != c.after {
				t.Fatalf("%q", got)
			}
			if _, err := os.Stat(f + ".popcan"); err == nil {
				t.Fatal("backup left behind")
			}
		})
	}
}

func stubs(t *testing.T) []string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"docker", "podman", "journalctl", "fstrim", "apk"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func checkCleanup(t *testing.T, script string) {
	t.Helper()
	logs := t.TempDir()
	old := time.Now().Add(-4 * 24 * time.Hour)
	files := map[string]int{
		"messages":                 900 << 10,
		"lima-guestagent.log":      2 << 20,
		"small.log":                10 << 10,
		"messages.0":               10,
		"syslog.1":                 10,
		"dpkg.log.2.gz":            10,
		"apt/history.log":          10,
		"journal/x/system.journal": 2 << 20,
		"wtmp":                     10,
	}
	for name, size := range files {
		p := filepath.Join(logs, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		b := bytes.Repeat([]byte("a"), size-1)
		b = append(b, 'z')
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"apt/history.log", "journal/x/system.journal", "wtmp"} {
		if err := os.Chtimes(filepath.Join(logs, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	tmp := t.TempDir()
	for name, at := range map[string]time.Time{"stale": old, "fresh": time.Now()} {
		p := filepath.Join(tmp, name)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(shell(t), script, logs, tmp)
	cmd.Env = stubs(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, gone := range []string{"messages.0", "syslog.1", "dpkg.log.2.gz", "apt/history.log"} {
		if _, err := os.Stat(filepath.Join(logs, gone)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s stayed", gone)
		}
	}
	want := map[string]int{"messages": 256 << 10, "lima-guestagent.log": 256 << 10, "small.log": 10 << 10, "journal/x/system.journal": 2 << 20, "wtmp": 10}
	for name, size := range want {
		b, err := os.ReadFile(filepath.Join(logs, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(b) != size || b[len(b)-1] != 'z' {
			t.Errorf("%s: %d bytes, want the newest %d", name, len(b), size)
		}
	}
	if _, err := os.Stat(filepath.Join(tmp, "stale")); !errors.Is(err, os.ErrNotExist) {
		t.Error("stale temporary file stayed")
	}
	if _, err := os.Stat(filepath.Join(tmp, "fresh")); err != nil {
		t.Error("fresh temporary file went")
	}
	matches, _ := filepath.Glob(filepath.Join(logs, "*.trim"))
	if len(matches) != 0 {
		t.Error("temporary files left", matches)
	}
}

func TestCleanupScript(t *testing.T) {
	script := filepath.Join(t.TempDir(), "popcan-clean")
	if code, out := run(t, "write_cleanup_script", script); code != 0 {
		t.Fatal(out)
	}
	checkCleanup(t, script)
}

func limaScript(t *testing.T) string {
	t.Helper()
	y := read(t, "lima.yaml")
	_, rest, ok := strings.Cut(y, "\nprovision:\n  - mode: system\n    script: |\n")
	if !ok {
		t.Fatal("no system provision script")
	}
	var b strings.Builder
	for line := range strings.Lines(rest) {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "      ") {
			break
		}
		b.WriteString(strings.TrimPrefix(line, "      "))
	}
	return b.String()
}

func TestLimaVM(t *testing.T) {
	y := read(t, "lima.yaml")
	if !strings.Contains(y, "\nmounts: []\n") {
		t.Error("the VM mounts something from the host")
	}
	for _, probe := range []string{`description: "podman api running"`, `description: "binderfs, psi, zram and cgroup v2 ready"`} {
		if !strings.Contains(y, probe) {
			t.Errorf("probe %q gone", probe)
		}
	}
	script := limaScript(t)
	f := filepath.Join(t.TempDir(), "provision.sh")
	if err := os.WriteFile(f, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(shell(t), "-n", f).CombinedOutput(); err != nil {
		t.Fatalf("provision script: %v %s", err, out)
	}
	for _, want := range []string{
		"linux-firmware-none",
		"log_size_max = 1048576\n",
		"events_logfile_max_size = \"1m\"\n",
		`SYSLOGD_OPTS="-t -s 512 -b 1"`,
		"nft_tproxy",
		"mount -t binder binder /dev/binderfs",
		"psi=1",
		`rc_cgroup_mode="unified"`,
		"rm -rf /usr/share/man/*",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("provision lacks %q", want)
		}
	}
	for _, unwanted := range []string{" git ", " curl "} {
		if strings.Contains(script, unwanted) {
			t.Errorf("provision installs%s", unwanted)
		}
	}
	_, clean, ok := strings.Cut(script, "cat >/etc/periodic/daily/popcan-clean <<'CLEAN'\n")
	if !ok {
		t.Fatal("no cleanup job")
	}
	clean, _, ok = strings.Cut(clean, "\nCLEAN\n")
	if !ok || !strings.Contains(clean, "fstrim /") {
		t.Fatal("cleanup job without fstrim")
	}
	p := filepath.Join(t.TempDir(), "popcan-clean")
	if err := os.WriteFile(p, []byte(clean+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	checkCleanup(t, p)
}
