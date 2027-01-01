package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const resticCache = 1 << 30

// runRestic becomes restic, so signals and the exit code are its own.
func runRestic(args []string) error {
	bin, err := exec.LookPath("restic")
	if err != nil {
		return errors.New("restic is not in this image")
	}
	return syscall.Exec(bin, append([]string{"restic"}, withCache(os.Getenv("RESTIC_CACHE_DIR"), args)...), os.Environ()) //nolint:gosec // the server gives the arguments
}

// withCache leaves the cache out when it cannot be used: restic would end with an error, and without it only takes longer.
func withCache(dir string, args []string) []string {
	dropBroken(dir, time.Now())
	if trimCache(dir, resticCache) == nil && writable(dir) {
		return args
	}
	return append([]string{"--no-cache"}, args...)
}

// dropBroken removes the caches a power cut left with an empty version, over which restic ends each time. One that is just
// being made by another run is younger than a minute.
func dropBroken(dir string, now time.Time) {
	if dir == "" {
		return
	}
	found, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, d := range found {
		fi, err := os.Lstat(filepath.Join(dir, d.Name(), "version"))
		if err == nil && fi.Mode().IsRegular() && fi.Size() == 0 && now.Sub(fi.ModTime()).Abs() > time.Minute {
			_ = os.RemoveAll(filepath.Join(dir, d.Name()))
		}
	}
}

func writable(dir string) bool {
	if os.MkdirAll(dir, 0o700) != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".try-")
	if err != nil {
		return false
	}
	_, err = f.WriteString("x")
	return errors.Join(err, f.Close(), os.Remove(f.Name())) == nil
}

// trimCache empties a cache that is larger than limit; restic then fetches again what it needs.
func trimCache(dir string, limit int64) error {
	if dir == "" {
		return nil
	}
	var size int64
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			size += fi.Size()
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || size <= limit {
		return err
	}
	found, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, d := range found {
		if err := os.RemoveAll(filepath.Join(dir, d.Name())); err != nil {
			return err
		}
	}
	return nil
}
