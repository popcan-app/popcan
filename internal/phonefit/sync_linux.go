package phonefit

import (
	"os"

	"golang.org/x/sys/unix"
)

// syncAll brings the whole file system to the disk: names that changed in many folders are not brought by one of them.
func syncAll(f *os.File) error { return unix.Syncfs(int(f.Fd())) }
