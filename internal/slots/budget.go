package slots

type Profile struct {
	MemLimitMiB      int
	CPULimitMilli    int
	BaselineMiB      int
	PerDisplayMiB    int
	CPUBaselineMilli int
	PerDisplayMilli  int
	PerStreamMilli   int
	Streamed         int
	ImageMax         int
	MaxClones        int
}

func DefaultProfile(memMiB, cpuMilli int) Profile {
	return Profile{
		MemLimitMiB: memMiB, CPULimitMilli: cpuMilli,
		BaselineMiB: 1536, PerDisplayMiB: 450,
		CPUBaselineMilli: 1000, PerDisplayMilli: 350, PerStreamMilli: 400,
		ImageMax: 8,
	}
}

func HeadlessProfile(memMiB, cpuMilli, maxClones int) Profile {
	return Profile{
		MemLimitMiB: memMiB, CPULimitMilli: cpuMilli,
		BaselineMiB: 1536, PerDisplayMiB: 280,
		CPUBaselineMilli: 1000, PerDisplayMilli: 200, PerStreamMilli: 400,
		ImageMax: 16, MaxClones: max(0, maxClones),
	}
}

// MaxDisplays is the number of virtual displays the device can run besides display 0.
func (p Profile) MaxDisplays() int {
	n := p.ImageMax
	if n <= 0 {
		n = 8
	}
	if p.MemLimitMiB > 0 && p.PerDisplayMiB > 0 {
		n = min(n, max(0, (p.MemLimitMiB-p.BaselineMiB)/p.PerDisplayMiB))
	}
	if p.CPULimitMilli > 0 && p.PerDisplayMilli > 0 {
		n = min(n, max(0, (p.CPULimitMilli-p.CPUBaselineMilli-p.Streamed*p.PerStreamMilli)/p.PerDisplayMilli))
	}
	return n
}
