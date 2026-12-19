package memlimit

import (
	"strconv"
	"strings"
)

const (
	serverFloor   = 256 << 20
	serverCeiling = 1 << 30
	unlimited     = 1 << 40
)

// Cgroup reads the first readable file of memory.max (v2) or memory.limit_in_bytes (v1).
func Cgroup(read func(string) ([]byte, error), files ...string) int64 {
	for _, f := range files {
		b, err := read(f)
		if err != nil {
			continue
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && n > 0 && n < unlimited {
			return n
		}
		return 0
	}
	return 0
}

func Server(hostRAM, cgroup int64) int64 {
	var limit int64
	if hostRAM > 0 {
		limit = min(max(hostRAM/8, serverFloor), serverCeiling)
	}
	if cgroup > 0 && (limit == 0 || cgroup/4*3 < limit) {
		limit = cgroup / 4 * 3
	}
	return limit
}
