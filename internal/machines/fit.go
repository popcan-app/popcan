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
	switch state {
	case Away:
		hard(ProblemAway, 0, 0)
	case Outdated, Updating:
		hard(ProblemOutdated, 0, 0)
	case Leaving:
		hard(ProblemLeaving, 0, 0)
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
