package doctor

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices/docker"
)

type fake struct {
	paths map[string]bool
	files map[string]string
	dial  map[string]error
	// bare is the socket of a Podman without its init program.
	bare string
}

func (f fake) LacksInit(p string) bool { return p == f.bare }

func (f fake) Dial(p string) error { return f.dial[p] }

func (f fake) Exists(p string) bool { return f.paths[p] }

func (f fake) ReadFile(p string) ([]byte, error) {
	if v, ok := f.files[p]; ok {
		return []byte(v), nil
	}
	return nil, os.ErrNotExist
}

func TestEvaluate(t *testing.T) {
	good := fake{
		paths: map[string]bool{"/sys/class/dma_heap/system": true, docker.DefaultSocket: true, "/sys/fs/cgroup/cgroup.controllers": true},
		files: map[string]string{"/proc/devices": "Character devices:\n511 binder\n", "/proc/modules": "nft_tproxy 1 0 - Live\n", "/proc/meminfo": "MemTotal: 8388608 kB\nMemAvailable: 8388608 kB\n"},
	}
	var buf bytes.Buffer
	if err := Run(context.Background(), good, &buf); err != nil {
		t.Fatalf("%v\n%s", err, buf.String())
	}
	if err := Run(context.Background(), fake{}, &buf); err == nil {
		t.Fatal("empty host passed")
	}
	for _, r := range Evaluate(fake{}) {
		if r.ID == "" || r.Status == "" {
			t.Fatalf("incomplete result %+v", r)
		}
	}
}

func TestEvaluateBuiltinBinder(t *testing.T) {
	p := fake{
		paths: map[string]bool{docker.DefaultSocket: true, "/sys/fs/cgroup/cgroup.controllers": true},
		files: map[string]string{
			"/proc/devices":     "Character devices:\n242 binder\n",
			"/proc/filesystems": "nodev\tbinder\n",
			"/proc/modules":     "nft_tproxy 1 0 - Live\n",
			"/proc/meminfo":     "MemTotal: 8388608 kB\nMemAvailable: 8388608 kB\n",
		},
	}
	var buf bytes.Buffer
	if err := Run(context.Background(), p, &buf); err != nil {
		t.Fatalf("%v\n%s", err, buf.String())
	}
}

func one(t *testing.T, p Probe, id string) Result {
	t.Helper()
	for _, r := range Evaluate(p) {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no check %s", id)
	return Result{}
}

func TestBinderIsWhatAPhoneCanStartWith(t *testing.T) {
	cases := map[string]struct {
		p    fake
		want Status
		says string
	}{
		"binderfs":                      {fake{files: map[string]string{"/proc/devices": "Character devices:\n234 binder\n"}}, OK, "available"},
		"a driver without binderfs":     {fake{files: map[string]string{"/proc/devices": "Character devices:\n 10 misc\n", "/proc/misc": "261 binder\n262 hwbinder\n263 vndbinder\n"}}, Fail, "host/setup.sh"},
		"a module without devices":      {fake{files: map[string]string{"/proc/modules": "binder_linux 200704 0 - Live 0x0\n"}, paths: map[string]bool{"/sys/module/binder_linux": true}}, Fail, "linux-lts"},
		"a file system without devices": {fake{files: map[string]string{"/proc/filesystems": "nodev\tbinder\n"}, paths: map[string]bool{"/dev/binderfs": true, "/dev/binder": true}}, Fail, "linux-lts"},
	}
	for name, c := range cases {
		if r := one(t, c.p, "binder"); r.Status != c.want || !strings.Contains(r.Detail, c.says) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestTheDMAHeapIsTheHosts(t *testing.T) {
	if r := one(t, fake{paths: map[string]bool{"/sys/class/dma_heap/system": true}}, "dma-heap"); r.Status != OK {
		t.Errorf("a heap the container cannot see in /dev: %+v", r)
	}
	if r := one(t, fake{}, "dma-heap"); r.Status != Warn {
		t.Errorf("no heap: %+v", r)
	}
}

func TestTheEngineIsPodmansSocket(t *testing.T) {
	const sock = docker.DefaultSocket
	there := map[string]bool{sock: true}
	for name, c := range map[string]struct {
		p    fake
		want Status
		says string
	}{
		"it answers":     {fake{paths: there}, OK, sock},
		"a shut socket":  {fake{paths: there, dial: map[string]error{sock: errors.New("permission denied")}}, Fail, "permission denied); run rc-service podman-sock restart"},
		"no init":        {fake{paths: there, bare: sock}, Fail, "apk add catatonit"},
		"no socket":      {fake{}, Fail, "then popcan-server"},
		"another socket": {fake{paths: map[string]bool{"/var/run/docker.sock": true}}, Fail, "no " + sock},
	} {
		if r := one(t, c.p, "docker"); r.Status != c.want || !strings.Contains(r.Detail, c.says) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestMemoryBootFloor(t *testing.T) {
	cases := []struct {
		name, meminfo, overcommit string
		want                      Status
	}{
		{"1 GiB with half of it as zram never boots", "MemTotal: 988496 kB\nMemAvailable: 637660 kB\nSwapTotal: 494244 kB\n", "0", Fail},
		{"1 GiB with overcommit always passes the floor, unmeasured", "MemTotal: 988496 kB\nMemAvailable: 637660 kB\nSwapTotal: 494244 kB\n", "1", Warn},
		{"2 GiB with zram runs with a warning", "MemTotal: 2018912 kB\nMemAvailable: 1607492 kB\nSwapTotal: 1009452 kB\n", "0", Warn},
		{"2 GiB without swap passes the doctor", "MemTotal: 2018912 kB\nMemAvailable: 1607492 kB\nSwapTotal: 0 kB\n", "0", Warn},
		{"4 GiB is fine", "MemTotal: 4002584 kB\nMemAvailable: 3248024 kB\nSwapTotal: 2001288 kB\n", "0", OK},
		{"no meminfo", "", "0", Warn},
	}
	for _, c := range cases {
		files := map[string]string{"/proc/sys/vm/overcommit_memory": c.overcommit + "\n"}
		if c.meminfo != "" {
			files["/proc/meminfo"] = c.meminfo
		}
		for _, r := range Evaluate(fake{files: files}) {
			if r.ID == "memory" && r.Status != c.want {
				t.Errorf("%s: got %s (%s), want %s", c.name, r.Status, r.Detail, c.want)
			}
		}
	}
}

func TestMemoryHeadroom(t *testing.T) {
	const swapHeader = "Filename\tType\tSize\tUsed\tPriority\n"
	cases := []struct {
		name, meminfo, swaps string
		want                 Status
		says                 string
	}{
		{"8 GiB is clean", "MemTotal: 8388608 kB\nMemAvailable: 7340032 kB\n", "", OK, "no zram"},
		{"4 GiB with zram is clean", "MemTotal: 4026532 kB\nMemAvailable: 3355443 kB\n", swapHeader + "/dev/zram0 partition 6039796 0 100\n", OK, "MiB of zram free"},
		{"2 GiB with zram runs with memory stalls", "MemTotal: 2014252 kB\nMemAvailable: 1572864 kB\n", swapHeader + "/dev/zram0 partition 3021376 0 100\n", Warn, "below 4 GiB of RAM memory stalls for seconds when a page opens"},
		{"zram headroom lifts a busy big host over the floor", "MemTotal: 16777216 kB\nMemAvailable: 1048576 kB\n", swapHeader + "/dev/zram0 partition 1572864 0 100\n", OK, "headroom"},
		{"a busy big host without swap warns", "MemTotal: 16777216 kB\nMemAvailable: 1048576 kB\n", "", Warn, "zram (popcan-memory)"},
		{"used zram does not count", "MemTotal: 16777216 kB\nMemAvailable: 1048576 kB\n", swapHeader + "/dev/zram0 partition 1572864 1572864 100\n", Warn, "0 MiB of zram"},
		{"disk swap counts half", "MemTotal: 16777216 kB\nMemAvailable: 1048576 kB\n", swapHeader + "/swapfile file 2097152 0 -2\n", OK, "disk swap"},
		{"a garbled swaps line is skipped", "MemTotal: 16777216 kB\nMemAvailable: 1048576 kB\n", swapHeader + "/dev/zram0 partition 10 99999999 100\n/x y\n", Warn, "no zram"},
		{"1 GiB with 150% zram and a lot available still does not fit", "MemTotal: 1004000 kB\nMemAvailable: 768000 kB\nSwapTotal: 1506000 kB\n", swapHeader + "/dev/zram0 partition 1506000 0 100\n", Warn, "needs at least 2 GiB of RAM"},
		{"1 GiB with 150% zram and little available does not fit", "MemTotal: 1004000 kB\nMemAvailable: 512000 kB\nSwapTotal: 1506000 kB\n", swapHeader + "/dev/zram0 partition 1506000 0 100\n", Warn, "needs at least 2 GiB of RAM"},
		{"zram counts only as far as available RAM can hold it compressed", "MemTotal: 16777216 kB\nMemAvailable: 262144 kB\n", swapHeader + "/dev/zram0 partition 6291456 0 100\n", Warn, "about 768 MiB of headroom"},
		{"no meminfo", "", "", Warn, "cannot read"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{}
			if c.meminfo != "" {
				files["/proc/meminfo"] = c.meminfo
			}
			if c.swaps != "" {
				files["/proc/swaps"] = c.swaps
			}
			r := memory(fake{files: files})
			if r.Status != c.want || !strings.Contains(r.Detail, c.says) {
				t.Fatalf("%s %q, want %s with %q", r.Status, r.Detail, c.want, c.says)
			}
		})
	}
}

func TestMemoryIsShortByWhatIsAvailable(t *testing.T) {
	t.Parallel()
	const zram = "Filename\tType\tSize\tUsed\tPriority\n/dev/zram0 partition 6039796 0 100\n"
	for name, c := range map[string]struct {
		meminfo, swaps string
		status         Status
		free           int
	}{
		"a small machine with its phone running": {"MemTotal: 2014252 kB\nMemAvailable: 780288 kB\n", zram, Warn, 0},
		"a small machine":                        {"MemTotal: 2014252 kB\nMemAvailable: 307200 kB\n", zram, Warn, 300},
		"a big machine":                          {"MemTotal: 16777216 kB\nMemAvailable: 307200 kB\n", "", Warn, 300},
		"a big machine with disk swap":           {"MemTotal: 16777216 kB\nMemAvailable: 307200 kB\n", zram + "/swapfile file 8388608 0 -2\n", Warn, 300},
		"a machine too small to start":           {"MemTotal: 1004000 kB\nMemAvailable: 307200 kB\n", "", Fail, 300},
		"just enough":                            {"MemTotal: 16777216 kB\nMemAvailable: 524288 kB\n", zram + "/swapfile file 8388608 0 -2\n", OK, 0},
		"no meminfo":                             {"", "", Warn, 0},
		"no figure of what is available":         {"MemTotal: 2014252 kB\n", "", Warn, 0},
		"a garbled figure":                       {"MemTotal: 2014252 kB\nMemAvailable: -5 kB\n", "", Warn, 0},
	} {
		if r := memory(fake{files: map[string]string{"/proc/meminfo": c.meminfo, "/proc/swaps": c.swaps}}); r.Status != c.status || r.Short != (c.free > 0) || r.FreeMiB != c.free {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func FuzzMemory(f *testing.F) {
	f.Add("MemTotal: 2014252 kB\nMemAvailable: 1572864 kB\n", "Filename\tType\tSize\tUsed\tPriority\n/dev/zram0 partition 3021376 0 100\n")
	f.Fuzz(func(t *testing.T, meminfo, swaps string) {
		r := memory(fake{files: map[string]string{"/proc/meminfo": meminfo, "/proc/swaps": swaps}})
		if r.Status == "" || r.Detail == "" {
			t.Fatal("empty result")
		}
	})
}
