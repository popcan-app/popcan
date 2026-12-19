package devices_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

func TestDiskUsageValid(t *testing.T) {
	good := devices.DiskUsage{
		Devices: []devices.DeviceDisk{{ID: "phone", Data: 10, Snapshots: 2, Containers: 1}, {ID: "tablet", Data: 5}},
		Images:  []devices.ImageDisk{{Role: devices.ImageDevice, Bytes: 100}, {Role: devices.ImageAgents, Bytes: 7}},
	}
	if !good.Valid() || good.ImageBytes() != 107 || good.Devices[0].Bytes() != 13 {
		t.Fatalf("good: %v %d", good.Valid(), good.ImageBytes())
	}
	if !(devices.DiskUsage{}).Valid() {
		t.Fatal("empty")
	}
	for name, u := range map[string]devices.DiskUsage{
		"bad id":         {Devices: []devices.DeviceDisk{{ID: "Phone"}}},
		"unsorted":       {Devices: []devices.DeviceDisk{{ID: "pb"}, {ID: "pa"}}},
		"duplicate":      {Devices: []devices.DeviceDisk{{ID: "pa"}, {ID: "pa"}}},
		"negative data":  {Devices: []devices.DeviceDisk{{ID: "pa", Data: -1}}},
		"negative snap":  {Devices: []devices.DeviceDisk{{ID: "pa", Snapshots: -1}}},
		"negative layer": {Devices: []devices.DeviceDisk{{ID: "pa", Containers: -1}}},
		"unknown role":   {Images: []devices.ImageDisk{{Role: "kernel"}}},
		"role order":     {Images: []devices.ImageDisk{{Role: devices.ImageServer}, {Role: devices.ImageDevice}}},
		"role twice":     {Images: []devices.ImageDisk{{Role: devices.ImageServer}, {Role: devices.ImageServer}}},
		"negative image": {Images: []devices.ImageDisk{{Role: devices.ImageServer, Bytes: -1}}},
		"negative more":  {MoreDevices: -1},
		"bytes of none":  {MoreBytes: 5},
		"negative agent": {Agents: -1},
	} {
		if u.Valid() {
			t.Errorf("%s: valid", name)
		}
	}
}

func TestCapDevicesKeepsTheOneAskedForAndSumsTheRest(t *testing.T) {
	var all []devices.DeviceDisk
	for i := range devices.MaxDiskDevices + 5 {
		all = append(all, devices.DeviceDisk{ID: fmt.Sprintf("d%03d", i), Data: 10, Containers: 1})
	}
	all = append(all, devices.DeviceDisk{ID: "phone", Data: 7})
	slices.Reverse(all)
	list, more, bytes := devices.CapDevices(all, "phone")
	u := devices.DiskUsage{Devices: list, MoreDevices: more, MoreBytes: bytes}
	if !u.Valid() || len(list) != devices.MaxDiskDevices || more != 6 || bytes != 66 {
		t.Fatalf("%d %d %d %v", len(list), more, bytes, u.Valid())
	}
	if !slices.ContainsFunc(list, func(d devices.DeviceDisk) bool { return d.ID == "phone" && d.Data == 7 }) {
		t.Fatal("phone dropped")
	}
	list, more, _ = devices.CapDevices(all, "nosuch")
	if len(list) != devices.MaxDiskDevices || more != 6 || list[0].ID != "d000" {
		t.Fatalf("%d %d %s", len(list), more, list[0].ID)
	}
	list, more, bytes = devices.CapDevices(all[:3], "phone")
	if len(list) != 3 || more != 0 || bytes != 0 {
		t.Fatalf("%v %d %d", list, more, bytes)
	}
}
