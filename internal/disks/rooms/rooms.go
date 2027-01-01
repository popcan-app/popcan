// Package rooms is the disks something new can be put on, and what speaks against each.
package rooms

import "slices"

// Why a disk cannot be chosen now.
const (
	// WhyServer: its server does not answer.
	WhyServer = "server"
	// WhyAway: the disk is not connected.
	WhyAway = "away"
	// WhyReadOnly: it takes no more changes.
	WhyReadOnly = "read-only"
	// WhyTrouble: it is connected and not open, for a reason the page of the disks says.
	WhyTrouble = "trouble"
	// WhyFull: it takes nothing new.
	WhyFull = "full"
)

// DiskRoom is a disk of one of the servers, to choose for an app or a storage.
type DiskRoom struct {
	Machine   string `json:"machine" doc:"The server the disk is in, as the list of disks names it: empty for the one Popcan runs on"`
	Server    string `json:"server,omitempty" doc:"The owner's word for that server; absent while there is only one"`
	Disk      string `json:"disk" doc:"Its id; empty for the disk the server starts from"`
	Name      string `json:"name,omitempty" doc:"The owner's word for the disk; absent for the one the server starts from"`
	Size      int64  `json:"size" doc:"In bytes; 0 while nobody knows"`
	Free      int64  `json:"free" doc:"In bytes; -1 while nobody knows"`
	UsedFor   string `json:"usedFor,omitempty" enum:"large,backups" doc:"What the owner wants the disk for"`
	Low       bool   `json:"low,omitempty" doc:"It is almost full. It can be chosen all the same while why is absent"`
	Failing   bool   `json:"failing,omitempty" doc:"It should be replaced soon. It can be chosen all the same while why is absent"`
	Suggested bool   `json:"suggested,omitempty" doc:"The one that is chosen until the owner says otherwise; at most one of the list"`
	Why       string `json:"why,omitempty" enum:"server,away,read-only,trouble,full" doc:"Why it cannot be chosen now. server: its server does not answer; away: the disk is not connected; read-only: it takes no more changes; trouble: it is connected and cannot be used; full: it takes nothing new"`
}

// Kind is what is put there.
type Kind int

const (
	// App goes to the disk its server starts from.
	App Kind = iota
	// Files go to the disk for large files.
	Files
)

// Offer is the list the owner chooses from, with a suggestion. It is nil while no server has a further disk: then there is
// nothing to ask. Without a place on the main server nothing is suggested.
func Offer(all []DiskRoom, k Kind) []DiskRoom {
	if !slices.ContainsFunc(all, func(r DiskRoom) bool { return r.Disk != "" }) {
		return nil
	}
	out, best := slices.Clone(all), -1
	for i := range out {
		if out[i].Suggested = false; out[i].Why == "" && out[i].Machine == "" && (best < 0 || better(out[i], out[best], k)) {
			best = i
		}
	}
	if best >= 0 {
		out[best].Suggested = true
	}
	return out
}

func better(a, b DiskRoom, k Kind) bool {
	if x, y := rank(a, k), rank(b, k); x != y {
		return x > y
	}
	return a.Free > b.Free
}

func rank(r DiskRoom, k Kind) int {
	sound := !r.Low && !r.Failing
	switch {
	case k == Files && r.UsedFor == "large" && sound:
		return 3
	case r.Disk == "":
		return 2
	case sound && r.UsedFor != "backups":
		return 1
	}
	return 0
}

// Find answers one disk of the list.
func Find(all []DiskRoom, machine, disk string) (DiskRoom, bool) {
	i := slices.IndexFunc(all, func(r DiskRoom) bool { return r.Machine == machine && r.Disk == disk })
	if i < 0 {
		return DiskRoom{}, false
	}
	return all[i], true
}
