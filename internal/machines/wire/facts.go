package wire

import (
	"net/netip"
	"slices"
)

const (
	maxPrefixes = 32
	maxChecks   = 32
)

// Facts is what a machine says of itself. It is shown and compared, never believed to be harmless.
type Facts struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version"`
	// Arch is a processor in the words of Go: amd64 or arm64.
	Arch       string `json:"arch"`
	CPUs       int    `json:"cpus"`
	Memory     int64  `json:"memory"`
	MemoryFree int64  `json:"memoryFree"`
	Disk       int64  `json:"disk"`
	DiskFree   int64  `json:"diskFree"`
	// Binder is empty where no phone can run.
	Binder   string   `json:"binder"`
	Networks Networks `json:"networks"`
	Checks   []Found  `json:"checks"`
	Apps     AppsRoom `json:"apps"`
	// Port is the one the panel has when this machine is the main one, 0 when that is not known.
	Port int `json:"port,omitempty"`
	// Moves says that the engine of phones here can copy one and start one on trial.
	Moves bool `json:"moves"`
	// Held is what lies here for the main machine. It is nil while that is not known. A machine that joins again tells it too.
	Held *Held `json:"held"`
	// Placed is the highest placement of the phone this machine was given, also when no phone lies there.
	Placed int64 `json:"placed"`
	// Term is the newest one this machine was given. It is empty before it joined.
	Term Term `json:"term"`
	// Mains are the panels the main machine had as far as this machine remembers, the newest first. One that is lost may be
	// found there.
	Mains []string `json:"mains,omitempty"`
	// Main is there on a machine that is to be the main one, or was it.
	Main *MainSide `json:"main"`
	// System is nil on a machine whose root says nothing of its Alpine.
	System *System `json:"system,omitempty"`
	// Disks is nil on a machine whose root says nothing of its disks.
	Disks *Disks `json:"disks,omitempty"`
}

// Networks are those a phone on this machine must be kept from, or be let into by the owner's rule alone.
type Networks struct {
	Guard []netip.Prefix `json:"guard"`
	Home  []netip.Prefix `json:"home"`
}

// Found is the result of one check of the doctor.
type Found struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func (f Facts) Check() error {
	if f.Protocol <= 0 || !word(f.Version, 64) || !word(f.Arch, 16) || !word(f.Binder, 64) || f.CPUs < 0 || f.Placed < 0 || f.CPUs > 1<<16 || f.Port < 0 || f.Port > 1<<16-1 ||
		!room(f.Memory, f.MemoryFree) || !room(f.Disk, f.DiskFree) || f.Apps.Memory < 0 || f.Apps.Disk < 0 || !f.Held.ok() || !f.Main.ok() || !f.System.ok() || !f.Disks.ok() || len(f.Networks.Guard) > maxPrefixes || len(f.Networks.Home) > maxPrefixes || len(f.Checks) > maxChecks {
		return ErrMessage
	}
	if len(f.Mains) > MaxAddresses || slices.ContainsFunc(f.Mains, func(a string) bool { return !word(a, 512) }) {
		return ErrMessage
	}
	if f.Term != (Term{}) && f.Term.Check() != nil {
		return ErrMessage
	}
	for _, list := range [][]netip.Prefix{f.Networks.Guard, f.Networks.Home} {
		for _, p := range list {
			if !p.IsValid() {
				return ErrMessage
			}
		}
	}
	for _, c := range f.Checks {
		if !word(c.ID, 64) || c.Status != "ok" && c.Status != "warn" && c.Status != "fail" || !word(c.Detail, 500) {
			return ErrMessage
		}
	}
	return nil
}

func room(all, free int64) bool { return all >= 0 && free >= 0 && free <= all }
