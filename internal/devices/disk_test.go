package devices_test

import (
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
	} {
		if u.Valid() {
			t.Errorf("%s: valid", name)
		}
	}
}
