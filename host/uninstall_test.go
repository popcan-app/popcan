package host

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const uninstallPodman = `echo "$*" >>"$CALLS"
for last; do :; done
case "$*" in
"container exists popcan") ;;
"container exists "*) exit 1 ;;
*"label=app.popcan.tunnel.role=helper --format {{.Image}}") echo helper.example/image@sha256:1 ;;
"ps -a --filter label="*"{{.ID}}")
	[ "${EMPTY:-}" != 1 ] || exit 0
	l="${4#label=}"
	echo "id-$l"
	;;
"volume ls "*) echo "vol-${last#label=}" ;;
"images --filter dangling=true --filter label=org.opencontainers.image.source=https://github.com/popcan-app/popcan --format {{.ID}}") echo d4 ;;
"images --filter "*) ;;
"ps -aq") [ "${OWN:-}" != 1 ] || echo c1 ;;
"images "*) printf '%s\n' "ghcr.io/popcan-app/popcan main a1" "localhost/popcan/pinned 0123 b2" "ghcr.io/popcan-app/agents <none> b2" "docker.io/library/alpine 3.25 c3" ;;
esac`

type machine struct{ root, conf, data string }

func aMachine(t *testing.T) machine {
	t.Helper()
	root := t.TempDir()
	m := machine{root, filepath.Join(root, "etc/conf.d/popcan"), filepath.Join(root, "var/lib/popcan")}
	if err := os.CopyFS(root, os.DirFS("root")); err != nil {
		t.Fatal(err)
	}
	write(t, m.conf, read(t, "popcan.conf")+"DATA="+m.data+"\n", 0o644)
	write(t, m.conf+".address", "127.0.0.1:8080\n", 0o644)
	write(t, m.conf+".app-ports", "open\n", 0o644)
	write(t, filepath.Join(m.data, "popcan.db"), "x", 0o600)
	write(t, filepath.Join(root, "etc/local.d/popcan-first.start"), "", 0o755)
	return m
}

func (m machine) uninstall(t *testing.T, purge string, env ...string) (calls, out string, err error) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "calls")
	write(t, log, "", 0o644)
	cmd := exec.Command("sh", sbin+"popcan-uninstall", purge, m.conf, m.root)
	cmd.Env = append(programs(t, map[string]string{"podman": uninstallPodman, "id": "echo 0", "swapoff": "", "nft": `echo "nft $*" >>"$CALLS"`, "delgroup": `echo "delgroup $*" >>"$CALLS"`, "deluser": "", "rc-service": "", "rc-update": "", "flock": "", "timeout": `shift; exec "$@"`, "btrfs": "", "sync": "", "sleep": "", "umount": `[ "${STAYS:-}" != "in use" ]`}), append(env, "CALLS="+log)...)
	b, err := cmd.CombinedOutput()
	return read(t, log), string(b), err
}

func TestUninstallKeepsTheData(t *testing.T) {
	t.Parallel()
	m := aMachine(t)
	calls, out, err := m.uninstall(t, "")
	if err != nil {
		t.Fatal(err, out)
	}
	order := -1
	for _, want := range []string{
		"rm -f -t 30 popcan\n", "rm -f -v id-app.popcan.tunnel.role=helper\n", "rm -f -v id-app.popcan.tunnel\n",
		"rm -f -v id-app.popcan.role=sidecar\n", "rm -f -v id-app.popcan.device\n",
		"rm -f -v id-app.popcan.backup.role=helper\n", "rm -f -v id-app.popcan.backup\n",
	} {
		at := strings.Index(calls, want)
		if at <= order {
			t.Errorf("%q is missing or too early:\n%s", want, calls)
		}
		order = at
	}
	for _, kept := range []string{"volume", "image rm", "network"} {
		if strings.Contains(calls, kept) {
			t.Errorf("%s without --purge:\n%s", kept, calls)
		}
	}
	for _, f := range []string{m.conf, filepath.Join(m.data, "popcan.db"), filepath.Join(m.root, "usr/local/sbin/popcan-server")} {
		read(t, f)
	}
	if !strings.Contains(out, "stay in your Cloudflare account") || !strings.Contains(out, "popcan-uninstall --purge") {
		t.Error(out)
	}
	if _, out, _ = m.uninstall(t, "", "EMPTY=1"); strings.Contains(out, "Cloudflare") {
		t.Errorf("no tunnel, yet: %s", out)
	}
}

func TestPurgeTakesEverything(t *testing.T) {
	t.Parallel()
	m := aMachine(t)
	calls, out, err := m.uninstall(t, "--purge")
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{
		"volume rm vol-app.popcan.device\n", "volume rm vol-app.popcan.agent\n", "volume rm vol-app.popcan.backup\n", "network rm popcan-agents\n",
		"image rm helper.example/image@sha256:1\n", "image rm ghcr.io/popcan-app/popcan:main\n", "image rm localhost/popcan/pinned:0123\n", "image rm b2\n", "image rm d4\n",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "alpine") || strings.Contains(calls, "image rm c3") {
		t.Errorf("an image that is not Popcan's went:\n%s", calls)
	}
	var left []string
	err = filepath.WalkDir(m.root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(m.root, p)
			left = append(left, rel)
		}
		return err
	})
	if want := []string{"etc/conf.d/podman", "etc/conf.d/syslog"}; err != nil || !slices.Equal(left, want) {
		t.Errorf("left %v, want %v (%v)", left, want, err)
	}
	if _, err := os.Stat(m.data); err == nil {
		t.Error("the data stays")
	}
	if _, out, err := m.uninstall(t, "--purge"); err == nil || !strings.Contains(out, "no Popcan on this machine") {
		t.Errorf("a second run: %v %s", err, out)
	}
}

func TestPurgeGivesTheMemoryBack(t *testing.T) {
	t.Parallel()
	m := aMachine(t)
	reset := filepath.Join(m.root, "sys/block/zram0/reset")
	write(t, reset, "", 0o644)
	if _, out, err := m.uninstall(t, "--purge"); err != nil || read(t, reset) != "1\n" {
		t.Fatalf("%v %s: %q", err, out, read(t, reset))
	}
}

func TestPurgeLeavesAFolderThatIsNotPopcans(t *testing.T) {
	t.Parallel()
	m := aMachine(t)
	db := filepath.Join(m.data, "popcan.db")
	if err := os.Rename(db, filepath.Join(m.data, "letters.txt")); err != nil {
		t.Fatal(err)
	}
	if _, out, err := m.uninstall(t, "--purge"); err != nil || !strings.Contains(out, "holds no popcan.db") {
		t.Fatal(err, out)
	}
	read(t, filepath.Join(m.data, "letters.txt"))
}

func TestPurgeSaysWhatStays(t *testing.T) {
	t.Parallel()
	for _, disk := range []string{"", "closed", "in use"} {
		m := aMachine(t)
		top := filepath.Join(m.root, "var/lib/popcan-disks")
		film := filepath.Join(top, diskA, "apps/data/film")
		env := []string{"STAYS=" + disk}
		if disk != "" {
			write(t, filepath.Join(m.root, "var/lib/popcan-disk-list", diskA), "format 1\n", 0o600)
			write(t, film, "x", 0o600)
			write(t, filepath.Join(m.root, "proc/self/mountinfo"), "50 40 0:50 / "+filepath.Join(top, diskA)+" rw - btrfs /dev/sdb1 rw\n", 0o644)
		}
		_, out, err := m.uninstall(t, "--purge", env...)
		if err != nil || !strings.Contains(out, "popcan-main") || strings.Contains(out, "keep their files") != (disk != "") || strings.Contains(out, "turn the machine off") != (disk == "in use") {
			t.Fatal(err, out)
		}
		if disk != "" && read(t, film) != "x" {
			t.Error("a file of a disk is gone")
		}
		if _, err := os.Stat(filepath.Join(m.root, "var/lib/popcan-disk-list")); err == nil {
			t.Error("the list stays")
		}
	}
}

func TestPurgeEndsWhatWasMadeForPodmanAndNamesTheRest(t *testing.T) {
	t.Parallel()
	for _, own := range []bool{false, true} {
		m := aMachine(t)
		group, note, env := "docker:x:104:\n", "", []string{}
		if own {
			group, note, env = "docker:x:104:ann\n", "mine\n", []string{"OWN=1"}
		}
		file := filepath.Join(m.root, "etc/containers/nodocker")
		write(t, filepath.Join(m.root, "etc/group"), group, 0o644)
		write(t, file, note, 0o644)
		calls, out, err := m.uninstall(t, "--purge", env...)
		if err != nil {
			t.Fatal(err, out)
		}
		for _, gone := range []string{"nft delete table inet netavark\n", "delgroup docker\n"} {
			if strings.Contains(calls, gone) == own {
				t.Errorf("own %v: %q in\n%s", own, gone, calls)
			}
		}
		if _, err := os.Stat(file); (err == nil) != own {
			t.Errorf("own %v: the file: %v", own, err)
		}
		for _, want := range []string{"Podman stays too", "rc-update del podman", "rc_cgroup_mode", "backups in other places"} {
			if !strings.Contains(out, want) {
				t.Errorf("%q is not said:\n%s", want, out)
			}
		}
	}
}

// conmon 2.2 writes a warning to the system log for every full pipe, and all that a program behind the fence downloads
// goes through one.
func TestTheEnginesLeaveWarningsOutOfTheSystemLog(t *testing.T) {
	t.Parallel()
	for _, f := range []string{"root/etc/conf.d/podman", sbin + "popcan-apps"} {
		if !strings.Contains(read(t, f), "--log-level error") {
			t.Error(f)
		}
	}
}

func TestUninstallRefusesAnotherWord(t *testing.T) {
	t.Parallel()
	if calls, out, err := aMachine(t).uninstall(t, "purge"); err == nil || calls != "" {
		t.Fatal(out, calls)
	}
}

func TestUninstallKnowsEveryKindOfContainer(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../internal/devices/docker/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	names := map[string]string{}
	var used []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src := read(t, f)
		for _, m := range regexp.MustCompile(`(?m)^\s*(label\w+)\s*= "(app\.popcan\.[\w.]+)"`).FindAllStringSubmatch(src, -1) {
			names[m[1]] = m[2]
		}
		for _, m := range regexp.MustCompile(`map\[string\]string\{(label\w+):`).FindAllStringSubmatch(src, -1) {
			used = append(used, m[1])
		}
	}
	body, off := read(t, sbin+"popcan-uninstall"), strings.Fields(read(t, sbin+"popcan-off"))
	slices.Sort(used)
	for _, l := range slices.Compact(used) {
		if l != "labelRole" && (names[l] == "" || !strings.Contains(body, "remove "+names[l]+"\n")) {
			t.Errorf("uninstall leaves containers with %s %q", l, names[l])
		}
		if l != "labelRole" && !slices.Contains(off, names[l]) && !slices.Contains(off, names[l]+";") {
			t.Errorf("popcan-off leaves containers with %s %q on", l, names[l])
		}
	}
}
