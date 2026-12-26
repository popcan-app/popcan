package host

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const offPodman = `echo "$*" >>"$CALLS"
case "$*" in
"container exists popcan") ;;
"container exists "*) exit 1 ;;
"update "*) [ "${STUCK:-}" != 1 ] ;;
"ps --filter label="*) echo "id-${3#label=}" ;;
esac`

func (m machine) off(t *testing.T, env ...string) (calls, out string, err error) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "calls")
	write(t, log, "", 0o644)
	cmd := exec.Command("sh", sbin+"popcan-off", m.conf, m.root)
	cmd.Env = append(programs(t, map[string]string{"podman": offPodman, "id": "echo 0", "rc-service": `echo "service $*" >>"$CALLS"`}), append(env, "CALLS="+log)...)
	b, err := cmd.CombinedOutput()
	return read(t, log), string(b), err
}

func TestAServerThatIsOffStaysOff(t *testing.T) {
	t.Parallel()
	m := aMachine(t)
	wish := filepath.Join(m.data, "host/apps")
	write(t, wish, "on", 0o644)
	calls, out, err := m.off(t)
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{
		"update --restart no popcan\n", "stop -t 30 popcan\n", "stop -t 30 id-app.popcan.device\n", "stop -t 30 id-app.popcan.role=sidecar\n",
		"stop -t 30 id-app.popcan.agent\n", "stop -t 30 id-app.popcan.tunnel\n", "service -q popcan-apps stop\n",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "rm ") || strings.Index(calls, "stop -t 30 popcan\n") > strings.Index(calls, "id-app.popcan.device") {
		t.Errorf("something is removed, or the server starts the phone again:\n%s", calls)
	}
	for _, f := range []string{wish, filepath.Join(m.root, "etc/local.d/popcan-first.start")} {
		if _, err := os.Stat(f); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s turns something on again: %v", f, err)
		}
	}
	read(t, filepath.Join(m.data, "popcan.db"))
	if _, out, err := m.off(t, "STUCK=1"); err == nil || !strings.Contains(out, "turn the whole machine off") {
		t.Errorf("%v %s", err, out)
	}
	write(t, m.conf, read(t, m.conf)+"ROLE=helper\n", 0o644)
	if calls, out, err := m.off(t); err == nil || calls != "" {
		t.Errorf("a helper: %s %s", calls, out)
	}
}
