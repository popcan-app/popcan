package docker

import (
	"context"
	"net/http"
	"strconv"
)

const (
	agentMemoryFloor  = 768 << 20
	agentMemoryCeil   = 2 << 30
	agentTmpFloor     = 256 << 20
	agentTmpCeil      = 1 << 30
	shellMemoryFloor  = 384 << 20
	shellMemoryCeil   = 1536 << 20
	shellTmpFloor     = 64 << 20
	runnerMemoryFloor = 512 << 20
	runnerMemoryCeil  = 2 << 30
)

func agentLimits(hostRAM int64) (memory int64, tmp string) {
	memory = agentMemoryCeil
	if hostRAM > 0 {
		memory = min(max(hostRAM*3/8, agentMemoryFloor), agentMemoryCeil)
	}
	return memory, tmpfs(min(max(memory/2, agentTmpFloor), agentTmpCeil))
}

func tmpfs(size int64) string {
	return "rw,nosuid,nodev,mode=1777,size=" + strconv.FormatInt(size>>20, 10) + "m"
}

// shellLimits stand beside those of the run the shell belongs to.
func shellLimits(hostRAM int64) (memory int64, tmp string) {
	memory = shellMemoryCeil
	if hostRAM > 0 {
		memory = min(max(hostRAM/5, shellMemoryFloor), shellMemoryCeil)
	}
	return memory, tmpfs(max(memory/8, shellTmpFloor))
}

func runnerLimit(hostRAM int64) int64 {
	if hostRAM <= 0 {
		return runnerMemoryCeil
	}
	return min(max(hostRAM/4, runnerMemoryFloor), runnerMemoryCeil)
}

func (e *engine) hostMemory(ctx context.Context) int64 {
	e.mu.Lock()
	known := e.memTotal
	e.mu.Unlock()
	if known > 0 {
		return known
	}
	var info struct{ MemTotal int64 }
	if err := e.do(ctx, http.MethodGet, "/info", nil, nil, &info); err != nil || info.MemTotal <= 0 {
		return 0
	}
	e.mu.Lock()
	e.memTotal = info.MemTotal
	e.mu.Unlock()
	return info.MemTotal
}
