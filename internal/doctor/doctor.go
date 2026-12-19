package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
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
}

type Check struct {
	ID  string
	Run func(Probe) Result
}

func Checks() []Check {
	return []Check{
		{ID: "binder", Run: func(p Probe) Result {
			if p.Exists("/dev/binderfs") || p.Exists("/dev/binder") ||
				moduleLoaded(p, "binder_linux") || moduleLoaded(p, "binder") ||
				procHas(p, "/proc/devices", "binder") || procHas(p, "/proc/filesystems", "binder") {
				return Result{Status: OK, Detail: "binder is available"}
			}
			return Result{Status: Fail, Detail: "no binder: load binder_linux (devices=binder,hwbinder,vndbinder) or mount binderfs"}
		}},
		{ID: "dma-heap", Run: func(p Probe) Result {
			if p.Exists("/dev/dma_heap/system") {
				return Result{Status: OK, Detail: "/dev/dma_heap/system exists"}
			}
			return Result{Status: Warn, Detail: "/dev/dma_heap/system is missing; graphics fall back to slower paths"}
		}},
		{ID: "docker", Run: func(p Probe) Result {
			if p.Exists("/var/run/docker.sock") {
				return Result{Status: OK, Detail: "docker socket found"}
			}
			return Result{Status: Fail, Detail: "no /var/run/docker.sock; mount it into the server container or set the socket in Settings"}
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
		{ID: "memory", Run: func(p Probe) Result {
			total, swap, kb := meminfoKB(p, "MemTotal:"), meminfoKB(p, "SwapTotal:"), meminfoKB(p, "MemAvailable:")
			switch {
			case kb == 0:
				return Result{Status: Warn, Detail: "cannot read /proc/meminfo"}
			case total > 0 && total+swap < bootFloorKB && !overcommitAlways(p):
				return Result{Status: Fail, Detail: fmt.Sprintf("%d MiB of RAM and %d MiB of swap; Android reserves 1.5 GiB at boot and never starts below %d MiB of RAM plus swap: use at least 2 GiB of RAM", total/1024, swap/1024, bootFloorKB/1024)}
			case kb < 3*1024*1024:
				return Result{Status: Warn, Detail: fmt.Sprintf("%d MiB available; one phone runs from 2 GiB of RAM, but below about 3 GiB Android closes background apps under load; each extra display adds about 450 MiB", kb/1024)}
			}
			return Result{Status: OK, Detail: fmt.Sprintf("%d MiB available", kb/1024)}
		}},
	}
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

func procHas(p Probe, path, name string) bool {
	b, err := p.ReadFile(path)
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) > 0 && f[len(f)-1] == name {
			return true
		}
	}
	return false
}

const bootFloorKB = 1792 * 1024

func overcommitAlways(p Probe) bool {
	b, err := p.ReadFile("/proc/sys/vm/overcommit_memory")
	return err == nil && strings.TrimSpace(string(b)) == "1"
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
