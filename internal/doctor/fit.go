package doctor

const (
	// diskFloor holds the phone's Android, which takes about 2.4 GiB with a fresh phone, and some room for its data.
	diskFloor = 4 << 30
	mib       = 1 << 20
)

// Fit is what a server has for a phone, without paths, versions or advice, for whoever holds the setup link.
type Fit struct {
	OK        bool `json:"ok" doc:"A phone can run here"`
	Android   bool `json:"android" doc:"The kernel has what Android needs"`
	Engine    bool `json:"engine" doc:"The container engine answers"`
	Memory    bool `json:"memory" doc:"Android can start with this memory"`
	Disk      bool `json:"disk" doc:"There is space for Android"`
	Cores     int  `json:"cores"`
	MemoryMiB int  `json:"memoryMiB" doc:"0 when it is not known"`
	FreeMiB   int  `json:"freeMiB" doc:"Free space on the disk; 0 when it is not known"`
}

func Fits(p Probe, cores int, free int64, freeKnown bool) Fit {
	failed := map[string]bool{}
	for _, r := range Evaluate(p) {
		failed[r.ID] = r.Status == Fail
	}
	f := Fit{Android: !failed["binder"], Engine: !failed["docker"], Memory: !failed["memory"], Disk: !freeKnown || free >= diskFloor, Cores: cores, MemoryMiB: meminfoKB(p, "MemTotal:") / 1024}
	if freeKnown {
		f.FreeMiB = int(free / mib)
	}
	f.OK = f.Android && f.Engine && f.Memory && f.Disk
	return f
}
