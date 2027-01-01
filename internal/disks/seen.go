package disks

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// Seen is a further disk of this machine as it is now. Only one that is Ready has a Folder and a Device.
type Seen struct {
	ID     string
	Ready  bool
	Folder string
	// Device is the number of its file system as mountinfo has it, as 0:50. It is the same on the machine and in every
	// container.
	Device string
	// Free and Size are of the last report of root, -1 and 0 when it said nothing.
	Free, Size int64
}

// Eyes look at the disks of this machine. A machine that helps has them too, without a Service.
type Eyes struct {
	// Here is what root said last.
	Here func() *wire.Disks
	// Dir and ReadFile are Dir and os.ReadFile, unless a test has its own.
	Dir      string
	ReadFile func(path string) ([]byte, error)
}

// See answers every further disk the kernel or root knows, in the order of their ids.
func (e Eyes) See() []Seen {
	if e.Dir == "" {
		e.Dir = Dir
	}
	if e.ReadFile == nil {
		e.ReadFile = os.ReadFile
	}
	info, err := e.ReadFile(mountsFile)
	if err != nil {
		info = nil
	}
	var said *wire.Disks
	if e.Here != nil {
		said = e.Here()
	}
	ids := []string{}
	for _, m := range mountsIn(info) {
		if id, in := strings.CutPrefix(m.at, e.Dir+"/"); in && wire.ValidDisk(id) {
			ids = append(ids, id)
		}
	}
	if said != nil {
		for _, d := range said.Disks {
			ids = append(ids, d.ID)
		}
	}
	slices.Sort(ids)
	out := []Seen{}
	for _, id := range slices.Compact(ids) {
		out = append(out, e.one(id, info, said))
	}
	return out
}

func (e Eyes) one(id string, info []byte, said *wire.Disks) Seen {
	v := Seen{ID: id, Free: -1}
	if said != nil {
		if d := entryOf(said, id); d != nil {
			v.Free, v.Size = d.Free, d.Size
			if d.State != wire.DiskHere {
				return v
			}
		}
	}
	folder := filepath.Join(e.Dir, id)
	device, ok := writable(info, folder)
	if !ok {
		return v
	}
	mark, err := e.ReadFile(filepath.Join(folder, markFile))
	if err != nil || len(mark) > maxMark || !slices.Contains(strings.Split(string(mark), "\n"), "id "+id) {
		return v
	}
	v.Ready, v.Folder, v.Device = true, folder, device
	return v
}
