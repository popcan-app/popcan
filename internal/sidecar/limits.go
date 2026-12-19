package sidecar

import (
	"os"
	"runtime"
	"runtime/debug"

	"github.com/popcan-app/popcan/internal/memlimit"
)

const (
	ContainerMemory = 256 << 20
	ContainerPids   = 256
	maxProcs        = 8
)

func limitRuntime() {
	debug.SetMemoryLimit(memoryLimit("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"))
	if runtime.GOMAXPROCS(0) > maxProcs {
		runtime.GOMAXPROCS(maxProcs)
	}
}

func memoryLimit(files ...string) int64 {
	limit := memlimit.Cgroup(os.ReadFile, files...)
	if limit == 0 {
		limit = ContainerMemory
	}
	return limit / 4 * 3
}
