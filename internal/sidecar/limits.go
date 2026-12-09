package sidecar

import (
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
)

const (
	ContainerMemory = 256 << 20
	ContainerPids   = 256
	maxProcs        = 8
	noMemoryLimit   = 1 << 40
)

func limitRuntime() {
	debug.SetMemoryLimit(memoryLimit("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"))
	if runtime.GOMAXPROCS(0) > maxProcs {
		runtime.GOMAXPROCS(maxProcs)
	}
}

func memoryLimit(files ...string) int64 {
	limit := int64(ContainerMemory)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && n > 0 && n < noMemoryLimit {
			limit = n
		}
		break
	}
	return limit / 4 * 3
}
