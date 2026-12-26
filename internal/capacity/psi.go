package capacity

import (
	"bytes"
	"math"
	"os"
	"runtime"
	"strconv"
)

const maxPSI = 4 << 10

// ParsePSI reads avg10 of the "some" line of a /proc/pressure file.
func ParsePSI(b []byte) (float64, bool) {
	if len(b) > maxPSI {
		return 0, false
	}
	for line := range bytes.SplitSeq(b, []byte("\n")) {
		f := bytes.Fields(line)
		if len(f) < 2 || string(f[0]) != "some" {
			continue
		}
		for _, kv := range f[1:] {
			v, ok := bytes.CutPrefix(kv, []byte("avg10="))
			if !ok {
				continue
			}
			n, err := strconv.ParseFloat(string(v), 64)
			if err != nil || math.IsNaN(n) || n < 0 || n > 100 {
				return 0, false
			}
			return n, true
		}
		return 0, false
	}
	return 0, false
}

// MemTotalMiB reads MemTotal of /proc/meminfo; 0 when it is missing.
func MemTotalMiB(b []byte) int {
	for line := range bytes.SplitSeq(b, []byte("\n")) {
		f := bytes.Fields(line)
		if len(f) < 2 || string(f[0]) != "MemTotal:" {
			continue
		}
		kib, err := strconv.ParseInt(string(f[1]), 10, 64)
		if err != nil || kib <= 0 || kib > 1<<40 {
			return 0
		}
		return int(kib >> 10)
	}
	return 0
}

// OS reads the host's memory, processors and pressure. Read is os.ReadFile when nil.
type OS struct {
	Read func(string) ([]byte, error)
}

func (o OS) read(p string) ([]byte, error) {
	if o.Read != nil {
		return o.Read(p)
	}
	return os.ReadFile(p)
}

func (o OS) Host() Host {
	h := Host{CPUs: runtime.NumCPU()}
	if b, err := o.read("/proc/meminfo"); err == nil {
		h.MemMiB = MemTotalMiB(b)
	}
	return h
}

func (o OS) Pressure() (HostPressure, bool) {
	var p HostPressure
	for _, f := range []struct {
		path string
		to   *float64
	}{{"/proc/pressure/memory", &p.Memory}, {"/proc/pressure/cpu", &p.CPU}} {
		b, err := o.read(f.path)
		if err != nil {
			return HostPressure{}, false
		}
		v, ok := ParsePSI(b)
		if !ok {
			return HostPressure{}, false
		}
		*f.to = v
	}
	if b, err := o.read("/proc/pressure/io"); err == nil {
		p.Disk, _ = ParsePSI(b)
	}
	return p, true
}

// Fixed is a host that never changes and keeps no pressure figures.
type Fixed Host

func (f Fixed) Host() Host                   { return Host(f) }
func (Fixed) Pressure() (HostPressure, bool) { return HostPressure{}, false }
