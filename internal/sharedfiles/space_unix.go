//go:build unix

package sharedfiles

import "syscall"

func diskSpace(dir string) (int64, int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return -1, -1, err
	}
	bs := int64(st.Bsize) //nolint:unconvert // Bsize is uint32 on darwin and int64 on linux
	return int64(st.Blocks) * bs, int64(st.Bavail) * bs, nil
}
