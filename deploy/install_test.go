package deploy

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/binder"
)

var update = flag.Bool("update", false, "rewrite golden files")

func shell(t *testing.T) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	return sh
}

const mainLine = `main "$@"`

func lib(t *testing.T) string {
	t.Helper()
	src := strings.TrimRight(read(t, "install.sh"), "\n")
	if last := src[strings.LastIndex(src, "\n")+1:]; last != mainLine {
		t.Fatalf("the last line of install.sh is %q, want %q", last, mainLine)
	}
	f := filepath.Join(t.TempDir(), "install-lib.sh")
	if err := os.WriteFile(f, []byte(strings.TrimSuffix(src, mainLine)), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func runWith(t *testing.T, env []string, prelude, fn string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(shell(t), append([]string{"-c", `. "$0"; ` + prelude + "\n" + `"$@"`, lib(t), fn}, args...)...)
	cmd.Env = env
	if env == nil {
		cmd.Env = os.Environ()
	}
	out, err := cmd.CombinedOutput()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return ee.ExitCode(), string(out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, string(out)
}

func run(t *testing.T, fn string, args ...string) (int, string) {
	t.Helper()
	return runWith(t, nil, "", fn, args...)
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if *update {
		write(t, p, got)
		return
	}
	if want := read(t, p); got != want {
		t.Fatalf("%s differs from the golden file (go test ./deploy -update):\n%s", name, got)
	}
}

func TestSourcingRunsNothing(t *testing.T) {
	t.Parallel()
	if code, out := run(t, "true"); code != 0 || out != "" {
		t.Fatalf("%d %q", code, out)
	}
	if strings.Contains(read(t, "install.sh"), "POPCAN_INSTALL_LIB") {
		t.Fatal("install.sh reads a variable only tests need")
	}
}

func TestDaemonJSONMerge(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		before string
		code   int
		golden string
		keep   map[string]any
	}{
		{name: "absent", golden: "daemon.json.golden"},
		{name: "empty", before: "\n", golden: "daemon.json.golden"},
		{name: "empty object", before: "{ }\n", golden: "daemon.json.golden"},
		{name: "other keys", before: `{"data-root": "/srv/docker", "features": {"buildkit": true}}`, keep: map[string]any{"data-root": "/srv/docker", "features": map[string]any{"buildkit": true}}},
		{name: "pretty", before: "{\n  \"live-restore\": true,\n  \"dns\": [\"192.0.2.53\"]\n}\n", golden: "daemon-pretty.json.golden", keep: map[string]any{"live-restore": true, "dns": []any{"192.0.2.53"}}},
		{name: "own driver", before: `{"log-driver": "journald"}`, code: 1},
		{name: "own options", before: `{"log-opts": {"max-size": "50m"}}`, code: 1},
		{name: "not an object", before: `["x"]`, code: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "docker", "daemon.json")
			if c.name != "absent" {
				write(t, f, c.before)
			}
			code, out := run(t, "merge_daemon_json", f)
			if code != c.code {
				t.Fatalf("exit %d, want %d: %s", code, c.code, out)
			}
			got := read(t, f)
			if c.code != 0 {
				if got != c.before {
					t.Fatalf("changed a file it should keep: %q", got)
				}
				return
			}
			checkMerged(t, got, c.keep)
			if c.golden != "" {
				golden(t, c.golden, got)
			}
			if code, _ := run(t, "merge_daemon_json", f); code != 2 || read(t, f) != got {
				t.Fatalf("second run: exit %d, want 2 and the file as it was", code)
			}
		})
	}
}

func checkMerged(t *testing.T, got string, keep map[string]any) {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(got), &m); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, got)
	}
	opts, _ := m["log-opts"].(map[string]any)
	if m["log-driver"] != "json-file" || opts["max-size"] != "512k" || opts["max-file"] != "2" || len(opts) != 2 {
		t.Fatalf("no caps: %s", got)
	}
	if len(m) != len(keep)+2 {
		t.Fatalf("keys added or lost: %s", got)
	}
	for k, v := range keep {
		a, _ := json.Marshal(m[k])
		b, _ := json.Marshal(v)
		if !bytes.Equal(a, b) {
			t.Fatalf("lost %s: %s", k, got)
		}
	}
}

func randomValue(r *rand.Rand, depth int) any {
	switch n := r.IntN(7); {
	case n == 0:
		return r.IntN(2) == 0
	case n == 1:
		return float64(r.IntN(100000))
	case n == 2 && depth < 3:
		a := make([]any, r.IntN(4))
		for i := range a {
			a[i] = randomValue(r, depth+1)
		}
		return a
	case n == 3 && depth < 3:
		return randomObject(r, depth+1, false)
	default:
		return randomString(r)
	}
}

func randomString(r *rand.Rand) string {
	const alphabet = "abc-_./:{}[], \t\"\\é"
	b := make([]rune, r.IntN(12))
	runes := []rune(alphabet)
	for i := range b {
		b[i] = runes[r.IntN(len(runes))]
	}
	return string(b)
}

func randomObject(r *rand.Rand, depth int, top bool) map[string]any {
	m := map[string]any{}
	for range r.IntN(6) {
		k := randomString(r)
		if top && strings.HasPrefix(k, "log-") {
			continue
		}
		m[k] = randomValue(r, depth)
	}
	return m
}

func TestDaemonJSONMergeKeepsEveryKey(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(168, 1))
	dir := t.TempDir()
	for i := range 60 {
		m := randomObject(r, 0, true)
		var b []byte
		switch i % 3 {
		case 0:
			b, _ = json.Marshal(m)
		case 1:
			b, _ = json.MarshalIndent(m, "", "  ")
		default:
			b, _ = json.MarshalIndent(m, "", "\t")
		}
		owned := r.IntN(5) == 0
		if owned {
			b = append([]byte(`{"log-driver": "local", `), bytes.TrimPrefix(bytes.TrimSpace(b), []byte("{"))...)
			if bytes.Equal(b, []byte(`{"log-driver": "local", }`)) {
				b = []byte(`{"log-driver": "local"}`)
			}
		}
		f := filepath.Join(dir, strconv.Itoa(i)+".json")
		write(t, f, string(b)+"\n")
		code, out := run(t, "merge_daemon_json", f)
		got := read(t, f)
		if owned || code != 0 {
			if code == 0 || got != string(b)+"\n" {
				t.Fatalf("case %d: exit %d %s, changed %q", i, code, out, got)
			}
			if !owned && !strings.Contains(string(b), `log-`) {
				t.Fatalf("case %d: left a plain object alone: %s", i, b)
			}
			continue
		}
		checkMerged(t, got, m)
	}
}

type dockerCase struct {
	name     string
	before   string
	dockerd  string
	ps       string
	valid    bool
	restarts []int
	code     int
	merged   bool
	calls    int
	says     string
}

func TestCapDockerLogs(t *testing.T) {
	t.Parallel()
	plain := "/usr/bin/dockerd -H fd:// --containerd=/run/containerd/containerd.sock"
	owner := "{\"data-root\": \"/srv/docker\"}\n"
	cases := []dockerCase{
		{name: "idle docker", before: owner, dockerd: plain, valid: true, restarts: []int{0}, merged: true, calls: 1},
		{name: "no file", dockerd: plain, valid: true, restarts: []int{0}, merged: true, calls: 1},
		{name: "containers running", before: owner, dockerd: plain, ps: "abc123", valid: true, merged: true, says: "next restart"},
		{name: "driver flag", before: owner, dockerd: plain + " --log-driver=local", valid: true, says: "flags"},
		{name: "log option flag", before: owner, dockerd: plain + " --log-opt max-size=5m", valid: true, says: "flags"},
		{name: "other config file", before: owner, dockerd: plain + " --config-file /srv/docker.json", valid: true, says: "flags"},
		{name: "snap", before: owner, dockerd: "/snap/docker/2915/bin/dockerd --group docker", valid: true, says: "snap"},
		{name: "no local dockerd", before: owner, valid: true, says: "own containers"},
		{name: "validation fails", before: owner, dockerd: plain, valid: false, says: "as it was"},
		{name: "no service manager", before: owner, dockerd: plain, valid: true, restarts: []int{2}, merged: true, calls: 1, says: "next start"},
		{name: "restart fails, old file starts", before: owner, dockerd: plain, valid: true, restarts: []int{1, 0}, calls: 2, says: "as it was"},
		{name: "restart fails, no file before", dockerd: plain, valid: true, restarts: []int{1, 0}, calls: 2, says: "as it was"},
		{name: "docker stays down", before: owner, dockerd: plain, valid: true, restarts: []int{1, 1}, code: 1, calls: 2, says: "did not come back"},
		{name: "already capped", before: "{\n  \"log-driver\": \"json-file\", \"log-opts\": {\"max-size\": \"512k\", \"max-file\": \"2\"}\n}\n", dockerd: plain, valid: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { checkCapDocker(t, c) })
	}
}

func checkCapDocker(t *testing.T, c dockerCase) {
	t.Helper()
	dir := t.TempDir()
	f := filepath.Join(dir, "docker", "daemon.json")
	if c.before != "" {
		write(t, f, c.before)
	}
	bin := filepath.Join(dir, "bin")
	write(t, filepath.Join(bin, "docker"), "#!/bin/sh\n[ \"$1 $2\" = \"ps -q\" ] && printf '%s' \"$PS_OUT\"\nexit 0\n")
	if err := os.Chmod(filepath.Join(bin, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	count := filepath.Join(dir, "restarts")
	results := make([]string, len(c.restarts))
	for i, r := range c.restarts {
		results[i] = strconv.Itoa(r)
	}
	prelude := `dockerd_line() { [ -n "$DOCKERD" ] || return 1; printf '%s\n' "$DOCKERD"; }
validate_daemon_json() { [ "$VALID" = 1 ]; }
restart_docker() {
	n=$(($(cat "$COUNT" 2>/dev/null || echo 0) + 1))
	echo "$n" >"$COUNT"
	set -- $RESULTS
	shift $((n - 1)) 2>/dev/null || return 1
	return "${1:-1}"
}`
	valid := "0"
	if c.valid {
		valid = "1"
	}
	env := append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "DOCKERD="+c.dockerd, "PS_OUT="+c.ps,
		"VALID="+valid, "COUNT="+count, "RESULTS="+strings.Join(results, " "))
	code, out := runWith(t, env, prelude, "cap_docker_logs", f)
	if code != c.code {
		t.Fatalf("exit %d, want %d: %s", code, c.code, out)
	}
	if !strings.Contains(out, c.says) {
		t.Errorf("said %q, want it to mention %q", out, c.says)
	}
	calls := 0
	if b, err := os.ReadFile(count); err == nil {
		calls, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if calls != c.calls {
		t.Errorf("%d restarts, want %d", calls, c.calls)
	}
	got, err := os.ReadFile(f)
	switch {
	case c.merged:
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if json.Unmarshal(got, &m) != nil || m["log-driver"] != "json-file" {
			t.Fatalf("not merged: %s", got)
		}
	case c.before == "":
		if err == nil {
			t.Fatalf("left a file behind: %s", got)
		}
	default:
		if string(got) != c.before {
			t.Fatalf("the file changed: %s", got)
		}
	}
	left, _ := filepath.Glob(filepath.Join(dir, "docker", "*.popcan*"))
	if len(left) != 0 {
		t.Error("backups left behind", left)
	}
}

func TestCapLogsPicksTheEngine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                    string
		podman, systemd, openrc bool
		want                    []string
	}{
		{name: "alpine podman", podman: true, openrc: true, want: []string{"podman", "syslog"}},
		{name: "alpine docker", openrc: true, want: []string{"docker", "syslog"}},
		{name: "debian docker", systemd: true, want: []string{"docker", "journald"}},
		{name: "debian podman", podman: true, systemd: true, want: []string{"podman", "journald"}},
		{name: "plain docker", want: []string{"docker"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			yes := func(b bool) string {
				if b {
					return "true"
				}
				return "false"
			}
			prelude := fmt.Sprintf(`engine_is_podman() { %s; }
has_systemd() { %s; }
has_openrc_syslog() { %s; }
write_podman_log_caps() { echo podman >>"$CALLS"; }
cap_docker_logs() { echo docker >>"$CALLS"; }
cap_journald() { echo journald >>"$CALLS"; }
cap_openrc_syslog() { echo syslog >>"$CALLS"; }`, yes(c.podman), yes(c.systemd), yes(c.openrc))
			if code, out := runWith(t, append(os.Environ(), "CALLS="+calls), prelude, "cap_logs"); code != 0 {
				t.Fatal(out)
			}
			b, _ := os.ReadFile(calls)
			if got := strings.Fields(string(b)); !slices.Equal(got, c.want) {
				t.Fatalf("%v, want %v", got, c.want)
			}
		})
	}
}

func TestServerLogCaps(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	write(t, filepath.Join(dir, "bin", "docker"), "#!/bin/sh\nprintf '%s\\n' \"$@\" >\""+args+"\"\n")
	if err := os.Chmod(filepath.Join(dir, "bin", "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	if code, out := runWith(t, env, "", "start_server", "8080:8080", "", "999", ""); code != 0 {
		t.Fatal(out)
	}
	got := "\n" + read(t, args)
	for _, want := range []string{"\nrun\n", "\n--log-driver\njson-file\n", "\n--log-opt\nmax-size=512k\n", "\n--log-opt\nmax-file=2\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("docker run lacks %q:%s", want, got)
		}
	}
}

func TestServerIsLockedDown(t *testing.T) {
	t.Parallel()
	got := serverArgs(t, "engine_is_podman() { false; }")
	for _, want := range []string{"\n--cap-drop\nALL\n", "\n--security-opt\nno-new-privileges\n", "\n--read-only\n", "\n--tmpfs\n/tmp:rw,noexec,nosuid,nodev,size=64m\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("docker run lacks %q:%s", want, got)
		}
	}
	for _, not := range []string{"--privileged", "--cap-add", "--sysctl"} {
		if strings.Contains(got, not) {
			t.Errorf("docker run has %s:%s", not, got)
		}
	}
	const port = "\n--sysctl\nnet.ipv4.ip_unprivileged_port_start=443\n"
	if got, _ := startedServer(t, "engine_is_podman() { true; }", "1"); !strings.Contains(got, port) || !strings.Contains(got, "\n443:443\n") {
		t.Errorf("without NET_BIND_SERVICE the server cannot listen on 443 on Podman:%s", got)
	}
	if got, _ := startedServer(t, "engine_is_podman() { false; }", "1"); strings.Contains(got, "--sysctl") {
		t.Errorf("Docker sets the sysctl itself:%s", got)
	}
}

func TestTheServerCanEndItsOwnProcesses(t *testing.T) {
	t.Parallel()
	const flag = "\n--security-opt\nno-new-privileges\n"
	for name, c := range map[string]struct {
		engine, wants, runs string
		flag                bool
	}{
		"Docker":                      {engine: "false", wants: "runc", runs: "crun", flag: true},
		"Podman without AppArmor":     {engine: "true", wants: "crun", runs: "crun", flag: true},
		"Podman with runc":            {engine: "true", wants: "runc", runs: "runc", flag: true},
		"Podman, crun under AppArmor": {engine: "true", wants: "runc", runs: "crun"},
	} {
		t.Run(name, func(t *testing.T) {
			got, said := startedServer(t, "engine_is_podman() { "+c.engine+"; }\npodman_runtime() { echo "+c.wants+"; }\npodman() { echo "+c.runs+"; }", "")
			if strings.Contains(got, flag) != c.flag || !strings.Contains(got, "\n--cap-drop\nALL\n") {
				t.Error(got)
			}
			if (said == "") != c.flag || !c.flag && !strings.Contains(said, "no-new-privileges") {
				t.Errorf("it says %q", said)
			}
		})
	}
}

func TestAnUpgradeKeepsPort443(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	write(t, filepath.Join(bin, "docker"), "#!/bin/sh\n[ -n \"$PORTS\" ] || exit 1\nprintf '%s\\n' $PORTS\n")
	if err := os.Chmod(filepath.Join(bin, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ set, ports, want string }{
		{"", "", ""},
		{"", "8080/tcp", ""},
		{"", "8080/tcp 1443/tcp", ""},
		{"", "443/tcp 8080/tcp", "1"},
		{"1", "", "1"},
		{"0", "443/tcp 8080/tcp", ""},
	} {
		env := append(os.Environ(), "POPCAN_TLS="+c.set, "PORTS="+c.ports, "PATH="+bin+":"+os.Getenv("PATH"))
		if code, out := runWith(t, env, "", "tls_port"); code != 0 || out != c.want {
			t.Errorf("POPCAN_TLS=%q with %q: %d %q, want %q", c.set, c.ports, code, out, c.want)
		}
	}
	body := function(t, "install")
	if ask, rm := strings.Index(body, `"$(tls_port)"`), strings.Index(body, "set_server_aside"); ask < 0 || ask > rm {
		t.Fatal("the old server must be asked before it is removed", ask, rm)
	}
}

func function(t *testing.T, name string) string {
	t.Helper()
	_, body, ok := strings.Cut(read(t, "install.sh"), "\n"+name+"() {\n")
	if !ok {
		t.Fatal("no function " + name)
	}
	body, _, _ = strings.Cut(body, "\n}\n")
	return body
}

func TestModulesMendsDataWhileNoServerRuns(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	for tool, script := range map[string]string{
		"chown": `echo "CHOWN $*"`,
		"docker": `case "$SERVER:$1" in
down:*) exit 1 ;;
:*) ;;
*:ps) echo c0ffee ;;
*:inspect) printf '/etc/hosts\n%s\n\n' "$SERVER" ;;
esac`,
	} {
		write(t, filepath.Join(bin, tool), "#!/bin/sh\n"+script+"\n")
		if err := os.Chmod(filepath.Join(bin, tool), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const root = "id() { echo 0; }\nload_modules() { :; }\n"
	for _, c := range []struct {
		name, server string
		mends        bool
	}{
		{"no container", "", true},
		{"a server on this folder", "data", false},
		{"a server on the folder behind a link", "real", false},
		{"a server on another folder", "/srv/other", true},
		{"an engine that does not answer", "down", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			env, dir := dataFolder(t, "popcan.db")
			server := c.server
			switch server {
			case "data":
				server = dir
			case "real":
				real, err := filepath.EvalSymlinks(dir)
				if err != nil {
					t.Fatal(err)
				}
				link := filepath.Join(t.TempDir(), "link")
				if err := os.Symlink(real, link); err != nil {
					t.Fatal(err)
				}
				env, server = append(env, "POPCAN_DATA="+link), real
			}
			env = append(env, "SERVER="+server, "PATH="+bin+":"+os.Getenv("PATH"))
			code, out := runWith(t, env, root, "main", "modules")
			if code != 0 || strings.Contains(out, "CHOWN -h") != c.mends || strings.Contains(out, "stop the server") == c.mends {
				t.Fatal(code, out)
			}
		})
	}
	t.Run("nothing to mend", func(t *testing.T) {
		env, _ := dataFolder(t, "popcan.db")
		env = append(env, "SERVER=down", "PATH="+bin+":"+os.Getenv("PATH"))
		if code, out := runWith(t, env, mine+root, "main", "modules"); code != 0 || strings.Contains(out, "stop the server") {
			t.Fatal(code, out)
		}
	})
}

func TestDockerfileKeepsSQLiteOffTheSmallTmp(t *testing.T) {
	t.Parallel()
	if !strings.Contains(read(t, "../images/popcan/Dockerfile"), "\nENV POPCAN_DATA=/data SQLITE_TMPDIR=/data\n") {
		t.Fatal("SQLite sorts and vacuums in /tmp, which holds 64 MiB")
	}
	smoke := read(t, "../scripts/image-smoke.sh")
	if !strings.Contains(smoke, "--cap-drop ALL --security-opt no-new-privileges --read-only --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m ") {
		t.Fatal("the smoke test starts another container than install.sh")
	}
}

func dataFolder(t *testing.T, files ...string) ([]string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "it's data")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		write(t, filepath.Join(dir, f), f)
	}
	return append(os.Environ(), "POPCAN_DATA="+dir), dir
}

const mine = `UID_NONROOT="$(id -u)"` + "\n"

func TestDataOfAnotherUser(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	write(t, filepath.Join(bin, "chown"), "#!/bin/sh\necho \"CHOWN $*\"\n")
	if err := os.Chmod(filepath.Join(bin, "chown"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		write(t, filepath.Join(bin, "stat"), "#!/bin/sh\nshift 2\nexec /usr/bin/stat -f '%i %l' \"$@\"\n")
		if err := os.Chmod(filepath.Join(bin, "stat"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	chown := "PATH='" + bin + "':\"$PATH\"\n"
	t.Run("a new folder", func(t *testing.T) {
		env := append(os.Environ(), "POPCAN_DATA="+filepath.Join(t.TempDir(), "new"))
		if code, out := runWith(t, env, chown, "prepare_data"); code != 0 {
			t.Fatal(code, out)
		}
	})
	t.Run("the server's own", func(t *testing.T) {
		env, dir := dataFolder(t, "popcan.db", "files/a")
		if code, out := runWith(t, env, mine+chown, "prepare_data"); code != 0 {
			t.Fatal(code, out)
		}
		if code, out := runWith(t, env, mine+chown, "repair_data"); code != 0 || out != "" {
			t.Fatal("repaired what is right", code, out)
		}
		if st, err := os.Stat(dir); err != nil || st.Mode().Perm() != 0o700 {
			t.Fatal(st, err)
		}
	})
	t.Run("the record of the binder nodes", func(t *testing.T) {
		env, _ := dataFolder(t, "binder-nodes")
		if code, out := runWith(t, env, chown, "prepare_data"); code != 0 {
			t.Fatal(code, out)
		}
		if code, out := runWith(t, env, chown, "repair_data"); code != 0 || out != "" {
			t.Fatal(code, out)
		}
	})
	t.Run("root's copy of Popcan's data", func(t *testing.T) {
		env, dir := dataFolder(t, "popcan.db", "files/a", "binder-nodes")
		if err := os.Symlink("/etc/hosts", filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
		if code, out := runWith(t, env, chown, "prepare_data"); code != 0 || strings.Contains(out, "popcan.db") {
			t.Fatal("changed files while the server may run", code, out)
		}
		code, out := runWith(t, env, chown, "repair_data")
		if code != 0 || !strings.Contains(out, "gave 4 files") || !strings.Contains(out, "CHOWN -h 65532:65532 ") {
			t.Fatal(code, out)
		}
		for _, want := range []string{"/popcan.db", "/files", "/files/a", "/link"} {
			if !strings.Contains(out, dir+want) {
				t.Errorf("%s stays: %s", want, out)
			}
		}
		if strings.Contains(out, "binder-nodes") || strings.Contains(out, "/etc/hosts") {
			t.Error(out)
		}
	})
	t.Run("a folder of something else", func(t *testing.T) {
		env, _ := dataFolder(t, "photos/a.jpg")
		if code, out := runWith(t, env, chown, "prepare_data"); code != 1 || !strings.Contains(out, "POPCAN_DATA") || strings.Contains(out, "CHOWN") {
			t.Fatal(code, out)
		}
	})
	t.Run("a second name of a host's file", func(t *testing.T) {
		env, dir := dataFolder(t, "popcan.db")
		outside := filepath.Join(t.TempDir(), "secret")
		write(t, outside, "x")
		if err := os.Link(outside, filepath.Join(dir, "twin")); err != nil {
			t.Skip(err)
		}
		if err := os.Link(filepath.Join(dir, "twin"), filepath.Join(dir, "triplet")); err != nil {
			t.Fatal(err)
		}
		if code, out := runWith(t, env, chown, "prepare_data"); code != 1 || !strings.Contains(out, "/t") || !strings.Contains(out, "outside") || strings.Contains(out, "CHOWN") {
			t.Fatal(code, out)
		}
	})
	t.Run("two names of one file, both in the folder", func(t *testing.T) {
		env, dir := dataFolder(t, "popcan.db", "files/a", "files/b")
		for old, name := range map[string]string{"files/a": "same\nname", "files/b": "files/c"} {
			if err := os.Link(filepath.Join(dir, old), filepath.Join(dir, name)); err != nil {
				t.Skip(err)
			}
		}
		if code, out := runWith(t, env, chown, "prepare_data"); code != 0 {
			t.Fatal(code, out)
		}
	})
}

func TestDataIsRepairedWhileNoServerRuns(t *testing.T) {
	t.Parallel()
	body := function(t, "install")
	rm, repair, start := strings.Index(body, "set_server_aside"), strings.Index(body, "repair_data"), strings.Index(body, "start_server ")
	if rm < 0 || repair < rm || start < repair {
		t.Fatal("repair_data must come after the old server stopped and before the new one starts", rm, repair, start)
	}
}

func serverArgs(t *testing.T, prelude string) string {
	t.Helper()
	got, _ := startedServer(t, prelude, "")
	return got
}

func startedServer(t *testing.T, prelude, tls string) (args, said string) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "args")
	write(t, filepath.Join(dir, "bin", "docker"), "#!/bin/sh\n[ \"$1\" = run ] && printf '%s\\n' \"$@\" >\""+file+"\"\nexit 0\n")
	if err := os.Chmod(filepath.Join(dir, "bin", "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	code, out := runWith(t, env, prelude, "start_server", "8080:8080", "", "999", tls)
	if code != 0 {
		t.Fatal(out)
	}
	return "\n" + read(t, file), out
}

func TestPodmanServerMountsTheRuntimeDirectory(t *testing.T) {
	t.Parallel()
	got := serverArgs(t, "engine_is_podman() { true; }\nhas_podman_sock_service() { true; }")
	if want := "\n-v\n/run/podman:/run/podman\n"; !strings.Contains(got, want) {
		t.Errorf("docker run lacks %q:%s", want, got)
	}
	if strings.Contains(got, "/var/run/docker.sock") {
		t.Errorf("a Podman server still mounts the docker.sock symlink, which is gone when Podman starts it at boot:%s", got)
	}
	for _, prelude := range []string{
		"engine_is_podman() { false; }\nhas_podman_sock_service() { true; }",
		"engine_is_podman() { true; }\nhas_podman_sock_service() { false; }",
	} {
		got = serverArgs(t, prelude)
		if want := "\n-v\n/var/run/docker.sock:/var/run/docker.sock\n"; !strings.Contains(got, want) {
			t.Errorf("%s: docker run lacks %q:%s", prelude, want, got)
		}
	}
}

func TestPodmanSockService(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "podman-sock")
	if code, out := run(t, "write_podman_sock", p); code != 0 {
		t.Fatal(out)
	}
	got := read(t, p)
	golden(t, "podman-sock", got)
	if strings.Contains(got, "need podman") {
		t.Error("podman-sock needs podman, so one container that fails in podman's start_post keeps the socket 0600 root:root")
	}
	for _, want := range []string{"\tafter podman\n", "supervisor=supervise-daemon\n", "command=/usr/local/sbin/popcan-podman-sock\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("podman-sock lacks %q", want)
		}
	}
	lima := read(t, heredoc(t, limaScript(t), "cat >/etc/init.d/podman-sock <<'INIT'", "INIT"))
	if want := strings.ReplaceAll(got, "\t", "  "); lima != want {
		t.Fatalf("the Lima VM's podman-sock differs from the installer's:\n%s", lima)
	}
	lima = read(t, heredoc(t, limaScript(t), "cat >/usr/local/sbin/popcan-podman-sock <<'SOCK'", "SOCK"))
	if want := strings.ReplaceAll(podmanSockWatch(t), "\t", "  "); lima != want {
		t.Fatalf("the Lima VM's popcan-podman-sock differs from the installer's:\n%s", lima)
	}
}

func podmanSockWatch(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "popcan-podman-sock")
	if code, out := run(t, "write_podman_sock_watch", p); code != 0 {
		t.Fatal(out)
	}
	return read(t, p)
}

func TestPodmanSockKeepsEveryNewSocketOpenToTheGroup(t *testing.T) {
	t.Parallel()
	src := podmanSockWatch(t)
	golden(t, "popcan-podman-sock", src)
	script := filepath.Join(t.TempDir(), "popcan-podman-sock")
	write(t, script, src)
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
	cmd := exec.Command(shell(t), script, rundir, link, g.Name)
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

func TestPurgeRemovesWhatTheInstallerWrote(t *testing.T) {
	t.Parallel()
	code, out := run(t, "purge_paths")
	if code != 0 {
		t.Fatal(out)
	}
	paths := strings.Fields(out)
	for _, want := range []string{
		"/etc/containers/containers.conf.d/popcan-logs.conf",
		"/etc/containers/containers.conf.d/popcan-engine.conf",
		"/etc/systemd/journald.conf.d/popcan.conf",
		"/etc/periodic/hourly/popcan-logs",
		"/etc/periodic/daily/popcan-clean",
		"/etc/cron.hourly/popcan-logs",
		"/etc/cron.daily/popcan-clean",
		"/usr/local/sbin/popcan-logs",
		"/usr/local/sbin/popcan-clean",
		"/usr/local/sbin/popcan-binder",
		"/etc/systemd/system/popcan-binder.service",
		"/etc/systemd/system/popcan-server.service",
		"/dev/popcan-binder",
		"/etc/systemd/system/popcan-logs.service",
		"/etc/systemd/system/popcan-logs.timer",
		"/etc/systemd/system/popcan-clean.service",
		"/etc/systemd/system/popcan-clean.timer",
		"/etc/systemd/system/popcan-kernel-log.service",
		"/usr/local/sbin/popcan-kernel-log",
		"/var/log/popcan",
	} {
		if !slices.Contains(paths, want) {
			t.Errorf("purge keeps %s", want)
		}
	}
}

func TestTheSidecarGoesBeforeThePhone(t *testing.T) {
	t.Parallel()
	code, out := runWith(t, nil, `docker() { [ "$1" != ps ] || echo "ASK $*" >&3; }
xargs() { cat >/dev/null; }
exec 3>&1`, "uninstall")
	sidecar, all := strings.Index(out, "label=app.popcan.role=sidecar"), strings.Index(out, "label=app.popcan.device")
	if code != 0 || sidecar < 0 || sidecar > all {
		t.Fatal("Podman removes no container whose network another one uses", code, out)
	}
}

func TestPurgeStopsEveryUnitTheHostHas(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env := append(os.Environ(), "POPCAN_DATA="+filepath.Join(dir, "data"), "POPCAN_SWAPFILE_PATH="+filepath.Join(dir, "swap"))
	code, out := runWith(t, env, `docker() { :; }
command() { [ "$2" = systemctl ]; }
purge_paths() { echo "`+filepath.Join(dir, "unit")+`"; }
xargs() { cat >/dev/null; [ "$1" != rm ] || echo REMOVED; }
rm() { :; }
systemctl() {
	case "$*" in *popcan-binder.service*) return 1 ;; esac
	echo "CTL $*" >&3
}
exec 3>&1`, "uninstall", "--purge")
	if code != 0 {
		t.Fatal(code, out)
	}
	removed := strings.Index(out, "REMOVED")
	for _, unit := range []string{"popcan-memory.service", "popcan-logs.timer", "popcan-clean.timer"} {
		if at := strings.Index(out, "CTL disable --now "+unit+"\n"); at < 0 || at > removed {
			t.Errorf("%s stays on a host without popcan-binder.service: %s", unit, out)
		}
	}
	if strings.LastIndex(out, "CTL daemon-reload") < removed {
		t.Errorf("systemd keeps the removed units: %s", out)
	}
}

const (
	debianCloud  = "6.12.115+deb13.1-cloud-arm64"
	debianDevs   = "../internal/devices/docker/testdata/proc-devices-debian13"
	debianMisc   = "../internal/devices/docker/testdata/proc-misc-debian13"
	binderfsDevs = "../internal/devices/docker/testdata/proc-devices"
)

func proc(t *testing.T, devices, misc string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "devices"), devices)
	write(t, filepath.Join(dir, "misc"), misc)
	return dir
}

func TestBinderDriver(t *testing.T) {
	t.Parallel()
	for want, dir := range map[string]string{
		"binderfs": proc(t, read(t, binderfsDevs), "200 tun\n"),
		"misc":     proc(t, read(t, debianDevs), read(t, debianMisc)),
		"partial":  proc(t, read(t, debianDevs), "261 binder\n200 tun\n"),
		"none":     proc(t, read(t, debianDevs)+"  9 binder\n", "200 tun\n"),
	} {
		if code, out := run(t, "binder_driver", dir); code != 0 || strings.TrimSpace(out) != want {
			t.Errorf("%s: %d %q", want, code, out)
		}
		paths := map[string]string{binder.ProcDevices: "devices", binder.ProcMisc: "misc"}
		d, err := binder.Detect(func(p string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, paths[p])) })
		got := map[bool]string{true: "misc", false: "binderfs"}[d.Shared()]
		switch {
		case errors.Is(err, binder.ErrPartial):
			got = "partial"
		case err != nil:
			got = "none"
		}
		if got != want {
			t.Errorf("the server reads %s where the installer reads %s", got, want)
		}
	}
	if code, out := run(t, "binder_driver", t.TempDir()); code != 0 || strings.TrimSpace(out) != "none" {
		t.Errorf("no /proc: %d %q", code, out)
	}
}

func TestLoadBinder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	state := filepath.Join(dir, "driver")
	write(t, filepath.Join(dir, "bin", "apt-get"), `#!/bin/sh
echo "APT $*" >&2
[ "$1" = install ] || exit 0
[ -z "$AFTER" ] || { echo "$AFTER" >"$STATE"; exit 0; }
echo "E: Unable to locate package"
exit 100
`)
	if err := os.Chmod(filepath.Join(dir, "bin", "apt-get"), 0o755); err != nil {
		t.Fatal(err)
	}
	const stubs = `binder_driver() { cat "$STATE"; }
command() { case "$2" in apt-get) return 0 ;; apk) return 1 ;; esac; }
dpkg() { echo arm64; }
uname() { echo "$KERNEL"; }
is_ubuntu() { [ "$OS" = ubuntu ]; }
install_binder_nodes() { echo NODES; }
mountpoint() { return 0; }
mkdir() { :; }
modprobe() { [ -n "$LOADS" ] && echo "$LOADS" >"$STATE"; [ -n "$LOADS" ] || { echo "modprobe: FATAL: Module binder_linux not found" >&2; return 1; }; }
`
	cases := []struct {
		name, before, os, kernel, loads, after string
		code                                   int
		says, never                            []string
	}{
		{"debian loads the module", "none", "debian", "6.12.122+deb13-arm64", "misc", "", 0, []string{"NODES"}, []string{"modules-extra", "APT"}},
		{"debian's cloud kernel", "none", "debian", debianCloud, "", "", 1, []string{"apt-get install linux-image-arm64", "purge 'linux-image-cloud-*'", "reboot"}, []string{"modules-extra", "APT"}},
		{"another debian kernel", "none", "debian", "6.12.0-custom", "", "", 1, []string{"6.12.0-custom", "Module binder_linux not found"}, []string{"modules-extra", "APT"}},
		{"ubuntu gets the package", "none", "ubuntu", "7.0.0-1-generic", "", "binderfs", 0, []string{"linux-modules-extra-7.0.0-1-generic"}, []string{"NODES"}},
		{"ubuntu says why it cannot", "none", "ubuntu", "7.0.0-1-generic", "", "", 1, []string{"Unable to locate package"}, []string{"NODES"}},
		{"loaded with one device", "partial", "debian", "6.12.122+deb13-arm64", "", "", 1, []string{"reboot"}, []string{"NODES"}},
		{"already there", "misc", "debian", "6.12.122+deb13-arm64", "", "", 0, []string{"NODES"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			write(t, state, c.before)
			env := append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"), "STATE="+state, "OS="+c.os, "KERNEL="+c.kernel, "LOADS="+c.loads, "AFTER="+c.after)
			code, out := runWith(t, env, stubs, "load_binder")
			if code != c.code {
				t.Fatalf("exit %d: %s", code, out)
			}
			for _, s := range c.says {
				if !strings.Contains(out, s) {
					t.Errorf("no %q in %s", s, out)
				}
			}
			for _, s := range c.never {
				if strings.Contains(out, s) {
					t.Errorf("%q in %s", s, out)
				}
			}
		})
	}
}

func TestOnlyUbuntuHasModulesExtra(t *testing.T) {
	t.Parallel()
	for release, want := range map[string]int{
		"ID=ubuntu\nID_LIKE=debian\n":                               0,
		"ID=linuxmint\nID_LIKE=\"ubuntu debian\"\n":                 0,
		"PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nID=debian\n": 1,
		"ID=raspbian\nID_LIKE=debian\n":                             1,
	} {
		f := filepath.Join(t.TempDir(), "os-release")
		write(t, f, release)
		if code, out := run(t, "is_ubuntu", f); code != want {
			t.Errorf("%q: %d %s", release, code, out)
		}
	}
}

func TestBinderNodesAreForRootOnly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script, nodes, log := filepath.Join(dir, "popcan-binder"), filepath.Join(dir, "nodes"), filepath.Join(dir, "log")
	if code, out := runWith(t, append(os.Environ(), "POPCAN_DATA="+filepath.Join(dir, "it's data")), "", "write_binder_script", script); code != 0 {
		t.Fatal(out)
	}
	write(t, filepath.Join(dir, "bin", "mknod"), "#!/bin/sh\necho \"$@\" >>'"+log+"'\n")
	if err := os.Chmod(filepath.Join(dir, "bin", "mknod"), 0o755); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(dir, "it's data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(data, binder.NodesFile)
	boot := filepath.Join(dir, "boot_id")
	write(t, boot, "5e1b8ee4-0000-4000-8000-000000000001\n")
	try := func(misc string) (string, error) {
		_ = os.Remove(log)
		f := filepath.Join(dir, "misc")
		write(t, f, misc)
		cmd := exec.Command(shell(t), script, f, nodes, boot)
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for range 2 {
		if out, err := try(read(t, debianMisc)); err != nil {
			t.Fatal(err, out)
		}
		want := fmt.Sprintf("-m 0666 %[1]s/binder c 10 261\n-m 0666 %[1]s/hwbinder c 10 262\n-m 0666 %[1]s/vndbinder c 10 263\n", nodes)
		if got := read(t, log); got != want {
			t.Fatalf("%s, want %s", got, want)
		}
		if st, err := os.Stat(nodes); err != nil || st.Mode().Perm() != 0o700 {
			t.Fatal("the host's users reach the phone's binder", st, err)
		}
		d, err := binder.Detect(func(p string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, filepath.Base(p))) })
		if err != nil || !d.NodesMade([]byte(read(t, record)), []byte(read(t, boot))) {
			t.Fatal("the doctor does not read the record of the script", read(t, record), err)
		}
		if st, err := os.Stat(record); err != nil || st.Mode().Perm() != 0o644 {
			t.Fatal("the server cannot read the record", st, err)
		}
	}
	if out, err := try("261 binder\n"); err == nil || !strings.Contains(out, "hwbinder") {
		t.Fatal("a driver with one device passes", err, out)
	}
	if _, err := os.Stat(record); err == nil {
		t.Fatal("the record of devices that are gone stays")
	}
	if out, err := try("200 tun\n"); err != nil {
		t.Fatal(err, out)
	}
	if _, err := os.Stat(nodes); err == nil {
		t.Fatal("nodes of an earlier kernel stay")
	}
	unit := filepath.Join(dir, "popcan-binder.service")
	if code, out := run(t, "write_binder_unit", unit); code != 0 {
		t.Fatal(out)
	}
	golden(t, "popcan-binder.service", read(t, unit))
	if err := os.RemoveAll(data); err != nil {
		t.Fatal(err)
	}
	if out, err := try(read(t, debianMisc)); err != nil {
		t.Fatal("no nodes without the data directory", err, out)
	}
}

func TestTheBinderUnitMakesNoOrderingCycle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	unit := filepath.Join(dir, "popcan-binder.service")
	if code, out := run(t, "write_binder_unit", unit); code != 0 {
		t.Fatal(out)
	}
	if code, out := run(t, "write_server_unit", filepath.Join(dir, "popcan-server.service")); code != 0 {
		t.Fatal(out)
	}
	for line := range strings.Lines(read(t, unit)) {
		if strings.HasPrefix(line, "Before=") && strings.Contains(line, ".socket") {
			t.Fatalf("a socket comes before basic.target, a service after it: %s", line)
		}
	}
	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("no systemd-analyze")
	}
	for name, body := range map[string]string{
		"docker.service":         "[Unit]\nRequires=docker.socket\nAfter=network-online.target docker.socket\n[Service]\nExecStart=/bin/true\n",
		"docker.socket":          "[Socket]\nListenStream=/run/docker.sock\n",
		"podman.service":         "[Unit]\nRequires=podman.socket\nAfter=podman.socket\n[Service]\nExecStart=/bin/true\n",
		"podman.socket":          "[Socket]\nListenStream=/run/podman/podman.sock\n",
		"podman-restart.service": "[Unit]\nWants=network-online.target\nAfter=network-online.target\n[Service]\nType=oneshot\nExecStart=/bin/true\n",
	} {
		write(t, filepath.Join(dir, name), body)
	}
	for target, units := range map[string][]string{
		"multi-user.target": {"popcan-binder.service", "popcan-server.service", "docker.service", "podman.service", "podman-restart.service"},
		"sockets.target":    {"docker.socket", "podman.socket"},
	} {
		if err := os.Mkdir(filepath.Join(dir, target+".wants"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, u := range units {
			if err := os.Symlink(filepath.Join(dir, u), filepath.Join(dir, target+".wants", u)); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := exec.Command(analyze, "verify", "multi-user.target")
	cmd.Env = append(os.Environ(), "SYSTEMD_UNIT_PATH="+dir+":")
	if out, _ := cmd.CombinedOutput(); strings.Contains(string(out), "cycle") {
		t.Fatalf("%s", out)
	}
}

func TestKernelLogOfThisBootAndTheOneBefore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script, logs, bootID := filepath.Join(dir, "popcan-kernel-log"), filepath.Join(dir, "logs"), filepath.Join(dir, "boot_id")
	if code, out := run(t, "write_kernel_log_script", script); code != 0 {
		t.Fatal(out)
	}
	journal := filepath.Join(dir, "journal")
	write(t, filepath.Join(dir, "bin", "journalctl"), `#!/bin/sh
while [ $# -gt 0 ]; do
	case "$1" in
	-b) boot="$2"; shift ;;
	--cursor-file=*) cursor="${1#*=}" ;;
	esac
	shift
done
f="`+journal+`/$boot"
[ -f "$f" ] || exit 1
from="$(cat "$cursor" 2>/dev/null || echo 0)"
tail -c "+$((from + 1))" "$f"
wc -c <"$f" | tr -d ' ' >"$cursor"
`)
	if err := os.Chmod(filepath.Join(dir, "bin", "journalctl"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	keep := func(boot string) {
		t.Helper()
		write(t, bootID, boot+"\n")
		cmd := exec.Command(shell(t), script, logs, bootID)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
			t.Fatalf("%v %s", err, out)
		}
	}
	now, earlier := filepath.Join(logs, "kernel.log"), filepath.Join(logs, "kernel.previous.log")

	write(t, filepath.Join(journal, "-1"), "zero dies\n")
	write(t, filepath.Join(journal, "a1"), "one starts\n")
	keep("a-1")
	if read(t, earlier) != "zero dies\n" || read(t, now) != "one starts\n" {
		t.Fatalf("first run: %q %q", read(t, earlier), read(t, now))
	}
	write(t, filepath.Join(journal, "a1"), "one starts\none works\n")
	keep("a-1")
	keep("a-1")
	if got := read(t, now); got != "one starts\none works\n" {
		t.Fatalf("same boot: %q", got)
	}

	write(t, filepath.Join(journal, "a1"), "one starts\none works\none panics\n")
	write(t, filepath.Join(journal, "b2"), "two starts\n")
	keep("b-2")
	if read(t, earlier) != "one starts\none works\none panics\n" || read(t, now) != "two starts\n" {
		t.Fatalf("after a reboot: %q %q", read(t, earlier), read(t, now))
	}

	if err := os.Remove(filepath.Join(journal, "b2")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(journal, "c3"), "three starts\n"+strings.Repeat("noise noise noise\n", 40<<10)+"three ends\n")
	keep("c-3")
	if got := read(t, earlier); got != "two starts\n" {
		t.Fatalf("the journal lost the boot before, and so did the copy: %q", got)
	}
	got := read(t, now)
	if len(got) > 256<<10 || !strings.HasPrefix(got, "three starts\n") || !strings.HasSuffix(got, "three ends\n") || !strings.Contains(got, "cut by popcan-kernel-log") {
		t.Fatalf("%d bytes kept", len(got))
	}
	if st, err := os.Stat(now); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatal(st, err)
	}
}

func TestTheKernelLogWaitsForAnotherRun(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("no flock")
	}
	dir := t.TempDir()
	script, logs, bootID := filepath.Join(dir, "popcan-kernel-log"), filepath.Join(dir, "logs"), filepath.Join(dir, "boot_id")
	if code, out := run(t, "write_kernel_log_script", script); code != 0 {
		t.Fatal(out)
	}
	write(t, filepath.Join(dir, "bin", "journalctl"), "#!/bin/sh\nsleep 0.1\necho \"boot $4\"\n")
	if err := os.Chmod(filepath.Join(dir, "bin", "journalctl"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, bootID, "b-2\n")
	write(t, filepath.Join(logs, "boot"), "a1\n")
	write(t, filepath.Join(logs, "kernel.log"), "one starts\n")
	var both []*exec.Cmd
	for range 2 {
		cmd := exec.Command(shell(t), script, logs, bootID)
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		both = append(both, cmd)
	}
	for _, cmd := range both {
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}
	if got := read(t, filepath.Join(logs, "kernel.previous.log")); got != "one starts\nboot a1\n" {
		t.Fatalf("the boot before: %q", got)
	}
}

func TestKernelLogIsKeptBeforeTheJournalIsCut(t *testing.T) {
	t.Parallel()
	src := read(t, "install.sh")
	_, body, _ := strings.Cut(src, "\ncap_journald() {\n")
	if keep, caps := strings.Index(body, "keep_kernel_log"), strings.Index(body, "write_journald_caps"); keep < 0 || keep > caps {
		t.Fatal("the first install loses the boot before")
	}
	unit := filepath.Join(t.TempDir(), "unit")
	if code, out := run(t, "write_kernel_log_unit", unit); code != 0 {
		t.Fatal(out)
	}
	golden(t, "popcan-kernel-log.service", read(t, unit))
}

func TestJournaldDropIn(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "journald.conf.d")
	if code, out := run(t, "write_journald_caps", dir); code != 0 {
		t.Fatal(out)
	}
	golden(t, "journald-popcan.conf", read(t, filepath.Join(dir, "popcan.conf")))
}

func TestPodmanDropIn(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "containers.conf.d")
	if code, out := run(t, "write_podman_log_caps", dir); code != 0 {
		t.Fatal(out)
	}
	golden(t, "podman-logs.conf", read(t, filepath.Join(dir, "popcan-logs.conf")))
}

func TestPodmanEngineDropInIsWrittenBesideTheDistributionFile(t *testing.T) {
	t.Parallel()
	etc := t.TempDir()
	distribution := "[network]\nnetwork_backend = \"netavark\"\n"
	write(t, filepath.Join(etc, "containers.conf"), distribution)
	if code, out := run(t, "configure_podman_common", etc, filepath.Join(etc, "no-apparmor")); code != 0 {
		t.Fatal(out)
	}
	golden(t, "podman-engine.conf", read(t, filepath.Join(etc, "containers.conf.d", "popcan-engine.conf")))
	golden(t, "podman-logs.conf", read(t, filepath.Join(etc, "containers.conf.d", "popcan-logs.conf")))
	if got := read(t, filepath.Join(etc, "containers.conf")); got != distribution {
		t.Fatalf("the distribution's containers.conf changed:\n%s", got)
	}
}

// Debian's profile of crun and the one of the container keep the processes of a container from ending each other.
func TestPodmanRunsRuncUnderAppArmor(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	on, off := filepath.Join(dir, "on"), filepath.Join(dir, "off")
	write(t, on, "Y\n")
	write(t, off, "N\n")
	for file, want := range map[string]string{on: "runc", off: "crun", filepath.Join(dir, "none"): "crun"} {
		if code, out := run(t, "configure_podman_common", dir, file); code != 0 {
			t.Fatal(out)
		}
		if got := read(t, filepath.Join(dir, "containers.conf.d", "popcan-engine.conf")); !strings.Contains(got, "\nruntime = \""+want+"\"\n") {
			t.Errorf("%s: %s", file, got)
		}
	}
}

func TestPodmanPackages(t *testing.T) {
	t.Parallel()
	for _, block := range []string{read(t, "install.sh"), limaScript(t)} {
		if !regexp.MustCompile(`apk add [^\n]*\bpodman\b[^\n]*\bcatatonit\b`).MatchString(block) {
			t.Error("Podman on Alpine comes without its init")
		}
	}
	if !regexp.MustCompile(`apk add [^\n]*\bpodman\b[^\n]* "\$\(podman_runtime\)"`).MatchString(read(t, "install.sh")) {
		t.Error("Podman on Alpine may come without the runtime it is set to")
	}
}

func TestPodmanOnDebian(t *testing.T) {
	t.Parallel()
	const all = "podman podman-docker catatonit runc"
	const fresh, rerun = "setup_podman_debian", "setup_container_engine"
	for name, c := range map[string]struct {
		fn, installed, fails string
		foreign              bool
		runtime              string
		code                 int
		want                 []string
		says                 string
	}{
		"a new host":                              {fn: fresh, want: []string{"apt-get update -qq", "apt-get install -y -qq " + all, "configure", "restart"}},
		"a new host with a broken source":         {fn: fresh, fails: "update", want: []string{"apt-get update -qq", "apt-get install -y -qq " + all, "configure", "restart"}, says: "package sources"},
		"a new host without the packages":         {fn: fresh, fails: "install", code: 1, want: []string{"apt-get update -qq", "apt-get install -y -qq " + all}, says: "installing podman failed"},
		"nothing is missing":                      {fn: rerun, installed: all, fails: "update install", want: []string{"configure", "restart"}},
		"the runtime is missing":                  {fn: rerun, installed: "podman podman-docker catatonit", fails: "update", want: []string{"apt-get update -qq", "apt-get install -y -qq runc", "configure", "restart"}, says: "package sources"},
		"the runtime cannot be had":               {fn: rerun, installed: "podman podman-docker catatonit", fails: "update install", want: []string{"apt-get update -qq", "apt-get install -y -qq runc"}, says: "stays as it is"},
		"another's Podman without an init":        {fn: rerun, foreign: true, installed: "podman podman-docker runc", runtime: "runc", want: []string{"apt-get update -qq", "apt-get install -y -qq catatonit"}},
		"another's Podman, its init not in reach": {fn: rerun, foreign: true, installed: "podman podman-docker", runtime: "runc", fails: "update install", want: []string{"apt-get update -qq", "apt-get install -y -qq catatonit"}, says: "catatonit"},
		"another's Podman with crun":              {fn: rerun, foreign: true, installed: all, runtime: "crun", says: "runtime = \"runc\""},
		"another's Podman as it should be":        {fn: rerun, foreign: true, installed: all, runtime: "runc"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			calls, conf := filepath.Join(dir, "calls"), filepath.Join(dir, "popcan-engine.conf")
			write(t, calls, "")
			if !c.foreign {
				write(t, conf, "")
			}
			for tool, script := range map[string]string{
				"apt-get":    `echo "apt-get $*" >>"$CALLS"; case " $FAILS " in *" $1 "*) exit 100 ;; esac`,
				"dpkg-query": `for p; do :; done; case " $INSTALLED " in *" $p "*) printf installed ;; *) exit 1 ;; esac`,
				"systemctl":  `[ "$1" != try-restart ] || echo restart >>"$CALLS"`,
				"podman":     `echo "$RUNTIME"`,
			} {
				write(t, filepath.Join(dir, tool), "#!/bin/sh\n"+script+"\n")
				if err := os.Chmod(filepath.Join(dir, tool), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			const stubs = `configure_podman_common() { echo configure >>"$CALLS"; }
podman_runtime() { echo runc; }
wait_socket() { :; }
engine_answers() { :; }
engine_is_podman() { :; }
has_podman_sock_service() { false; }
podman_engine_conf="$CONF"
`
			env := append(os.Environ(), "CALLS="+calls, "CONF="+conf, "INSTALLED="+c.installed, "FAILS="+c.fails, "RUNTIME="+c.runtime, "PATH="+dir+":"+os.Getenv("PATH"))
			code, out := runWith(t, env, stubs, c.fn)
			if got := strings.Split(strings.TrimSpace(read(t, calls)), "\n"); code != c.code || strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("exit %d, calls %q\n%s", code, got, out)
			}
			if c.says == "" && out != "" || !strings.Contains(out, c.says) {
				t.Errorf("it says %q", out)
			}
		})
	}
}

func TestSystemdTimers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if code, out := run(t, "write_timers", dir); code != 0 {
		t.Fatal(out)
	}
	var b strings.Builder
	for _, name := range []string{"popcan-logs.service", "popcan-logs.timer", "popcan-clean.service", "popcan-clean.timer"} {
		fmt.Fprintf(&b, "# %s\n%s", name, read(t, filepath.Join(dir, name)))
	}
	golden(t, "systemd-units", b.String())
}

func TestBusyboxSyslog(t *testing.T) {
	t.Parallel()
	const capped = `SYSLOGD_OPTS="-t -s 200 -b 1"` + "\n"
	cases := []struct {
		name, before, after string
		changed             bool
	}{
		{name: "absent", after: capped, changed: true},
		{name: "alpine default", before: "# options\nSYSLOGD_OPTS=\"-t\"\n", after: "# options\n" + capped, changed: true},
		{name: "single quotes", before: "SYSLOGD_OPTS='-t'\n", after: capped, changed: true},
		{name: "unquoted", before: "SYSLOGD_OPTS=-t\n", after: capped, changed: true},
		{name: "empty", before: "SYSLOGD_OPTS=\"\"\n", after: "SYSLOGD_OPTS=\"-s 200 -b 1\"\n", changed: true},
		{name: "other file", before: "SYSLOGD_OPTS=\"-t -O /var/log/my-syslog\"\n", after: "SYSLOGD_OPTS=\"-t -O /var/log/my-syslog -s 200 -b 1\"\n", changed: true},
		{name: "own rotations", before: "SYSLOGD_OPTS=\"-t -b 3\"\n", after: "SYSLOGD_OPTS=\"-t -b 3 -s 200\"\n", changed: true},
		{name: "no options line", before: "# options\n", after: "# options\n" + capped, changed: true},
		{name: "own size", before: "SYSLOGD_OPTS=\"-t -s 2048 -b 3\"\n", after: "SYSLOGD_OPTS=\"-t -s 2048 -b 3\"\n"},
		{name: "own size, no space", before: "SYSLOGD_OPTS='-s2048'\n", after: "SYSLOGD_OPTS='-s2048'\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "conf.d", "syslog")
			if c.before != "" {
				write(t, f, c.before)
			}
			code, out := run(t, "cap_busybox_syslog", f)
			if (code == 0) != c.changed {
				t.Fatalf("exit %d %s", code, out)
			}
			if got := read(t, f); got != c.after {
				t.Fatalf("%q", got)
			}
			left, _ := filepath.Glob(f + ".*")
			if len(left) != 0 {
				t.Fatal("backup left behind", left)
			}
			if code, _ := run(t, "cap_busybox_syslog", f); code == 0 || read(t, f) != c.after {
				t.Fatal("second run changed the file")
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

func fill(t *testing.T, path string, size int, at time.Time) {
	t.Helper()
	b := bytes.Repeat([]byte("a"), size)
	if size > 0 {
		b[size-1] = 'z'
	}
	write(t, path, string(b))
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

func checkLogs(t *testing.T, script string) {
	t.Helper()
	logs := t.TempDir()
	old := time.Now().Add(-4 * 24 * time.Hour)
	for _, name := range []string{"syslog", "kern.log", "auth.log", "messages", "cloud-init.log", "cloud-init-output.log", "dpkg.log", "apt/term.log", "apt/history.log", "unattended-upgrades/unattended-upgrades.log", "lima-guestagent.log", "daemon.log"} {
		fill(t, filepath.Join(logs, name), 600<<10, time.Time{})
	}
	fill(t, filepath.Join(logs, "btmp"), 1<<20, time.Time{})
	fill(t, filepath.Join(logs, "sysstat/sa19"), 300<<10, time.Time{})
	fill(t, filepath.Join(logs, "lastlog"), 10, old)
	fill(t, filepath.Join(logs, "docker.log"), 100<<10, old)
	fill(t, filepath.Join(logs, "wtmp"), 10<<10, old)
	for _, name := range []string{"messages.0", "syslog.1", "dpkg.log.2.gz", "kern.log.old"} {
		fill(t, filepath.Join(logs, name), 10, time.Time{})
	}
	fill(t, filepath.Join(logs, "journal/x/system.journal"), 2<<20, old)
	for _, name := range []string{"kernel.log", "kernel.previous.log"} {
		fill(t, filepath.Join(logs, "popcan", name), 256<<10, old)
	}
	quiet, err := os.Stat(filepath.Join(logs, "docker.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(shell(t), script, logs)
	cmd.Env = stubs(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, gone := range []string{"messages.0", "syslog.1", "dpkg.log.2.gz", "kern.log.old"} {
		if _, err := os.Stat(filepath.Join(logs, gone)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s stayed", gone)
		}
	}
	for _, emptied := range []string{"docker.log", "wtmp"} {
		st, err := os.Stat(filepath.Join(logs, emptied))
		if err != nil {
			t.Fatalf("%s was deleted, not emptied in place: %v", emptied, err)
		}
		if st.Size() != 0 {
			t.Errorf("%s untouched for 3 days kept %d bytes", emptied, st.Size())
		}
	}
	if st, _ := os.Stat(filepath.Join(logs, "docker.log")); !os.SameFile(quiet, st) {
		t.Error("docker.log is a new file; a daemon holding the old one writes into a deleted inode")
	}
	if b := read(t, filepath.Join(logs, "lastlog")); len(b) != 10 {
		t.Error("lastlog changed")
	}
	if b := read(t, filepath.Join(logs, "journal/x/system.journal")); len(b) != 2<<20 {
		t.Error("the journal was cut by hand")
	}
	for _, name := range []string{"kernel.log", "kernel.previous.log"} {
		if b := read(t, filepath.Join(logs, "popcan", name)); len(b) != 256<<10 {
			t.Errorf("%s was cut to %d bytes", name, len(b))
		}
	}
	if used := usedKiB(t, logs) - usedKiB(t, filepath.Join(logs, "journal")); used > 2048 {
		t.Errorf("%d KiB of logs outside the journal, want at most 2048", used)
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
	cmd = exec.Command(shell(t), script, small)
	cmd.Env = stubs(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if b := read(t, filepath.Join(small, "messages")); len(b) != 900<<10 {
		t.Error("cut a log while all logs fit")
	}
}

func checkClean(t *testing.T, script string) {
	t.Helper()
	tmp := t.TempDir()
	old := time.Now().Add(-4 * 24 * time.Hour)
	fill(t, filepath.Join(tmp, "stale"), 0, old)
	fill(t, filepath.Join(tmp, "fresh"), 0, time.Now())
	cmd := exec.Command(shell(t), script, tmp)
	cmd.Env = stubs(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(tmp, "stale")); !errors.Is(err, os.ErrNotExist) {
		t.Error("stale temporary file stayed")
	}
	if _, err := os.Stat(filepath.Join(tmp, "fresh")); err != nil {
		t.Error("fresh temporary file went")
	}
}

func TestLogJob(t *testing.T) {
	t.Parallel()
	script := filepath.Join(t.TempDir(), "popcan-logs")
	if code, out := run(t, "write_log_script", script); code != 0 {
		t.Fatal(out)
	}
	checkLogs(t, script)
}

func TestCleanJob(t *testing.T) {
	t.Parallel()
	script := filepath.Join(t.TempDir(), "popcan-clean")
	if code, out := run(t, "write_clean_script", script); code != 0 {
		t.Fatal(out)
	}
	checkClean(t, script)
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

func heredoc(t *testing.T, script, open, end string) string {
	t.Helper()
	_, body, ok := strings.Cut(script, open+"\n")
	if !ok {
		t.Fatalf("no %q", open)
	}
	body, _, ok = strings.Cut(body, "\n"+end+"\n")
	if !ok {
		t.Fatalf("%q is not closed", open)
	}
	p := filepath.Join(t.TempDir(), "script")
	if err := os.WriteFile(p, []byte(body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLimaVM(t *testing.T) {
	t.Parallel()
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
		`SYSLOGD_OPTS="-t -s 200 -b 1"`,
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
		_, after, _ := strings.Cut(script, "apk add --no-cache linux-lts")
		line, _, _ := strings.Cut(after, "\n")
		if strings.Contains(line+" ", unwanted) {
			t.Errorf("provision installs%s", unwanted)
		}
	}
	_, kernel, _ := strings.Cut(script, "if ! command -v podman")
	_, afterKernel, ok := strings.Cut(kernel, "\nfi\n")
	if !ok {
		t.Fatal("no first-install block")
	}
	for _, want := range []string{"apk add --no-cache linux-firmware-none", "apk del --no-cache git curl", "/etc/popcan-slim"} {
		if !strings.Contains(afterKernel, want) {
			t.Errorf("a VM provisioned before keeps what %q removes", want)
		}
	}
	golden(t, "podman-engine.conf", read(t, heredoc(t, script, "cat >/etc/containers/containers.conf.d/popcan-engine.conf <<'ENGINE'", "ENGINE")))
	golden(t, "podman-logs.conf", read(t, heredoc(t, script, "cat >/etc/containers/containers.conf.d/popcan-logs.conf <<'PODLOGS'", "PODLOGS")))
	checkLogs(t, heredoc(t, script, "cat >/etc/periodic/hourly/popcan-logs <<'LOGS'", "LOGS"))
	clean := heredoc(t, script, "cat >/etc/periodic/daily/popcan-clean <<'CLEAN'", "CLEAN")
	if !strings.Contains(read(t, clean), "fstrim /") {
		t.Fatal("cleanup job without fstrim")
	}
	checkClean(t, clean)
}

func memoryScript(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "popcan-memory")
	if code, out := run(t, "write_memory_script", p); code != 0 {
		t.Fatal(out)
	}
	return read(t, p)
}

func TestLimaRunsTheInstallersMemoryScript(t *testing.T) {
	t.Parallel()
	lima := read(t, heredoc(t, limaScript(t), "cat >/usr/local/sbin/popcan-memory <<'MEM'", "MEM"))
	if want := strings.ReplaceAll(memoryScript(t), "\t", "  "); lima != want {
		t.Fatalf("the Lima VM's popcan-memory differs from the installer's:\n%s", lima)
	}
}

func TestMemoryTuning(t *testing.T) {
	t.Parallel()
	src := strings.TrimRight(memoryScript(t), "\n")
	if last := src[strings.LastIndex(src, "\n")+1:]; last != mainLine {
		t.Fatalf("the last line of popcan-memory is %q, want %q", last, mainLine)
	}
	lib := filepath.Join(t.TempDir(), "memory-lib.sh")
	write(t, lib, strings.TrimSuffix(src, mainLine))
	dir := t.TempDir()
	meminfo := filepath.Join(dir, "meminfo")
	write(t, meminfo, "MemTotal:        2014252 kB\nMemFree:          102400 kB\n")
	const header = "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n"
	cases := []struct {
		name, swaps, setting, want string
		warns                      bool
	}{
		{"only zram swaps eagerly", header + "/dev/zram0 partition 3021376 0 100\n", "auto", "180", false},
		{"a disk swapfile beside zram swaps less", header + "/dev/zram0 partition 3021376 0 100\n/var/lib/popcan-swapfile file 2097148 0 10\n", "auto", "100", false},
		{"a disk swap alone is left to the kernel", header + "/dev/sda2 partition 2097148 0 -2\n", "auto", "", false},
		{"no swap is left to the kernel", header, "auto", "", false},
		{"the owner's value wins", header + "/dev/zram0 partition 3021376 0 100\n", "60", "60", false},
		{"a mistyped value is said and taken as auto", header + "/dev/zram0 partition 3021376 0 100\n", "6O", "180", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			swaps := filepath.Join(t.TempDir(), "swaps")
			write(t, swaps, c.swaps)
			cmd := exec.Command(shell(t), "-c", `. "$0"; swappiness_for "$1"`, lib, swaps)
			cmd.Env = append(os.Environ(), "POPCAN_SWAPPINESS="+c.setting)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%v %s", err, stderr.String())
			}
			if got := strings.TrimSpace(string(out)); got != c.want {
				t.Fatalf("swappiness %q, want %q", got, c.want)
			}
			if said := strings.Contains(stderr.String(), "POPCAN_SWAPPINESS"); said != c.warns {
				t.Fatalf("stderr %q", stderr.String())
			}
		})
	}
	out, err := exec.Command(shell(t), "-c", `. "$0"; zram_bytes "$1"`, lib, meminfo).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got, want := strings.TrimSpace(string(out)), strconv.Itoa(2014252*1024*150/100); got != want {
		t.Fatalf("zram of %s bytes, want %s (150%% of RAM)", got, want)
	}
}

func TestRerunKeepsTheOwnersMemoryTuning(t *testing.T) {
	t.Parallel()
	conf := filepath.Join(t.TempDir(), "popcan-memory.conf")
	cases := []struct {
		name, conf, key, fallback, want string
	}{
		{"no file", "", "POPCAN_SWAPPINESS", "auto", "auto"},
		{"the owner's swappiness", "POPCAN_ZRAM=auto\nPOPCAN_SWAPPINESS=60\n", "POPCAN_SWAPPINESS", "auto", "60"},
		{"auto stays auto", "POPCAN_SWAPPINESS=auto\n", "POPCAN_SWAPPINESS", "auto", "auto"},
		{"the owner's page cluster", "POPCAN_PAGE_CLUSTER=3\n", "POPCAN_PAGE_CLUSTER", "0", "3"},
		{"anything but a number or auto is dropped", "POPCAN_SWAPPINESS=$(reboot)\n", "POPCAN_SWAPPINESS", "auto", "auto"},
		{"a missing key falls back", "POPCAN_ZRAM=auto\n", "POPCAN_PAGE_CLUSTER", "0", "0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_ = os.Remove(conf)
			if c.conf != "" {
				write(t, conf, c.conf)
			}
			code, out := run(t, "memory_conf_value", conf, c.key, c.fallback)
			if code != 0 || strings.TrimSpace(out) != c.want {
				t.Fatalf("%d %q, want %q", code, out, c.want)
			}
		})
	}
}

func TestThePhoneListIsComplete(t *testing.T) {
	t.Parallel()
	calls, tests := map[string][]string{}, []string{}
	for _, pattern := range []string{"../internal/app/it_*test.go", "../internal/devices/docker/it_*test.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatal(pattern, err)
		}
		for _, name := range files {
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Recv != nil {
					continue
				}
				if strings.HasPrefix(fn.Name.Name, "TestIT") {
					tests = append(tests, fn.Name.Name)
				}
				ast.Inspect(fn, func(n ast.Node) bool {
					if c, ok := n.(*ast.CallExpr); ok {
						if id, ok := c.Fun.(*ast.Ident); ok {
							calls[fn.Name.Name] = append(calls[fn.Name.Name], id.Name)
						}
					}
					return true
				})
			}
		}
	}
	var boots func(name string, seen map[string]bool) bool
	boots = func(name string, seen map[string]bool) bool {
		if name == "leaveNoPhone" || name == "itProvider" {
			return true
		}
		if seen[name] {
			return false
		}
		seen[name] = true
		return slices.ContainsFunc(calls[name], func(c string) bool { return boots(c, seen) })
	}
	m := regexp.MustCompile(`(?m)^names='([A-Za-z ]+)'$`).FindStringSubmatch(read(t, "../scripts/it-phone.sh"))
	if m == nil {
		t.Fatal("scripts/it-phone.sh names no tests")
	}
	listed := strings.Fields(m[1])
	for _, name := range tests {
		if short := strings.TrimPrefix(name, "TestIT"); boots(name, map[string]bool{}) != slices.Contains(listed, short) {
			t.Errorf("%s boots a phone: %v, in scripts/it-phone.sh: %v", name, !slices.Contains(listed, short), slices.Contains(listed, short))
		}
	}
	for _, short := range listed {
		if !slices.Contains(tests, "TestIT"+short) {
			t.Errorf("scripts/it-phone.sh names TestIT%s, which is gone", short)
		}
	}
}

func TestPhoneRunNeedsEveryTestToPass(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "log")
	for _, c := range []struct {
		name, log string
		code      int
	}{
		{"both passed", "--- PASS: TestITOne (1.00s)\n--- PASS: TestITTwo (1.00s)\n", 0},
		{"one is gone", "--- PASS: TestITOne (1.00s)\n", 1},
		{"one is skipped", "--- PASS: TestITOne (1.00s)\n--- SKIP: TestITTwo (1.00s)\n", 1},
		{"one like it passed", "--- PASS: TestITOne (1.00s)\n--- PASS: TestITTwoMore (1.00s)\n", 1},
	} {
		write(t, log, c.log)
		cmd := exec.Command("bash", "../scripts/it-phone.sh", "--passed", log, "One", "Two")
		out, _ := cmd.CombinedOutput()
		if cmd.ProcessState.ExitCode() != c.code {
			t.Errorf("%s: %d %s", c.name, cmd.ProcessState.ExitCode(), out)
		}
	}
}
