package machines

import "github.com/popcan-app/popcan/internal/machines/wire"

const (
	// PhoneMemory and PhoneDisk are what a phone needs at the least, as docs/REQUIREMENTS.md has it: the memory of the
	// whole machine, and room for its image and an empty phone.
	PhoneMemory = 1536 << 20
	PhoneDisk   = 8 << 30
	// phoneFree is what should be free, or everything on the machine gets slow.
	phoneFree = 1536 << 20
	// SlowLine is below what the phone's picture and taps need together, in bits a second.
	SlowLine = 5_000_000
)

// Fit is what speaks against the phone on a machine. speed is 0 for a line that was never measured. here says that the
// phone is on it already, so that its room is not asked for twice.
func Fit(f wire.Facts, state State, speed int64, here bool) []Problem {
	out := []Problem{}
	hard := func(code ProblemCode, need, have int64) {
		out = append(out, Problem{Code: code, Hard: true, Need: need, Have: have})
	}
	if code := reached(state); code != "" {
		hard(code, 0, 0)
	}
	if f.Arch != "" && f.Arch != "amd64" && f.Arch != "arm64" {
		hard(ProblemProcessor, 0, 0)
	}
	if f.Binder == "" {
		hard(ProblemBinder, 0, 0)
	}
	if f.Memory > 0 && f.Memory < PhoneMemory {
		hard(ProblemMemory, PhoneMemory, f.Memory)
	} else if !here && f.Memory > 0 && f.MemoryFree < phoneFree {
		out = append(out, Problem{Code: ProblemMemory, Need: phoneFree, Have: f.MemoryFree})
	}
	if !here && f.Disk > 0 && f.DiskFree < PhoneDisk {
		hard(ProblemDisk, PhoneDisk, f.DiskFree)
	}
	if speed > 0 && speed < SlowLine {
		out = append(out, Problem{Code: ProblemLine, Need: SlowLine, Have: speed})
	}
	return out
}

// reached is what speaks against anything new on a machine in this state.
func reached(state State) ProblemCode {
	switch state {
	case Away:
		return ProblemAway
	case Outdated, Updating:
		return ProblemOutdated
	case Leaving:
		return ProblemLeaving
	}
	return ""
}

// appsFloor is the free disk an engine for server apps keeps before it takes another image, at most a tenth of the disk.
const appsFloor = 5 << 30

// AppMachine is a machine as server apps see it.
type AppMachine struct {
	ID, Name string
	Main     bool
	State    State
	// Disk is all of it, 0 while it is not known.
	Disk int64
	// Starting says that its engine for server apps was asked for a moment ago and has not answered yet.
	Starting bool
}

// FitApp is what speaks against a server app that needs so much memory on a machine whose apps have this left. No memory
// at all is a machine that runs no server apps.
func FitApp(m AppMachine, need, memory, disk int64) []Problem {
	out := []Problem{}
	if code := reached(m.State); code != "" {
		out = append(out, Problem{Code: code, Hard: true})
	}
	switch {
	case memory <= 0 && len(out) > 0:
	case memory <= 0 && m.Starting:
		out = append(out, Problem{Code: ProblemStarting, Hard: true})
	case memory <= 0:
		out = append(out, Problem{Code: ProblemEngine, Hard: true})
	case memory < need:
		out = append(out, Problem{Code: ProblemMemory, Hard: true, Need: need, Have: memory})
	}
	floor := int64(appsFloor)
	if m.Disk > 0 {
		floor = min(floor, m.Disk/10)
	}
	if disk > 0 && disk < floor {
		out = append(out, Problem{Code: ProblemDisk, Hard: true, Need: floor, Have: disk})
	}
	return out
}
