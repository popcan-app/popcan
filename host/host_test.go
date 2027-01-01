package host

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, path, content string, mode fs.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// A program that another test starts meanwhile would hold the file open, and Linux runs no file that is being written.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func programs(t *testing.T, stubs map[string]string) []string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range stubs {
		write(t, filepath.Join(dir, name), "#!/bin/sh\n"+body+"\n", 0o755)
	}
	return append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func setup(t *testing.T, call string, args ...string) (string, error) {
	t.Helper()
	lib, ok := strings.CutSuffix(read(t, "setup.sh"), "\nmain \"$@\"\n")
	if !ok {
		t.Fatal("setup.sh does not end with its call of main")
	}
	p := filepath.Join(t.TempDir(), "setup.sh")
	write(t, p, lib+"\n"+call+" \"$@\"\n", 0o644)
	const engine = "root/usr/local/lib/popcan/engine"
	write(t, filepath.Join(filepath.Dir(p), engine), read(t, engine), 0o644)
	cmd := exec.Command("sh", append([]string{p}, args...)...)
	cmd.Env = programs(t, map[string]string{
		"grub-mkconfig": "", "update-extlinux": "", "apk": apk,
		"rc-service": `[ "$1" != -q ] || shift; [ "$2" != status ] || { [ -n "${RUNS:-}" ]; exit; }; echo "$*" >>"${CALLS:-/dev/null}"`,
	})
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestSetupNamesTheKindOfMachine(t *testing.T) {
	t.Parallel()
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ product, chassis, want string }{
		{"NUC10i5FNH", "35", "pc"},
		{"20XW", "10", "pc"},
		{"PowerEdge R640", "23", "server"},
		{"Standard PC (Q35 + ICH9, 2009)", "1", "server"},
		{"VirtualBox", "1", "pc"},
		{"Virtual Machine", "3", ""},
		{"", "2", ""},
		{"", "", ""},
	} {
		dir := t.TempDir()
		for _, d := range []string{"etc/conf.d", "sys/class/dmi/id"} {
			if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if tt.chassis != "" {
			write(t, filepath.Join(dir, "sys/class/dmi/id/product_name"), tt.product+"\n", 0o644)
			write(t, filepath.Join(dir, "sys/class/dmi/id/chassis_type"), tt.chassis+"\n", 0o644)
		}
		conf := filepath.Join(dir, "etc/conf.d/popcan")
		for range 2 {
			if out, err := setup(t, "here='"+here+"' install_files", dir); err != nil || !strings.Contains(read(t, conf), "\nMACHINE="+tt.want+"\n") {
				t.Fatalf("%+v: %v %s\n%s", tt, err, out, read(t, conf))
			}
		}
	}
	if !strings.Contains(read(t, "cloud-init.yaml"), "s/^MACHINE=.*/MACHINE=server/") {
		t.Error("cloud-init does not say that the machine is a server")
	}
}

func TestEveryScriptParses(t *testing.T) {
	t.Parallel()
	scripts := []string{"setup.sh", "first.start"}
	err := filepath.WalkDir("root", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		script := strings.HasPrefix(read(t, p), "#!")
		if script != (st.Mode()&0o111 != 0) {
			t.Errorf("%s has mode %v", p, st.Mode())
		}
		if script {
			scripts = append(scripts, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range scripts {
		if out, err := exec.Command("sh", "-n", p).CombinedOutput(); err != nil {
			t.Errorf("%s: %s", p, out)
		}
	}
}

func TestOnlyAlpine325(t *testing.T) {
	t.Parallel()
	for release, want := range map[string]bool{
		"ID=alpine\nVERSION_ID=3.25.1\n":    true,
		"ID=alpine\nVERSION_ID=3.24.4\n":    false,
		"ID=alpine\nVERSION_ID=3.250.0\n":   false,
		"ID=debian\nVERSION_ID=\"13\"\n":    false,
		"ID=ubuntu\nVERSION_ID=\"24.04\"\n": false,
	} {
		p := filepath.Join(t.TempDir(), "os-release")
		write(t, p, release, 0o644)
		if out, err := setup(t, "check_system", p); (err == nil) != want {
			t.Errorf("%q: %v %s", release, err, out)
		}
	}
}

func TestOnlyAFreshMachine(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		files []string
		want  bool
	}{
		"fresh":             {nil, true},
		"set up before":     {[]string{"etc/conf.d/popcan", "usr/local/sbin/popcan-memory", "var/lib/popcan/popcan.db"}, true},
		"Docker":            {[]string{"etc/init.d/docker"}, false},
		"another installer": {[]string{"usr/local/sbin/popcan-memory"}, false},
		"data of a server":  {[]string{"var/lib/popcan/popcan.db"}, false},
	} {
		dir := t.TempDir()
		for _, f := range c.files {
			write(t, filepath.Join(dir, f), "", 0o644)
		}
		if out, err := setup(t, "check_fresh", dir); (err == nil) != c.want {
			t.Errorf("%s: %v %s", name, err, out)
		}
	}
}

func TestBootOptions(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ file, before, after string }{
		"limine": {
			"boot/limine/limine.conf",
			"timeout: 10\n/Alpine\n    path: boot():/vmlinuz-virt\n    cmdline: root=LABEL=/ quiet\n    module_path: boot():/initramfs-virt\n",
			"timeout: 1\n/Alpine\n    path: boot():/vmlinuz-lts\n    cmdline: root=LABEL=/ quiet psi=1\n    module_path: boot():/initramfs-lts\n",
		},
		"limine without a timeout": {"boot/limine/limine.conf", "/Alpine\n  cmdline: quiet\n", "timeout: 1\n/Alpine\n  cmdline: quiet psi=1\n"},
		"grub": {
			"etc/default/grub",
			"GRUB_TIMEOUT=5\nGRUB_CMDLINE_LINUX_DEFAULT=\"quiet\"\n",
			"GRUB_TIMEOUT=1\nGRUB_CMDLINE_LINUX_DEFAULT=\"psi=1 quiet\"\n",
		},
		"extlinux": {
			"etc/update-extlinux.conf",
			"default_kernel_opts=\"quiet\"\ndefault=virt\ntimeout=3\n",
			"default_kernel_opts=\"psi=1 quiet\"\ndefault=lts\ntimeout=1\n",
		},
	} {
		dir := t.TempDir()
		p := filepath.Join(dir, c.file)
		write(t, p, c.before, 0o644)
		for range 2 {
			if out, err := setup(t, "boot_options", dir); err != nil {
				t.Fatalf("%s: %v %s", name, err, out)
			}
			if got := read(t, p); got != c.after {
				t.Errorf("%s: %q", name, got)
			}
		}
	}
}

const apk = `case "$1 $2" in
"info -v") cat "$APK_ROOT/installed" ;;
"info -e")
	case "$3" in
	linux-virt) [ -e "$APK_ROOT/boot/vmlinuz-virt" ] ;;
	*) grep -q " $3" "$APK_ROOT/added" ;;
	esac
	;;
"add "*)
	read -r state <"$APK_ROOT/mirror"
	[ "$state" != down ] || exit 1
	case " $* " in *" -u linux-lts podman "*) ;; *) exit 2 ;; esac
	[ ! -e "$APK_ROOT/boot/dtbs-lts" ] || echo full >"$APK_ROOT/boot-full"
	echo "$*" >"$APK_ROOT/added"
	mkdir -p "$APK_ROOT/boot/dtbs-lts"
	[ "$state" = full ] || echo k | tee "$APK_ROOT/boot/vmlinuz-lts" >"$APK_ROOT/boot/initramfs-lts"
	;;
esac`

func TestThePackages(t *testing.T) {
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for mirror, want := range map[string]bool{"up": true, "down": false, "full": false} {
		dir := t.TempDir()
		t.Setenv("APK_ROOT", dir)
		write(t, filepath.Join(dir, "mirror"), mirror+"\n", 0o644)
		write(t, filepath.Join(dir, "boot/vmlinuz-virt"), "k", 0o644)
		repositories := filepath.Join(dir, "etc/apk/repositories")
		write(t, repositories, "https://m/v3.25/main\n#https://m/v3.25/community\n#https://m/edge/community\n", 0o644)
		write(t, filepath.Join(dir, "etc/mkinitfs/mkinitfs.conf"), "features=\"ata kms ext4\"\n", 0o644)
		out, err := setup(t, "here='"+here+"' install_packages", dir)
		if (err == nil) != want {
			t.Errorf("%s: %v %s", mirror, err, out)
		}
		if got := read(t, repositories); got != "https://m/v3.25/main\nhttps://m/v3.25/community\n#https://m/edge/community\n" {
			t.Errorf("repositories: %q", got)
		}
		if !want && !strings.Contains(out, "run setup.sh again") {
			t.Errorf("%s: says %q", mirror, out)
		}
	}
}

func TestOnlyAVirtualMachineGoesWithoutFilesOfHardware(t *testing.T) {
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for kernel, without := range map[string]bool{"virt": true, "lts": false} {
		dir := t.TempDir()
		t.Setenv("APK_ROOT", dir)
		write(t, filepath.Join(dir, "mirror"), "up\n", 0o644)
		write(t, filepath.Join(dir, "boot/vmlinuz-"+kernel), "k", 0o644)
		write(t, filepath.Join(dir, "etc/apk/repositories"), "https://m/v3.25/main\n", 0o644)
		write(t, filepath.Join(dir, "etc/mkinitfs/mkinitfs.conf"), "features=\"ata kms ext4\"\n", 0o644)
		for run := range 2 {
			if out, err := setup(t, "here='"+here+"' install_packages", dir); err != nil {
				t.Fatalf("%s: %v %s", kernel, err, out)
			}
			if got := strings.Contains(read(t, filepath.Join(dir, "added")), " linux-firmware-none"); got != without {
				t.Errorf("%s, run %d: linux-firmware-none %v", kernel, run, got)
			}
			trees := filepath.Join(dir, "boot/dtbs-lts")
			if _, err := os.Stat(trees); (err != nil) != without {
				t.Errorf("%s, run %d: device trees: %v", kernel, run, err)
			}
			if err := os.MkdirAll(trees, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "boot-full")); (err != nil) != without {
			t.Errorf("%s: the old device trees during an update: %v", kernel, err)
		}
	}
}

func TestTheKernelIsReady(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		devices  string
		pressure bool
		want     bool
	}{
		"C":            {"511 binder\n", true, true},
		"Rust":         {"498 rust_binder\n", true, true},
		"no PSI":       {"511 binder\n", false, false},
		"no binder":    {" 10 misc\n", true, false},
		"another name": {"511 anbox-binder\n", true, false},
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "devices"), "Character devices:\n"+c.devices, 0o644)
		if c.pressure {
			write(t, filepath.Join(dir, "pressure/memory"), "", 0o644)
		}
		if _, err := setup(t, "kernel_ready", dir); (err == nil) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
}

const podman = `echo "$*" >>"$CALLS"
case "$1 $2" in
"container exists")
	case "$3" in
	popcan) [ "${HERE:-}" = 1 ] || grep -qx 'rename popcan-before popcan' "$CALLS" ;;
	popcan-before) [ "${ASIDE:-}" = 1 ] ;;
	*) false ;;
	esac
	;;
"container inspect") echo "${RUNS:-false}" ;;
"stop -t") [ "${NEVER:-}" != 1 ] ;;
"start popcan")
	if [ -n "${TAKEN:-}" ] && [ -e "$CALLS.range" ]; then
		echo "Error: unable to start container \"0123\": cannot bind tcp port 0.0.0.0:$TAKEN: address already in use" >&2
		exit 126
	fi
	[ "${BROKEN:-}" != 1 ] || grep -qx 'rename popcan-before popcan' "$CALLS"
	;;
"logs popcan") printf 'time=x level=INFO msg=listening addr=:8080\n%s\n' "$LINK" ;;
"pull -q") [ "${OFFLINE:-}" != 1 ] ;;
"image exists") [ "${KEPT:-}" = 1 ] ;;
"run --rm") [ "${NOJOIN:-}" != 1 ] ;;
"create "*)
	case "$*" in *"-p :"*) exit 125 ;; esac
	case "$*" in *:8100-8163:*) echo 1 >"$CALLS.range" ;; *) rm -f "$CALLS.range" ;; esac
	[ "${REFUSED:-}" != 1 ]
	;;
esac`

func server(t *testing.T, conf string, env ...string) (calls, out string, err error) {
	t.Helper()
	dir := t.TempDir()
	settings := read(t, "popcan.conf") + "DATA=" + filepath.Join(dir, "data") + "\n" + conf
	write(t, filepath.Join(dir, "conf"), settings, 0o644)
	log := filepath.Join(dir, "calls")
	cmd := exec.Command("sh", "-c", `umask 077; exec sh root/usr/local/sbin/popcan-server "$1"`, "sh", filepath.Join(dir, "conf"))
	cmd.Env = append(programs(t, map[string]string{
		"podman": podman,
		"getent": "echo docker:x:101:",
		"chown":  "",
		"ip":     "[ \"$1 $2\" != '-o addr' ] || echo '2: eth0    inet 192.0.2.7/24 scope global eth0'",
	}), append([]string{"CALLS=" + log, "KEPT=1", "LINK=http://127.0.0.1:8080/setup#abc_-1"}, env...)...)
	b, err := cmd.CombinedOutput()
	calls = ""
	if c, err := os.ReadFile(log); err == nil {
		calls = string(c)
	}
	return calls, string(b), err
}

func TestTheServerIsLockedDownAndPublished(t *testing.T) {
	t.Parallel()
	calls, out, err := server(t, "", "KEPT=")
	if err != nil {
		t.Fatal(out)
	}
	for _, want := range []string{
		"pull -q ghcr.io/popcan-app/popcan:main\n",
		"--cap-drop ALL --security-opt no-new-privileges --read-only",
		"-p 0.0.0.0:8080:8080", "-p 0.0.0.0:8081:8081", "-p 0.0.0.0:8100-8163:8100-8163", "-p 0.0.0.0:20000:20000/udp",
		"--group-add 101", "-v /run/podman:/run/podman", "/data-places:/var/lib/popcan-places ",
		"--log-opt max-size=512k",
		"rename popcan-new popcan\nstart popcan\n",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in\n%s", want, calls)
		}
	}
	if strings.Contains(calls, ":8082") {
		t.Errorf("a port for server apps, which nobody asked for: %s", calls)
	}
	if strings.Count(calls, "pull -q") != 1 || strings.Contains(calls, "popcan-app/device") {
		t.Errorf("the phone's image is the server's to download: %s", calls)
	}
	if !strings.Contains(out, "http://192.0.2.7:8080/setup#abc_-1") {
		t.Errorf("no link: %s", out)
	}
	if strings.Contains(out, "ssh -L") {
		t.Errorf("a panel open to the network needs no tunnel: %s", out)
	}
	if !regexp.MustCompile(`-v \S+/conf:/etc/conf\.d/popcan:ro `).MatchString(calls) {
		t.Errorf("the server cannot tell on which system it runs: %s", calls)
	}
	if strings.Contains(calls, "rm -f") || strings.Contains(calls, ":443") {
		t.Error(calls)
	}
	if !regexp.MustCompile(`-v \S+/conf\.addresses:/etc/conf\.d/popcan\.addresses:ro `).MatchString(calls) {
		t.Errorf("the server cannot keep apps from the machine's own addresses: %s", calls)
	}
	mounted := regexp.MustCompile(`-v (\S+/conf\.address):/etc/conf\.d/popcan\.address:ro `).FindStringSubmatch(calls)
	if mounted == nil {
		t.Fatalf("the server does not know its address: %s", calls)
	}
	if got := read(t, mounted[1]); got != "192.0.2.7:8080\n" {
		t.Errorf("address %q", got)
	}
	if st, err := os.Stat(strings.TrimSuffix(mounted[1], "conf.address") + "data-places"); err != nil || st.Mode().Perm() != 0o755 {
		t.Errorf("the server cannot enter the folder of the disks: %v %v", st, err)
	}
}

func appPorts(t *testing.T, calls string) config.AppPorts {
	t.Helper()
	file := regexp.MustCompile(`-v (\S+/conf\.app-ports):` + regexp.QuoteMeta(config.AppPortsFile) + ":ro ").FindStringSubmatch(calls)
	if file == nil {
		t.Fatalf("the server does not know its ports for apps: %s", calls)
	}
	return config.ReadAppPorts(file[1])
}

func TestThePortsOfServerAppsNeverKeepTheServerOff(t *testing.T) {
	t.Parallel()
	published := fmt.Sprintf(":%d-%d:%[1]d-%[2]d ", config.FirstAppPort, config.LastAppPort)
	calls, out, err := server(t, "LISTEN=192.0.2.7:8080\n")
	if err != nil || appPorts(t, calls) != (config.AppPorts{Open: true}) || !strings.Contains(calls, "-p 192.0.2.7"+published) {
		t.Errorf("open: %v %s\n%s", err, out, calls)
	}
	for _, conf := range []string{"APP_PORTS=\n", "APP_PORTS=9000-9063\n"} {
		calls, out, err := server(t, conf, "TAKEN=8101")
		if err != nil || appPorts(t, calls) != (config.AppPorts{}) || strings.Contains(calls, "8100-") || strings.Contains(calls, "9000-") {
			t.Errorf("%q: %v %s\n%s", conf, err, out, calls)
		}
	}
	for _, conf := range []string{"LISTEN=:8110\n", "PAGES_PORT=8110\n", "APPS_PORT=8110\n", "GIT_PORT=8110\n"} {
		calls, out, err := server(t, conf)
		if err != nil || appPorts(t, calls) != (config.AppPorts{Taken: 8110}) || strings.Contains(calls, "8100-") || !strings.Contains(out, "uses port 8110") {
			t.Errorf("%q: %v %s\n%s", conf, err, out, calls)
		}
	}
	calls, out, err = server(t, "", "HERE=1", "TAKEN=8101")
	if err != nil || appPorts(t, calls) != (config.AppPorts{Taken: 8101}) || !strings.Contains(out, "port 8101 is in use") || !strings.Contains(out, "/setup#abc_-1") {
		t.Errorf("taken: %v %s\n%s", err, out, calls)
	}
	if !strings.HasSuffix(strings.Split(calls, "logs popcan")[0], "rm -f popcan\nrename popcan-new popcan\nstart popcan\nrm -f popcan-before\n") {
		t.Errorf("the server did not start without them:\n%s", calls)
	}
	calls, _, err = server(t, "", "HERE=1", "TAKEN=8101", "BROKEN=1")
	if err == nil || !strings.HasSuffix(calls, "rename popcan-before popcan\nstart popcan\n") || appPorts(t, calls) != (config.AppPorts{}) {
		t.Errorf("the one before does not run again with what it had: %v\n%s", err, calls)
	}
}

func TestATakenPortAtBootDoesNotKeepTheServerOff(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		ports, state string
		want         bool
	}{
		{"open", "false unless-stopped", true},
		{"open", "true unless-stopped", false},
		{"open", "false no", false},
		{"open", "", false},
		{"taken 8101", "false unless-stopped", false},
	} {
		root := t.TempDir()
		write(t, filepath.Join(root, "etc/conf.d/popcan.app-ports"), c.ports+"\n", 0o644)
		write(t, filepath.Join(root, "usr/local/sbin/popcan-server"), "#!/bin/sh\necho started\n", 0o755)
		log := filepath.Join(root, "var/log/popcan-setup.log")
		write(t, log, "", 0o600)
		cmd := exec.Command("sh", "root/etc/local.d/popcan-ports.start", root)
		cmd.Env = programs(t, map[string]string{"podman": `[ "$2" != exists ] || exit 1; echo '` + c.state + "'"})
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
		if got := read(t, log) == "started\n"; got != c.want {
			t.Errorf("%+v: started %v", c, got)
		}
	}
}

func TestAVirtualMachineOnAMacNamesItLocalhost(t *testing.T) {
	t.Parallel()
	lima := read(t, "lima.yaml")
	before, after, ok := strings.Cut(lima, "      sed -i 's/^ADDRESS=.*/ADDRESS=localhost/; s/^APPS_PORT=.*/APPS_PORT=8082/; s/^MACHINE=.*/MACHINE=mac/' /root/popcan-main/host/popcan.conf\n")
	if !ok || !strings.Contains(before, "tar -xzf") || !strings.HasPrefix(after, "      sh /root/popcan-main/host/setup.sh\n") {
		t.Fatalf("lima.yaml does not name the Mac before setup.sh:\n%s", lima)
	}
	if !strings.Contains(after, "&& [ ! -e /etc/local.d/popcan-first.start ]\n") || !strings.Contains(read(t, "first.start"), "rm -f /etc/local.d/popcan-first.start\n") {
		t.Error("lima.yaml calls it ready before the link is written")
	}
	calls, out, err := server(t, "ADDRESS=localhost\nAPPS_PORT=8082\n")
	if err != nil || !strings.Contains(calls, "-p 0.0.0.0:8080:8080") || !strings.Contains(calls, "-p 0.0.0.0:8082:8082") {
		t.Fatalf("%v %s\n%s", err, out, calls)
	}
	if !strings.Contains(out, "http://localhost:8080/setup#abc_-1") || strings.Contains(out, "ssh -L") {
		t.Errorf("the link does not open on the Mac: %s", out)
	}
	mounted := regexp.MustCompile(`-v (\S+/conf\.address):`).FindStringSubmatch(calls)
	if mounted == nil || read(t, mounted[1]) != "localhost:8080\n" {
		t.Errorf("later links do not open on the Mac: %s", calls)
	}
}

func TestTheSettingsOfTheServer(t *testing.T) {
	t.Parallel()
	calls, out, err := server(t, "LISTEN=127.0.0.1:9000\nPAGES_PORT=9001\nAPPS_PORT=9002\nCALL_PORT=\nGIT_PORT=2222\nAPP_LINK=off\nIMAGE=localhost/popcan:rc\n", "HERE=1", "LINK=")
	if err != nil {
		t.Fatal(out)
	}
	for _, want := range []string{"-p 127.0.0.1:9000:8080", "-p 127.0.0.1:9001:8081", "-p 127.0.0.1:9002:8082", "-p 0.0.0.0:2222:2222", "-e POPCAN_APP_LINK=off ", "localhost/popcan:rc\n", "stop -t 30 popcan\nrename popcan popcan-before\nrename popcan-new popcan\nstart popcan\nrm -f popcan-before\n"} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "/udp") || strings.Contains(calls, "pull") {
		t.Error(calls)
	}
	if !strings.Contains(out, "sign in") {
		t.Error(out)
	}
}

func TestTheOldServerStaysUntilTheNewOneIsMade(t *testing.T) {
	t.Parallel()
	for name, env := range map[string][]string{"no image": {"OFFLINE=1", "KEPT="}, "a bad setting": {"REFUSED=1"}} {
		calls, out, err := server(t, "", append(env, "HERE=1")...)
		if err == nil || strings.Contains(calls, "rm -f") || strings.Contains(calls, "stop ") {
			t.Errorf("%s: %v %s\n%s", name, err, out, calls)
		}
	}
	if _, out, err := server(t, "", "OFFLINE=1"); err != nil {
		t.Errorf("a machine without a network cannot start the image it has: %s", out)
	}
}

func TestTheOldServerComesBackWhenTheNewOneDoesNotStart(t *testing.T) {
	t.Parallel()
	calls, out, err := server(t, "", "HERE=1", "BROKEN=1")
	if err == nil || !strings.Contains(out, "the one before it runs again") || !strings.HasSuffix(calls, "start popcan\nrm -f popcan\nrename popcan-before popcan\nstart popcan\n") {
		t.Errorf("%v %s\n%s", err, out, calls)
	}
	if _, out, err = server(t, "", "BROKEN=1"); err == nil || !strings.Contains(out, "the server did not start") {
		t.Errorf("the first server: %v %s", err, out)
	}
	calls, out, err = server(t, "", "ASIDE=1")
	if err != nil || !strings.Contains(calls, "rename popcan-before popcan\n") || !strings.Contains(calls, "rm -f popcan-before\n") {
		t.Errorf("after a run that was cut off: %v %s\n%s", err, out, calls)
	}
	calls, out, err = server(t, "", "HERE=1", "ASIDE=1")
	if err != nil || !strings.Contains(calls, "rm -f popcan\nrename popcan-before popcan\n") {
		t.Errorf("cut off before the new one started: %v %s\n%s", err, out, calls)
	}
	calls, out, err = server(t, "", "HERE=1", "ASIDE=1", "RUNS=true")
	if err != nil || strings.Contains(calls, "rename popcan-before popcan\n") {
		t.Errorf("cut off after the new one started: %v %s\n%s", err, out, calls)
	}
	if calls, out, err = server(t, "", "HERE=1", "NEVER=1"); err != nil {
		t.Errorf("a server that never started: %v %s\n%s", err, out, calls)
	}
}

func TestAFolderOfSomebodyElseIsNoDataDirectory(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	write(t, filepath.Join(home, "letters.txt"), "x", 0o644)
	calls, out, err := server(t, "DATA="+home+"\n", "HERE=1")
	if err == nil || calls != "" || !strings.Contains(out, "letters.txt") {
		t.Errorf("%v %s\n%s", err, out, calls)
	}
	write(t, filepath.Join(home, "popcan.db"), "x", 0o644)
	if _, out, err := server(t, "DATA="+home+"\n"); err != nil {
		t.Errorf("a copy made as root: %s", out)
	}
}

func TestAnUpdateOfTheSystemKeepsTheSettings(t *testing.T) {
	t.Parallel()
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	conf := filepath.Join(dir, "etc/conf.d/popcan")
	if out, err := setup(t, "here='"+here+"' install_files", dir); err != nil || read(t, conf) != read(t, "popcan.conf") {
		t.Fatalf("a new machine: %v %s", err, out)
	}
	const owners = "LISTEN=127.0.0.1:8080\nAPP_LINK=off\n"
	write(t, conf, owners, 0o644)
	daily, other := filepath.Join(dir, "etc/periodic/daily/popcan-clean"), filepath.Join(dir, "etc/periodic/daily/logrotate")
	write(t, daily, "#!/bin/sh\n", 0o755)
	write(t, other, "#!/bin/sh\n", 0o755)
	if out, err := setup(t, "here='"+here+"' install_files", dir); err != nil || read(t, conf) != owners {
		t.Errorf("an update: %v %s %s", err, out, read(t, conf))
	}
	read(t, filepath.Join(dir, "usr/local/sbin/popcan-uninstall"))
	read(t, filepath.Join(dir, "etc/periodic/hourly/popcan-clean"))
	read(t, other)
	if _, err := os.Stat(daily); !errors.Is(err, os.ErrNotExist) {
		t.Error("the server is cleaned twice", err)
	}
}

func TestMemory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "swaps"), "Filename Type Size Used Priority\n", 0o644)
	write(t, filepath.Join(dir, "meminfo"), "MemTotal:        2000 kB\n", 0o644)
	write(t, filepath.Join(dir, "block/zram0/disksize"), "0\n", 0o644)
	write(t, filepath.Join(dir, "module/zswap/parameters/enabled"), "Y\n", 0o644)
	memory := func() string {
		log := filepath.Join(t.TempDir(), "calls")
		write(t, log, "", 0o644)
		stub := `echo "$(basename "$0") $*" >>"$CALLS"`
		cmd := exec.Command("sh", "root/usr/local/sbin/popcan-memory", dir, dir)
		cmd.Env = append(programs(t, map[string]string{"modprobe": stub, "mkswap": stub, "swapon": stub, "sysctl": stub}), "CALLS="+log)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		return read(t, log)
	}
	if calls := memory(); !strings.Contains(calls, "swapon -p 100 /dev/zram0\nsysctl -qw vm.page-cluster=0 vm.swappiness=180\n") {
		t.Error(calls)
	}
	if got := read(t, filepath.Join(dir, "block/zram0/disksize")); got != "3072000\n" {
		t.Errorf("zram of %s", got)
	}
	if got := read(t, filepath.Join(dir, "module/zswap/parameters/enabled")); got != "N\n" {
		t.Errorf("zswap %s", got)
	}
	write(t, filepath.Join(dir, "swaps"), "/dev/zram0 partition 3000 0 100\n", 0o644)
	if calls := memory(); calls != "" {
		t.Errorf("made zram twice: %s", calls)
	}
}

func TestTheMachineFiles(t *testing.T) {
	t.Parallel()
	cloud, lima, conf := read(t, "cloud-init.yaml"), read(t, "lima.yaml"), read(t, "popcan.conf")
	if !strings.HasPrefix(cloud, "#cloud-config\n") || !strings.Contains(cloud, "\nruncmd:\n") {
		t.Error("cloud-init reads no file without its first line")
	}
	for _, y := range []string{cloud, lima} {
		if !strings.Contains(y, "/host/setup.sh\n") {
			t.Errorf("does not run setup.sh:\n%s", y)
		}
	}
	for _, want := range []string{
		"\nmounts: []\n", "/v3.25/", "aarch64-cloudinit-r0.qcow2", "sha512:",
		"{ guestPort: 8080, hostPort: 8080 }", "{ guestPort: 8081, hostPort: 8081 }", "{ guestPort: 8082, hostPort: 8082 }", "{ guestPortRange: [8100, 8163], hostPortRange: [8100, 8163] }", "{ guestPort: 20000, hostPort: 20000, proto: udp }",
	} {
		if !strings.Contains(lima, want) {
			t.Errorf("lima.yaml has no %q", want)
		}
	}
	for _, want := range []string{"LISTEN=:8080\n", "PAGES_PORT=8081\n", "APPS_PORT=\n", "APP_PORTS=8100-8163\n", "CALL_PORT=20000\n"} {
		if !strings.Contains(conf, want) {
			t.Errorf("popcan.conf has no %q", want)
		}
	}
}

func TestTheVirtualMachineOnAMacIsApartFromTheMac(t *testing.T) {
	t.Parallel()
	lima := read(t, "lima.yaml")
	for _, want := range []string{"minimumLimaVersion: 2.3.0\n", "\nvmType: vz\n", "\nnetworkOpts:\n  hostLoopback: false\n", "\nmounts: []\n"} {
		if !strings.Contains(lima, want) {
			t.Errorf("lima.yaml has no %q", want)
		}
	}
	for _, never := range []string{"guestSocket", "podman.sock", "hostLoopback: true"} {
		if strings.Contains(lima, never) {
			t.Errorf("lima.yaml has %q", never)
		}
	}
}

func TestACloudMachineIsOpenToItselfOnly(t *testing.T) {
	t.Parallel()
	cloud := read(t, "cloud-init.yaml")
	const change = "sed -i 's/^LISTEN=.*/LISTEN=127.0.0.1:8080/; s/^MACHINE=.*/MACHINE=server/' "
	before, after, ok := strings.Cut(cloud, "    "+change+"/root/popcan-main/host/popcan.conf\n")
	if !ok || !strings.Contains(before, "tar -xzf") || !strings.Contains(after, "/host/setup.sh\n") {
		t.Fatalf("cloud-init.yaml does not set the address before setup.sh:\n%s", cloud)
	}
	if !strings.Contains(before, "#   ssh -L 8080:127.0.0.1:8080 ") {
		t.Error("cloud-init.yaml does not say how to reach the panel")
	}
	calls, out, err := server(t, "LISTEN=127.0.0.1:8080\n")
	if err != nil || !strings.Contains(calls, "-p 127.0.0.1:8080:8080") || !strings.Contains(calls, "-p 127.0.0.1:8081:8081") {
		t.Fatalf("%v %s\n%s", err, out, calls)
	}
	if !strings.Contains(out, "http://127.0.0.1:8080/setup#abc_-1") || !strings.Contains(out, "ssh -L 8080:127.0.0.1:8080 -L 8081:127.0.0.1:8081 ") {
		t.Errorf("it does not say how to reach the panel: %s", out)
	}
	if ssh := read(t, "root/etc/ssh/sshd_config.d/popcan.conf"); !strings.Contains(ssh, "\nAllowTcpForwarding local\n") {
		t.Error("Alpine's sshd refuses the tunnel")
	}
}

func TestTheServersUserReadsWhatTheMachineWrites(t *testing.T) {
	t.Parallel()
	if !strings.Contains(read(t, "first.start"), "\numask 077\n") {
		t.Error("the setup link is in a log everybody reads")
	}
	for _, before := range []string{"", "0600"} {
		dir := t.TempDir()
		conf := filepath.Join(dir, "conf")
		write(t, conf, read(t, "popcan.conf")+"DATA="+filepath.Join(dir, "data")+"\n", 0o644)
		if before != "" {
			write(t, conf+".address", "192.0.2.9:8080\n", 0o600)
			write(t, conf+".addresses", "192.0.2.9\n", 0o600)
			write(t, conf+".app-ports", "closed\n", 0o600)
		}
		cmd := exec.Command("sh", "-c", `umask 077; exec sh root/usr/local/sbin/popcan-server "$1"`, "sh", conf)
		cmd.Env = append(programs(t, map[string]string{
			"podman": podman, "getent": "echo docker:x:101:", "chown": "",
			"ip": "case $1 in -o) echo '2: eth0    inet 192.0.2.7/24 scope global eth0' ;; *) echo 'default via 192.0.2.1 dev eth0' ;; esac",
		}), "CALLS="+filepath.Join(dir, "calls"), "LINK=")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
		for name, want := range map[string]fs.FileMode{"conf": 0o644, "conf.address": 0o644, "conf.addresses": 0o644, "conf.app-ports": 0o644, "data-places": 0o755, "data": 0o700} {
			st, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if st.Mode().Perm() != want {
				t.Errorf("before %q: %s has %v, not %v", before, name, st.Mode().Perm(), want)
			}
		}
		if got := read(t, conf+".address") + read(t, conf+".addresses"); got != "192.0.2.7:8080\n192.0.2.7\n" {
			t.Errorf("%q", got)
		}
	}
}

func TestTheServerKnowsTheMachinesOwnAddresses(t *testing.T) {
	t.Parallel()
	conf := filepath.Join(t.TempDir(), "conf")
	run := func(ip string) string {
		cmd := exec.Command("sh", "root/usr/local/sbin/popcan-addresses", conf)
		cmd.Env = programs(t, map[string]string{"ip": ip})
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
		return read(t, conf+".addresses")
	}
	if got := run("exit 1"); got != "" {
		t.Fatalf("no address, yet %q", got)
	}
	before, err := os.Stat(conf + ".addresses")
	if err != nil {
		t.Fatal(err)
	}
	both := "echo '2: eth0    inet 192.0.2.7/24 brd 192.0.2.255 scope global eth0'; echo '2: eth0    inet6 2001:db8::7/64 scope global '"
	if got := run(both); got != "192.0.2.7\n2001:db8::7\n" {
		t.Fatalf("%q", got)
	}
	if after, err := os.Stat(conf + ".addresses"); err != nil || !os.SameFile(before, after) {
		t.Fatal("the container still has the old file", err)
	}
	if got := run("exit 1"); got != "192.0.2.7\n2001:db8::7\n" {
		t.Fatalf("a failure forgot the addresses: %q", got)
	}
	for range 2 {
		if got := run("echo '2: eth0    inet 192.0.2.8/24 scope global eth0'"); len(got) != len("192.0.2.7\n2001:db8::7\n") || strings.TrimSpace(got) != "192.0.2.8" {
			t.Fatalf("a shorter list: %q", got)
		}
	}
	if got := run(both); got != "192.0.2.7\n2001:db8::7\n" {
		t.Fatalf("%q", got)
	}
}

func TestThePortOfTheMachinesIsTheOneOrNone(t *testing.T) {
	t.Parallel()
	calls, out, err := server(t, "MACHINES_PORT=20002\n")
	if err == nil || calls != "" || !strings.Contains(out, "MACHINES_PORT is 20001 or empty") {
		t.Errorf("another port was taken without a word: %v %q\n%s", err, out, calls)
	}
	if calls, out, err = server(t, "MACHINES_PORT=20001\n"); err != nil || !strings.Contains(calls, " -p 0.0.0.0:20001:20001/udp") {
		t.Errorf("%v %q\n%s", err, out, calls)
	}
}
