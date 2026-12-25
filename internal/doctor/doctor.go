package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/binder"
)

type Status string

const (
	OK   Status = "ok"
	Warn Status = "warn"
	Fail Status = "fail"
)

type Result struct {
	ID     string `json:"id"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
}

type Probe interface {
	Exists(path string) bool
	ReadFile(path string) ([]byte, error)
	// ReadData reads a file of the data directory.
	ReadData(name string) ([]byte, error)
	Dial(path string) error
	// LacksInit says that the engine behind a socket is a Podman without its init program.
	LacksInit(path string) bool
	// KeepsProcesses says that the engine behind a socket is a Podman that runs crun under AppArmor.
	KeepsProcesses(path string) bool
}

// machineFile is there on a machine set up by host/, whose popcan-server also shows it to the server's container.
const machineFile = "/etc/conf.d/popcan"

// mend picks the advice for a machine set up by host/ or for any other host.
func mend(p Probe, machine, other string) string {
	if p.Exists(machineFile) {
		return machine
	}
	return other
}

type Check struct {
	ID  string
	Run func(Probe) Result
}

func Checks() []Check {
	return []Check{
		{ID: "binder", Run: func(p Probe) Result {
			d, err := binder.Detect(p.ReadFile)
			switch {
			case errors.Is(err, binder.ErrPartial):
				return Result{Status: Fail, Detail: "binder_linux is loaded without hwbinder and vndbinder; " + mend(p, "run host/setup.sh again, then restart the machine", "run install.sh, then reboot the host")}
			case err != nil:
				return Result{Status: Fail, Detail: "this kernel has no binder and no phone can start; " + mend(p, "run host/setup.sh again, which installs Alpine's kernel linux-lts and restarts the machine", "run install.sh, which says what this host needs")}
			case d.Shared():
				return sharedBinder(p, d)
			}
			return Result{Status: OK, Detail: "binder is available"}
		}},
		{ID: "dma-heap", Run: func(p Probe) Result {
			// The server's container has no such device; /sys shows the host's.
			if p.Exists("/sys/class/dma_heap/system") || p.Exists("/dev/dma_heap/system") {
				return Result{Status: OK, Detail: "the host has /dev/dma_heap/system"}
			}
			return Result{Status: Warn, Detail: "the host has no /dev/dma_heap/system; graphics fall back to slower paths"}
		}},
		{ID: "docker", Run: func(p Probe) Result {
			for _, s := range []string{"/var/run/docker.sock", "/run/podman/podman.sock"} {
				if !p.Exists(s) {
					continue
				}
				if err := p.Dial(s); err != nil {
					return Result{Status: Fail, Detail: fmt.Sprintf("%s cannot be opened (%v); ", s, err) + mend(p, "run rc-service podman-sock restart on the machine", "give the server's group access to it")}
				}
				if p.LacksInit(s) {
					return Result{Status: Fail, Detail: "Podman has no catatonit, so no container of an agent or a skill can start; " + mend(p, "run apk add catatonit on the machine", "install the package catatonit on the host or run install.sh again")}
				}
				if p.KeepsProcesses(s) {
					return Result{Status: Warn, Detail: "Podman runs crun while AppArmor is on, which can keep the processes of a container from being ended: agents then lose installed packages and every stop takes 10 s; " + mend(p, "take apparmor out of the kernel's command line and restart the machine", "run install.sh again, or, if it did not set Podman up, install runc and set runtime = \"runc\" under [engine] in /etc/containers/containers.conf")}
				}
				return Result{Status: OK, Detail: s + " answers"}
			}
			return Result{Status: Fail, Detail: "no /var/run/docker.sock or /run/podman/podman.sock; " + mend(p, "run rc-service podman restart, then popcan-server on the machine", "mount one into the server container or set the socket in Settings")}
		}},
		{ID: "cgroup-v2", Run: func(p Probe) Result {
			if p.Exists("/sys/fs/cgroup/cgroup.controllers") {
				return Result{Status: OK, Detail: "cgroup v2"}
			}
			return Result{Status: Warn, Detail: "cgroup v1: per-device memory and CPU limits are less precise"}
		}},
		{ID: "nft-tproxy", Run: func(p Probe) Result {
			if moduleLoaded(p, "nft_tproxy") || moduleLoaded(p, "nf_tproxy_ipv4") {
				return Result{Status: OK, Detail: "nft_tproxy is loaded"}
			}
			return Result{Status: Warn, Detail: "nft_tproxy is not loaded; UDP routes and QUIC interception are off"}
		}},
		{ID: "memory", Run: memory},
	}
}

// sharedBinder asks the record of popcan-binder, because the server's container has its own /dev.
func sharedBinder(p Probe, d binder.Driver) Result {
	record, err := p.ReadData(binder.NodesFile)
	if err != nil {
		return Result{Status: Warn, Detail: "binder is one for the whole host, and nothing says that the phone's devices are in " + binder.NodesDir + "; " + mend(p, "run host/setup.sh again, which installs a kernel with a binder of its own for the phone", "run install.sh again, or install.sh modules if you start the server yourself")}
	}
	boot, err := p.ReadFile(binder.BootID)
	if err != nil || !d.NodesMade(record, boot) {
		return Result{Status: Fail, Detail: "the phone's devices in " + binder.NodesDir + " were not made since the host started, so no phone can start; run popcan-binder on the host and see that popcan-binder.service is enabled"}
	}
	return Result{Status: OK, Detail: "binder is available, one for the whole host: one phone at a time"}
}

func moduleLoaded(p Probe, name string) bool {
	b, err := p.ReadFile("/proc/modules")
	if err != nil {
		return p.Exists("/sys/module/" + name)
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if f, _, _ := strings.Cut(line, " "); f == name {
			return true
		}
	}
	return p.Exists("/sys/module/" + name)
}

func overcommitAlways(p Probe) bool {
	b, err := p.ReadFile("/proc/sys/vm/overcommit_memory")
	return err == nil && strings.TrimSpace(string(b)) == "1"
}

const (
	bootFloorKB     = 1792 * 1024
	headroomFloorKB = 1536 * 1024
	ramFloorKB      = 1536 * 1024
	cleanRAMKB      = 3584 * 1024
)

func memory(p Probe) Result {
	total, swapTotal, avail := meminfoKB(p, "MemTotal:"), meminfoKB(p, "SwapTotal:"), meminfoKB(p, "MemAvailable:")
	if avail == 0 {
		return Result{Status: Warn, Detail: "cannot read /proc/meminfo"}
	}
	if total > 0 && total+swapTotal < bootFloorKB && !overcommitAlways(p) {
		return Result{Status: Fail, Detail: fmt.Sprintf("%d MiB of RAM and %d MiB of swap; Android reserves 1.5 GiB at boot and never starts below %d MiB of RAM plus swap: use at least 2 GiB of RAM", total/1024, swapTotal/1024, bootFloorKB/1024)}
	}
	hasZram, zramFree, diskFree := swapFreeKB(p)
	headroom := avail + min(zramFree*2/3, avail*2) + diskFree/2
	swap := "no zram"
	if hasZram {
		swap = fmt.Sprintf("%d MiB of zram free", zramFree/1024)
	}
	if diskFree > 0 {
		swap += fmt.Sprintf(", %d MiB of disk swap free", diskFree/1024)
	}
	detail := fmt.Sprintf("%d MiB available, %s: about %d MiB of headroom", avail/1024, swap, headroom/1024)
	switch {
	case total > 0 && total < ramFloorKB:
		return Result{Status: Warn, Detail: detail + "; 1 GiB hosts are not supported, a phone needs at least 2 GiB of RAM"}
	case headroom < headroomFloorKB:
		return Result{Status: Warn, Detail: detail + "; a phone needs about 1.5 GiB, and each extra display more" + zramHint(hasZram)}
	case total > 0 && total < cleanRAMKB:
		return Result{Status: Warn, Detail: detail + "; the phone runs, but below 4 GiB of RAM memory stalls for seconds when a page opens, and Android may close background apps" + zramHint(hasZram)}
	}
	return Result{Status: OK, Detail: detail}
}

func zramHint(hasZram bool) string {
	if hasZram {
		return ""
	}
	return "; zram (popcan-memory) adds headroom"
}

func meminfoKB(p Probe, key string) int {
	b, err := p.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, key); ok {
			var kb int
			_, _ = fmt.Sscanf(strings.TrimSpace(rest), "%d", &kb)
			return kb
		}
	}
	return 0
}

func swapFreeKB(p Probe) (hasZram bool, zram, disk int) {
	b, err := p.ReadFile("/proc/swaps")
	if err != nil {
		return false, 0, 0
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || !strings.HasPrefix(f[0], "/") {
			continue
		}
		var size, used int
		if _, err := fmt.Sscanf(f[2]+" "+f[3], "%d %d", &size, &used); err != nil || used > size || size < 0 || used < 0 {
			continue
		}
		if strings.HasPrefix(f[0], "/dev/zram") {
			hasZram = true
			zram += size - used
		} else {
			disk += size - used
		}
	}
	return hasZram, zram, disk
}

func Evaluate(p Probe) []Result {
	cs := Checks()
	out := make([]Result, 0, len(cs))
	for _, c := range cs {
		r := c.Run(p)
		r.ID = c.ID
		out = append(out, r)
	}
	return out
}

func Run(_ context.Context, p Probe, w io.Writer) error {
	rs := Evaluate(p)
	for _, r := range rs {
		if _, err := fmt.Fprintf(w, "%-5s %-10s %s\n", r.Status, r.ID, r.Detail); err != nil {
			return err
		}
	}
	if slices.ContainsFunc(rs, func(r Result) bool { return r.Status == Fail }) {
		return errors.New("doctor: some checks failed")
	}
	return nil
}
