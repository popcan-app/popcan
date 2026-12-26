//go:build !linux

package phonefit

import "os"

func syncAll(f *os.File) error { return f.Sync() }
