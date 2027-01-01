package disks

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	mountsFile = "/proc/self/mountinfo"
	// markFile is what root puts on each disk.
	markFile = ".popcan-disk"
	maxMark  = 4 << 10
)

// writable says whether the lines of mountinfo have a btrfs at this folder that takes changes.
func writable(info []byte, folder string) bool {
	found := false
	for line := range strings.Lines(string(info)) {
		mount, fs, ok := strings.Cut(strings.TrimSuffix(line, "\n"), " - ")
		m, f := strings.Fields(mount), strings.Fields(fs)
		if !ok || len(m) < 6 || len(f) < 3 || m[4] != folder {
			continue
		}
		// The last one covers those before it.
		found = f[0] == "btrfs" && slices.Contains(strings.Split(m[5], ","), "rw") && slices.Contains(strings.Split(f[2], ","), "rw")
	}
	return found
}

// Ready answers the folder of a disk of this machine, or ErrNotReady. It is asked before anything is read or written there.
// That the folder exists proves nothing, and an old report forbids nothing.
func (s *Service) Ready(_ context.Context, id string) (string, error) {
	if !wire.ValidDisk(id) {
		return "", ErrNotReady
	}
	folder := filepath.Join(s.o.Dir, id)
	info, err := s.o.ReadFile(mountsFile)
	if err != nil || !writable(info, folder) {
		return "", ErrNotReady
	}
	mark, err := s.o.ReadFile(filepath.Join(folder, markFile))
	if err != nil || len(mark) > maxMark || !slices.Contains(strings.Split(string(mark), "\n"), "id "+id) {
		return "", ErrNotReady
	}
	if r := s.o.Here(); r != nil {
		if e := entryOf(r, id); e != nil && e.State != wire.DiskHere {
			return "", ErrNotReady
		}
	}
	return folder, nil
}

// SharesDrive says whether two disks of a machine are lost together. The main disk is empty. With an error the answer is yes.
func (s *Service) SharesDrive(ctx context.Context, machine, a, b string) (bool, error) {
	if a == b {
		return true, nil
	}
	all, err := s.machines(ctx)
	if err != nil {
		return true, err
	}
	m, ok := (&state{machines: all}).machine(machine)
	if !ok {
		return true, ErrNoMachine
	}
	one, err1 := s.drives(ctx, m, a)
	two, err2 := s.drives(ctx, m, b)
	if err := errors.Join(err1, err2); err != nil {
		return true, err
	}
	for _, x := range one {
		for _, y := range two {
			if x.Print != "" && y.Print != "" {
				if x.Print == y.Print {
					return true, nil
				}
				continue
			}
			if x.Serial == "" || y.Serial == "" {
				return true, ErrUnclear
			}
			if x.Serial == y.Serial {
				return true, nil
			}
		}
	}
	return false, nil
}

// drives are those of a disk, and those it had last while it is away.
func (s *Service) drives(ctx context.Context, m Machine, id string) ([]DiskDrive, error) {
	var out []DiskDrive
	for _, v := range drivesOf(m.Disks, id) {
		out = append(out, DiskDrive{Print: v.Print, Serial: v.Serial})
	}
	if len(out) == 0 && id != "" {
		row, err := s.o.Store.Q.DiskGet(ctx, id)
		if err != nil {
			return nil, errors.Join(ErrUnclear, err)
		}
		if err := json.Unmarshal([]byte(row.Drives), &out); err != nil {
			return nil, errors.Join(ErrUnclear, err)
		}
	}
	if len(out) == 0 {
		return nil, ErrUnclear
	}
	return out, nil
}
