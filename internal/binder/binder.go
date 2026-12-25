// Package binder tells which binder driver a host's kernel has, by what a container may read of /proc.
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
	ProcMisc    = "/proc/misc"
	// NodesDir is where deploy/install.sh keeps the host's nodes of a driver without binderfs.
	NodesDir = "/dev/popcan-binder"
	// NodesFile, in the data directory, is where popcan-binder writes for which boot and driver it made them.
	NodesFile = "binder-nodes"
	BootID    = "/proc/sys/kernel/random/boot_id"

	miscMajor = 10
	majors    = 1 << 12
	minors    = 1 << 20
)

// Names are the contexts Android needs.
var Names = [...]string{"binder", "hwbinder", "vndbinder"}

// fsNames are what a driver with binderfs calls its devices: the one in C, and the one in Rust, the only one since Linux 7.4.
var fsNames = [...]string{"binder", "rust_binder"}

var (
	ErrMissing = errors.New("binder: this kernel has no binder")
	ErrPartial = errors.New("binder: the driver was loaded without all of binder, hwbinder and vndbinder")
)

// Node is a device of a driver without binderfs.
type Node struct {
	Name  string
	Minor int
}

func (n Node) HostPath() string      { return NodesDir + "/" + n.Name }
func (n Node) ContainerPath() string { return "/dev/" + n.Name }

// Driver is either a binderfs, whose every device has Major, or three misc devices the whole host shares.
type Driver struct {
	Major int
	Nodes []Node
}

func (d Driver) Shared() bool { return len(d.Nodes) > 0 }

// ID names the device numbers a container is allowed; the kernel hands them out anew at every boot.
func (d Driver) ID() string {
	if !d.Shared() {
		return strconv.Itoa(d.Major)
	}
	out := make([]string, len(d.Nodes))
	for i, n := range d.Nodes {
		out[i] = strconv.Itoa(n.Minor)
	}
	return strconv.Itoa(miscMajor) + ":" + strings.Join(out, ",")
}

// NodesMade tells whether the record in NodesFile is of this boot and this driver.
func (d Driver) NodesMade(record, bootID []byte) bool {
	return strings.TrimSpace(string(record)) == strings.TrimSpace(string(bootID))+" "+d.ID()
}

// Rules are the device cgroup rules a phone needs.
func (d Driver) Rules() []string {
	if !d.Shared() {
		return []string{"c " + strconv.Itoa(d.Major) + ":* rwm"}
	}
	out := make([]string, len(d.Nodes))
	for i, n := range d.Nodes {
		out[i] = "c " + strconv.Itoa(miscMajor) + ":" + strconv.Itoa(n.Minor) + " rwm"
	}
	return out
}

// Detect reads the driver from /proc/devices and /proc/misc.
func Detect(read func(path string) ([]byte, error)) (Driver, error) {
	if b, err := read(ProcDevices); err == nil {
		devices := numbers(b, "Character devices:", majors)
		for _, name := range fsNames {
			if n, ok := devices[name]; ok {
				return Driver{Major: n}, nil
			}
		}
	}
	b, err := read(ProcMisc)
	if err != nil {
		return Driver{}, ErrMissing
	}
	misc := numbers(b, "", minors)
	var d Driver
	for _, name := range Names {
		if n, ok := misc[name]; ok {
			d.Nodes = append(d.Nodes, Node{Name: name, Minor: n})
		}
	}
	switch len(d.Nodes) {
	case 0:
		return Driver{}, ErrMissing
	case len(Names):
		return d, nil
	}
	return Driver{}, ErrPartial
}

func numbers(b []byte, section string, limit int) map[string]int {
	out := map[string]int{}
	in := section == ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasSuffix(line, " devices:") {
			in = line == section
			continue
		}
		f := strings.Fields(line)
		if !in || len(f) != 2 {
			continue
		}
		if n, err := strconv.Atoi(f[0]); err == nil && n > 0 && n < limit {
			out[f[1]] = n
		}
	}
	return out
}
