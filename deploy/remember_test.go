package deploy

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"text/template"

	"github.com/popcan-app/popcan/internal/settings"
)

// TestFakeDocker is the docker of these tests when a script runs it: it answers from the files in $FAKE and runs the installer's own templates.
func TestFakeDocker(t *testing.T) {
	dir := os.Getenv("FAKE")
	if dir == "" {
		t.Skip("run by the scripts")
	}
	args := os.Args[slices.Index(os.Args, "--")+1:]
	line := strings.Join(args, " ")
	f, err := os.OpenFile(filepath.Join(dir, "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(9)
	}
	_, _ = io.WriteString(f, line+"\n")
	_ = f.Close()
	file := func(name string) string {
		return filepath.Join(dir, map[string]string{"popcan": "server.json", "popcan-before": "before.json"}[name])
	}
	try := func(err error) {
		if err != nil {
			os.Exit(1)
		}
	}
	last := args[len(args)-1]
	fails, _ := os.ReadFile(filepath.Join(dir, "fails"))
	if slices.Contains(strings.Split(string(fails), "\n"), args[0]) {
		if args[0] == "run" {
			try(os.WriteFile(file("popcan"), []byte(neverStarted), 0o600))
		}
		os.Exit(1)
	}
	switch {
	case strings.HasPrefix(line, "container inspect "):
		_, err := os.Stat(file(last))
		try(err)
	case args[0] == "rename":
		if _, err := os.Stat(file(last)); err == nil {
			os.Exit(1)
		}
		try(os.Rename(file(args[1]), file(last)))
	case args[0] == "start" || args[0] == "stop":
		_, err := os.Stat(file(last))
		try(err)
	case args[0] == "rm":
		try(os.Remove(file(last)))
	case args[0] == "run":
		if _, err := os.Stat(file("popcan")); err == nil {
			os.Exit(1)
		}
		try(os.WriteFile(file("popcan"), []byte(serverJSON(homePort, dockerMounts)), 0o600))
	case args[0] == "inspect":
		b, err := os.ReadFile(file(last))
		var v any
		if err != nil || json.Unmarshal(b, &v) != nil {
			os.Exit(1)
		}
		if template.Must(template.New("").Funcs(template.FuncMap{"json": func(v any) (string, error) {
			b, err := json.Marshal(v)
			return string(b), err
		}}).Parse(args[2])).Execute(os.Stdout, v) != nil {
			os.Exit(1)
		}
		_, _ = os.Stdout.WriteString("\n")
	case args[0] == "pull":
		if b, err := os.ReadFile(filepath.Join(dir, "pull")); err == nil {
			for want := range strings.Lines(string(b)) {
				if ref, msg, _ := strings.Cut(strings.TrimSpace(want), " "); ref == args[len(args)-1] {
					_, _ = os.Stderr.WriteString(msg + "\n")
					os.Exit(1)
				}
			}
		}
	case strings.HasPrefix(line, "image inspect -f"):
		b, _ := os.ReadFile(filepath.Join(dir, "tags"))
		_, _ = os.Stdout.Write(b)
	case strings.HasPrefix(line, "image ls"):
		b, _ := os.ReadFile(filepath.Join(dir, "pins"))
		_, _ = os.Stdout.Write(b)
	case strings.HasPrefix(line, "image inspect"):
		b, _ := os.ReadFile(filepath.Join(dir, "local"))
		if !slices.Contains(strings.Fields(string(b)), args[2]) {
			os.Exit(1)
		}
	}
	os.Exit(0)
}

func fakeDocker(t *testing.T, server string) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	if server != "" {
		write(t, filepath.Join(dir, "server.json"), server)
	}
	self, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "bin", "docker"), "#!/bin/sh\nGORACE=atexit_sleep_ms=0 FAKE='"+dir+"' exec '"+self+"' -test.run='^TestFakeDocker$' -- \"$@\"\n")
	if err := os.Chmod(filepath.Join(dir, "bin", "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, append(os.Environ(), "POPCAN_LISTEN=", "POPCAN_DATA=", "POPCAN_IMAGE=", "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
}

func serverJSON(ports, mounts string) string {
	return `{"Image":"sha256:old","State":{"StartedAt":"2026-12-24T10:00:00Z"},"Config":{"Image":"ghcr.io/popcan-app/popcan:main"},"HostConfig":{"PortBindings":` + ports + `},"Mounts":` + mounts + `}`
}

const (
	neverStarted = `{"Image":"sha256:new","State":{"StartedAt":"0001-01-01T00:00:00Z"},"HostConfig":{"PortBindings":{}},"Mounts":[]}`
	dockerMounts = `[{"Type":"bind","Source":"/var/run/docker.sock","Destination":"/var/run/docker.sock"},{"Type":"bind","Source":"/srv/my popcan","Destination":"/data"}]`
	homePort     = `{"443/tcp":[{"HostIp":"","HostPort":"443"}],"8080/tcp":[{"HostIp":"127.0.0.1","HostPort":"9090"}]}`
)

func TestAnUpgradeKeepsTheAddressAndTheData(t *testing.T) {
	t.Parallel()
	const show = `remembered() { keep_data; keep_listen; echo "DATA=$DATA LISTEN=$LISTEN PUBLISH=$(publish_flag)"; }`
	for name, c := range map[string]struct {
		server string
		env    []string
		code   int
		want   string
		says   []string
		quiet  bool
	}{
		"a new host":              {want: "DATA=/var/lib/popcan LISTEN=:8080 PUBLISH=8080:8080", quiet: true},
		"both are kept":           {server: serverJSON(homePort, dockerMounts), want: "DATA=/srv/my popcan LISTEN=127.0.0.1:9090 PUBLISH=127.0.0.1:9090:8080", says: []string{"POPCAN_LISTEN=127.0.0.1:9090", "POPCAN_DATA=/srv/my popcan"}},
		"every address":           {server: serverJSON(`{"8080/tcp":[{"HostIp":"","HostPort":"8080"}]}`, dockerMounts), want: "DATA=/srv/my popcan LISTEN=:8080 PUBLISH=8080:8080"},
		"an IPv6 address":         {server: serverJSON(`{"8080/tcp":[{"HostIp":"::1","HostPort":"8080"}]}`, dockerMounts), want: "DATA=/srv/my popcan LISTEN=[::1]:8080 PUBLISH=[::1]:8080:8080"},
		"variables win":           {server: serverJSON(homePort, dockerMounts), env: []string{"POPCAN_LISTEN=:80", "POPCAN_DATA=/other"}, want: "DATA=/other LISTEN=:80 PUBLISH=80:8080", quiet: true},
		"one variable":            {server: serverJSON(homePort, dockerMounts), env: []string{"POPCAN_DATA=/other"}, want: "DATA=/other LISTEN=127.0.0.1:9090 PUBLISH=127.0.0.1:9090:8080", says: []string{"POPCAN_LISTEN=127.0.0.1:9090"}},
		"no port is published":    {server: serverJSON(`{}`, dockerMounts), code: 1, says: []string{"set POPCAN_LISTEN"}},
		"two addresses":           {server: serverJSON(`{"8080/tcp":[{"HostIp":"127.0.0.1","HostPort":"8080"},{"HostIp":"192.0.2.7","HostPort":"8080"}]}`, dockerMounts), code: 1, says: []string{"set POPCAN_LISTEN"}},
		"a port of Docker's":      {server: serverJSON(`{"8080/tcp":[{"HostIp":"","HostPort":""}]}`, dockerMounts), code: 1, says: []string{"set POPCAN_LISTEN"}},
		"the data is in a volume": {server: serverJSON(homePort, `[{"Type":"volume","Source":"/var/lib/docker/volumes/x/_data","Destination":"/data"}]`), code: 1, says: []string{"set POPCAN_DATA"}},
		"no data at all":          {server: serverJSON(homePort, `[]`), code: 1, says: []string{"set POPCAN_DATA"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, env := fakeDocker(t, c.server)
			code, out := runWith(t, append(env, c.env...), show, "remembered")
			if code != c.code || !strings.Contains(out, c.want) || c.quiet && strings.Contains(out, "keeping") {
				t.Fatalf("%d %s", code, out)
			}
			for _, s := range c.says {
				if !strings.Contains(out, s) {
					t.Errorf("it does not say %q: %s", s, out)
				}
			}
		})
	}
}

func TestTheServerIsReadBeforeAnythingChanges(t *testing.T) {
	t.Parallel()
	body := function(t, "install")
	last := -1
	for _, step := range []string{"setup_container_engine", "keep_data", "keep_listen", `publish="$(publish_flag)"`, "prepare_data", "pull_server", "set_server_aside", "repair_data", "start_server ", `docker rm -f "$BEFORE"`, "start_at_boot", "drop_old_image"} {
		at := strings.Index(body, step)
		if at <= last {
			t.Fatalf("%q is out of order", step)
		}
		last = at
	}
	if !strings.Contains(read(t, "install.sh"), "\tmodules)\n\t\treturn_server\n\t\tkeep_data\n\t\tprepare_data\n") {
		t.Error("modules does not ask the server for its data directory first")
	}
	if strings.Contains(body, "image prune") {
		t.Error("the installer prunes images that are not its own")
	}
}

const hostStubs = `setup_container_engine() { :; }
prepare_data() { :; }
load_modules() { :; }
install_popcan_memory() { :; }
cap_logs() { :; }
install_jobs() { :; }
foreign_data() { :; }
start_at_boot() { :; }
setup_link() { :; }
crun_under_apparmor() { false; }
stat() { echo 999; }
nohup() { :; }
pull_pinned() { :; }
`

func here(dir, file string) bool {
	_, err := os.Stat(filepath.Join(dir, file))
	return err == nil
}

func TestAnUpgradeThatStopsHalfwayForgetsNothing(t *testing.T) {
	t.Parallel()
	was := serverJSON(homePort, dockerMounts)
	const asked = "POPCAN_LISTEN=127.0.0.1:9090 POPCAN_DATA='/srv/my popcan' POPCAN_IMAGE=ghcr.io/popcan-app/popcan:main POPCAN_TLS=1 sh install.sh install --git-port 2222"
	for name, c := range map[string]struct {
		fails, stubs string
		says         string
	}{
		"the data cannot be mended":     {stubs: `repair_data() { die "cannot chown"; }`, says: "the server that was here is back"},
		"the new one does not start":    {fails: "run", says: asked},
		"the terminal goes away":        {stubs: `repair_data() { kill -HUP $$; sleep 1; }`, says: "the server that was here is back"},
		"the old one cannot be stopped": {fails: "stop", says: "the server that was here is back"},
		"the old one does not run":      {fails: "run\nstart", says: "could not start"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, env := fakeDocker(t, was)
			write(t, filepath.Join(dir, "fails"), c.fails)
			code, out := runWith(t, env, hostStubs+c.stubs, "install", "--git-port", "2222")
			if code == 0 || !strings.Contains(out, c.says) {
				t.Fatal(code, out)
			}
			if got := read(t, filepath.Join(dir, "server.json")); got != was || here(dir, "before.json") {
				t.Fatalf("the settings are gone: %s\n%s", got, read(t, filepath.Join(dir, "calls")))
			}
		})
	}
}

func TestAnUpgradeThatWorksLeavesOneServer(t *testing.T) {
	t.Parallel()
	dir, env := fakeDocker(t, serverJSON(homePort, dockerMounts))
	if code, out := runWith(t, env, hostStubs, "install", ""); code != 0 || !here(dir, "server.json") || here(dir, "before.json") {
		t.Fatal(code, out, read(t, filepath.Join(dir, "calls")))
	}
}

func TestTheNextRunFindsTheServerAnotherLeftAside(t *testing.T) {
	t.Parallel()
	was, other := serverJSON(homePort, dockerMounts), serverJSON(`{"8080/tcp":[{"HostIp":"127.0.0.1","HostPort":"7070"}]}`, dockerMounts)
	for name, c := range map[string]struct{ now, want string }{
		"the new one was not made":  {"", "LISTEN=127.0.0.1:9090"},
		"the new one never started": {neverStarted, "LISTEN=127.0.0.1:9090"},
		"the new one took over":     {other, "LISTEN=127.0.0.1:7070"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, env := fakeDocker(t, c.now)
			write(t, filepath.Join(dir, "before.json"), was)
			code, out := runWith(t, env, `kept() { return_server; keep_listen; echo "LISTEN=$LISTEN"; }`, "kept")
			if code != 0 || !strings.HasSuffix(out, c.want+"\n") || here(dir, "before.json") {
				t.Fatal(code, out)
			}
		})
	}
}

func TestPurgeLeavesAnImageTheOwnerNamed(t *testing.T) {
	t.Parallel()
	const pin = "localhost/popcan/pinned:cccccccccccccccc"
	for name, c := range map[string]struct {
		tags string
		goes bool
	}{
		"no other name":   {"\n", true},
		"Podman's digest": {"node@sha256:cccc\n", true},
		"the owner's tag": {"node:22\nnode@sha256:cccc\n", false},
	} {
		dir, env := fakeDocker(t, "")
		write(t, filepath.Join(dir, "pins"), "sha256:node "+pin+"\n")
		write(t, filepath.Join(dir, "tags"), c.tags)
		_, out := runWith(t, env, "", "drop_pinned")
		calls := read(t, filepath.Join(dir, "calls"))
		if !strings.Contains(calls, "image rm "+pin) || strings.Contains(calls, "image rm sha256:node") != c.goes {
			t.Errorf("%s: %s\n%s", name, out, calls)
		}
	}
}

func TestUninstallAsksTheServerForItsData(t *testing.T) {
	t.Parallel()
	const gone = `rm() { echo "RM $*"; }
xargs() { cat >/dev/null; }
has_systemd() { false; }
command() { [ "$2" = docker ]; }`
	odd := serverJSON(homePort, `[]`)
	for name, c := range map[string]struct {
		server, purge string
		code          int
		says          string
		not           string
	}{
		"purge takes the server's folder":     {server: serverJSON(homePort, dockerMounts), purge: "--purge", says: "RM -rf /srv/my popcan ", not: "RM -rf /var/lib/popcan "},
		"purge of an unknown folder stops":    {server: odd, purge: "--purge", code: 1, says: "set POPCAN_DATA", not: "RM -rf"},
		"the containers go in any case":       {server: odd, says: "removed the server", not: "RM -rf"},
		"what a later install needs is named": {server: serverJSON(homePort, dockerMounts), says: "POPCAN_DATA='/srv/my popcan' POPCAN_LISTEN=127.0.0.1:9090", not: "RM -rf"},
	} {
		t.Run(name, func(t *testing.T) {
			_, env := fakeDocker(t, c.server)
			code, out := runWith(t, env, gone, "uninstall", c.purge)
			if code != c.code || !strings.Contains(out, c.says) || strings.Contains(out, c.not) {
				t.Fatalf("%d %s", code, out)
			}
		})
	}
}

func TestWhichImage(t *testing.T) {
	t.Parallel()
	const repo = "ghcr.io/popcan-app/popcan"
	const none = repo + ":latest Error response from daemon: manifest unknown\n"
	for name, c := range map[string]struct {
		server, image, fails, local string
		code                        int
		want                        string
		says                        string
	}{
		"a release":                          {want: repo + ":latest"},
		"no release yet":                     {fails: none, want: repo + ":main", says: "no release yet"},
		"no release yet, Docker's old words": {fails: repo + ":latest Error response from daemon: manifest for " + repo + ":latest not found: manifest unknown: manifest unknown\n", want: repo + ":main", says: "no release yet"},
		"no release yet, containerd's words": {fails: repo + `:latest Error response from daemon: failed to resolve reference "` + repo + `:latest": ` + repo + ":latest: not found\n", want: repo + ":main", says: "no release yet"},
		"no release yet, Podman's words":     {fails: repo + ":latest Error: initializing source docker://" + repo + ":latest: reading manifest latest in " + repo + ": manifest unknown\n", want: repo + ":main", says: "no release yet"},
		"no network":                         {fails: repo + ":latest Error: dial tcp: lookup ghcr.io: no such host\n", code: 1, says: "no such host"},
		"no network, but it is here":         {fails: repo + ":latest Error: no such host\n", local: repo + ":latest", want: repo + ":latest"},
		"neither tag":                        {fails: none + repo + ":main denied\n", code: 1, says: "cannot pull " + repo + ":main: denied"},
		"an install keeps its image":         {server: serverJSON(homePort, dockerMounts), want: repo + ":main", says: "POPCAN_IMAGE=" + repo + ":main"},
		"the variable wins":                  {server: serverJSON(homePort, dockerMounts), image: repo + ":0.1.0", want: repo + ":0.1.0"},
		"a named image is never replaced":    {image: repo + ":latest", fails: none, code: 1, says: "manifest unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, env := fakeDocker(t, c.server)
			write(t, filepath.Join(dir, "pull"), c.fails)
			write(t, filepath.Join(dir, "local"), c.local)
			code, out := runWith(t, append(env, "POPCAN_IMAGE="+c.image), `picked() { pull_server; echo "IMAGE=$IMAGE"; }`, "picked")
			if code != c.code || c.want != "" && !strings.HasSuffix(out, "IMAGE="+c.want+"\n") || !strings.Contains(out, c.says) {
				t.Fatalf("%d %s", code, out)
			}
			if c.fails == "" && strings.Contains(out, "no release") {
				t.Fatal(out)
			}
		})
	}
}

func TestTheOldImageGoesWhenNobodyNamesIt(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		old, tags string
		goes      bool
	}{
		"its tag moved on": {"sha256:before", "0", true},
		"it has a tag":     {"sha256:before", "1", false},
		"the same image":   {"sha256:old", "0", false},
		"no server before": {"", "0", false},
	} {
		dir, env := fakeDocker(t, serverJSON(homePort, dockerMounts))
		write(t, filepath.Join(dir, "tags"), c.tags)
		write(t, filepath.Join(dir, "calls"), "")
		if code, out := runWith(t, env, "", "drop_old_image", c.old); code != 0 || strings.Contains(read(t, filepath.Join(dir, "calls")), "image rm "+c.old) != c.goes {
			t.Errorf("%s: %d %s\n%s", name, code, out, read(t, filepath.Join(dir, "calls")))
		}
	}
}

// The server gives the same name: TestPruneSparesWhatPopcanPinned and pinTag in internal/devices/docker.
func TestTheSkillsImageIsPinnedAsTheServerDoes(t *testing.T) {
	t.Parallel()
	dir, env := fakeDocker(t, "")
	if code, out := runWith(t, env, `pinned() { pull_pinned "$AGENTS_IMAGE"; }`, "pinned"); code != 0 {
		t.Fatal(out)
	}
	_, digest, _ := strings.Cut(settings.AgentsImage, "@sha256:")
	want := "pull -q " + settings.AgentsImage + "\ntag " + settings.AgentsImage + " localhost/popcan/pinned:" + digest[:16] + "\n"
	if got := read(t, filepath.Join(dir, "calls")); got != want {
		t.Fatalf("%s\nwant\n%s", got, want)
	}
}

func TestAPodmanErrorAtBootIsNoMissingServer(t *testing.T) {
	t.Parallel()
	_, cond, ok := strings.Cut(read(t, "testdata/popcan-server.service"), "\nExecCondition=/bin/sh -c '")
	cond, _, end := strings.Cut(cond, "'\n")
	if !ok || !end {
		t.Fatal("no condition")
	}
	cond = strings.ReplaceAll(strings.ReplaceAll(cond, "$$", "$"), "/usr/bin/podman", "podman")
	for answer, want := range map[string]int{"0": 0, "1": 1, "125": 0} {
		if code, out := run(t, "eval", "podman() { return "+answer+"; }\n("+cond+")"); code != want {
			t.Errorf("podman answers %s: %d %s, want %d", answer, code, out, want)
		}
	}
}

func TestPodmanStartsTheServerAtBoot(t *testing.T) {
	t.Parallel()
	unit := filepath.Join(t.TempDir(), "popcan-server.service")
	calls := filepath.Join(t.TempDir(), "calls")
	run := func(podman, fn string) string {
		t.Helper()
		write(t, calls, "")
		if code, out := runWith(t, nil, `has_systemd() { true; }
engine_is_podman() { `+podman+`; }
systemctl() { echo "$*" >>"`+calls+`"; }
server_unit="`+unit+`"`, fn); code != 0 || out != "" {
			t.Fatal(code, out)
		}
		return read(t, calls)
	}
	if got := run("true", "start_at_boot"); got != "daemon-reload\nenable popcan-server.service\n" {
		t.Fatal(got)
	}
	golden(t, "popcan-server.service", read(t, unit))
	if got := run("false", "start_at_boot"); !strings.Contains(got, "disable popcan-server.service") {
		t.Fatal(got)
	}
	if _, err := os.Stat(unit); err == nil {
		t.Fatal("a host that moved to Docker keeps the unit")
	}
	if got := run("false", "start_at_boot"); got != "" {
		t.Fatal(got)
	}
	if body := function(t, "uninstall"); !strings.Contains(body, "\n\tdrop_server_unit\n") {
		t.Fatal("uninstall keeps the unit")
	}
}
