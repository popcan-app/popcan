package housekeeping

import (
	"math"
	"syscall"
)

func statDisk(path string) (total, free int64, ok bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(path, &fs) != nil {
		return 0, 0, false
	}
	bs := uint64(fs.Bsize)
	return int64(min(fs.Blocks*bs, math.MaxInt64)), int64(min(fs.Bavail*bs, math.MaxInt64)), true
}
