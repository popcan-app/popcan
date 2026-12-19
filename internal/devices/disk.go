package devices

import "slices"

const MaxDiskDevices = 64

func (u DiskUsage) ImageBytes() int64 {
	var n int64
	for _, i := range u.Images {
		n += i.Bytes
	}
	return n
}

func (d DeviceDisk) Bytes() int64 { return d.Data + d.Snapshots + d.Containers }

func (u DiskUsage) Valid() bool {
	if len(u.Devices) > MaxDiskDevices || len(u.Images) > len(ImageRoles) {
		return false
	}
	for i, d := range u.Devices {
		if !ValidID(d.ID) || d.Data < 0 || d.Snapshots < 0 || d.Containers < 0 {
			return false
		}
		if i > 0 && u.Devices[i-1].ID >= d.ID {
			return false
		}
	}
	last := -1
	for _, img := range u.Images {
		at := slices.Index(ImageRoles, img.Role)
		if at <= last || img.Bytes < 0 {
			return false
		}
		last = at
	}
	return true
}
