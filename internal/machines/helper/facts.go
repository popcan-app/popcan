package helper

import (
	"context"
	"math"
	"runtime"

	"github.com/popcan-app/popcan/internal/binder"
	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/home/host"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/osupdates"
)

// Machine reads the facts of the machine this process runs on.
type Machine struct {
	Version string
	// Data is a folder on the disk whose room counts.
	Data     string
	Probe    host.Probe
	Checks   func() []doctor.Result
	Networks func(ctx context.Context) wire.Networks
	// Port is where the panel would listen.
	Port func() int
}

// Facts leaves out what it cannot read. What it answers always passes its own Check.
func (m Machine) Facts(ctx context.Context) wire.Facts {
	f := wire.Facts{Protocol: wire.Protocol, Version: m.Version, Arch: runtime.GOARCH, CPUs: runtime.NumCPU()}
	if b, err := m.Probe.ReadFile("/proc/meminfo"); err == nil {
		f.Memory, f.MemoryFree, _ = host.ParseMem(b)
	}
	if all, free, err := m.Probe.Statfs(m.Data); err == nil && free <= all && all <= math.MaxInt64 {
		f.Disk, f.DiskFree = int64(all), int64(free)
	}
	if d, err := binder.Detect(m.Probe.ReadFile); err == nil {
		f.Binder = d.ID()
	}
	if m.Port != nil {
		f.Port = m.Port()
	}
	bare := f
	if b, err := m.Probe.ReadFile(osupdates.File); err == nil {
		f.System = osupdates.Parse(b)
	}
	if m.Networks != nil {
		f.Networks = m.Networks(ctx)
	}
	if f.Check() != nil {
		f = bare
	}
	f.Disks = disks.Read(m.Probe.ReadFile).Fit()
	if m.Checks == nil {
		return f
	}
	for _, r := range m.Checks() {
		next := f
		next.Checks = append(next.Checks, wire.Found{ID: r.ID, Status: string(r.Status), Detail: r.Detail})
		if next.Check() == nil {
			f = next
		}
	}
	return f
}
