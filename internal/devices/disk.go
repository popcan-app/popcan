package devices

import (
	"slices"
	"strings"
)

const MaxDiskDevices = 64

func (u DiskUsage) ImageBytes() int64 {
	var n int64
	for _, i := range u.Images {
		n += i.Bytes
	}
	return n
}

func (d DeviceDisk) Bytes() int64 { return d.Data + d.Snapshots + d.Containers }

func CapDevices(all []DeviceDisk, keep string) (list []DeviceDisk, more int, moreBytes int64) {
	sorted := slices.SortedFunc(slices.Values(all), func(a, b DeviceDisk) int { return strings.Compare(a.ID, b.ID) })
	room := MaxDiskDevices
	if slices.ContainsFunc(sorted, func(d DeviceDisk) bool { return d.ID == keep }) {
		room--
	}
	for _, d := range sorted {
		switch {
		case d.ID == keep:
			list = append(list, d)
		case room > 0:
			list = append(list, d)
			room--
		default:
			more++
			moreBytes += d.Bytes()
		}
	}
	return list, more, moreBytes
}

func (u DiskUsage) Valid() bool {
	if len(u.Devices) > MaxDiskDevices || len(u.Images) > len(ImageRoles) || u.MoreDevices < 0 || u.MoreBytes < 0 || u.Agents < 0 || u.Backups < 0 {
		return false
	}
	if u.MoreDevices == 0 && u.MoreBytes != 0 {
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
