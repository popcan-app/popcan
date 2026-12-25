// Package binder tells which binder driver a machine's kernel has, by what a container may read of /proc.
package binder

import (
	"bufio"
	"bytes"
	"errors"
	"strconv"
	"strings"
)

const (
	ProcDevices = "/proc/devices"

	majors = 1 << 12
)

// names are what the driver calls its devices: the one in C, and the one in Rust, the only one since Linux 7.4.
var names = [...]string{"binder", "rust_binder"}

var ErrMissing = errors.New("binder: this kernel has no binder")

// Driver has a binderfs, whose every device has Major.
type Driver struct{ Major int }

// ID names the device number a container is allowed; the kernel hands it out anew at every boot.
func (d Driver) ID() string { return strconv.Itoa(d.Major) }

// Rules are the device cgroup rules a phone needs.
func (d Driver) Rules() []string { return []string{"c " + d.ID() + ":* rwm"} }

// Detect reads the driver from /proc/devices.
func Detect(read func(path string) ([]byte, error)) (Driver, error) {
	b, err := read(ProcDevices)
	if err != nil {
		return Driver{}, ErrMissing
	}
	devices := characterDevices(b)
	for _, name := range names {
		if n, ok := devices[name]; ok {
			return Driver{Major: n}, nil
		}
	}
	return Driver{}, ErrMissing
}

func characterDevices(b []byte) map[string]int {
	out := map[string]int{}
	in := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasSuffix(line, " devices:") {
			in = line == "Character devices:"
			continue
		}
		f := strings.Fields(line)
		if !in || len(f) != 2 {
			continue
		}
		if n, err := strconv.Atoi(f[0]); err == nil && n > 0 && n < majors {
			out[f[1]] = n
		}
	}
	return out
}
