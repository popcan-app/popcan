package app

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/diskuse"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/housekeeping"
)

type diskPhoneFake struct {
	dev     fleet.Device
	getErr  error
	st      deviceapi.Storage
	stErr   error
	stCalls int
}

func (f *diskPhoneFake) Get(context.Context) (fleet.Device, error) { return f.dev, f.getErr }

func (f *diskPhoneFake) Storage(context.Context) (deviceapi.Storage, error) {
	f.stCalls++
	return f.st, f.stErr
}

func TestPhoneDisk(t *testing.T) {
	t.Parallel()
	on := fleet.Device{Connected: true, Features: []string{deviceapi.FeatureStorage}}
	for _, tc := range []struct {
		name  string
		f     diskPhoneFake
		want  diskuse.Disk
		ok    bool
		asked bool
	}{
		{"running", diskPhoneFake{dev: on, st: deviceapi.Storage{DataTotal: 1000, DataBytes: 600}}, diskuse.Disk{Total: 1000, Free: 400}, true, true},
		{"no phone", diskPhoneFake{getErr: errors.New("none")}, diskuse.Disk{}, false, false},
		{"not connected", diskPhoneFake{dev: fleet.Device{Features: on.Features}}, diskuse.Disk{}, false, false},
		{"no storage feature", diskPhoneFake{dev: fleet.Device{Connected: true, Features: []string{}}}, diskuse.Disk{}, false, false},
		{"storage fails", diskPhoneFake{dev: on, stErr: errors.New("boom")}, diskuse.Disk{}, false, true},
		{"no total", diskPhoneFake{dev: on, st: deviceapi.Storage{DataBytes: 5}}, diskuse.Disk{}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := phoneDisk(&tc.f)(t.Context())
			if got != tc.want || ok != tc.ok || (tc.f.stCalls > 0) != tc.asked {
				t.Fatalf("%+v %v asked %d", got, ok, tc.f.stCalls)
			}
		})
	}
}

type diskDataFake struct {
	u     housekeeping.StorageUsage
	err   error
	calls int
}

func (f *diskDataFake) Usage(context.Context) (housekeeping.StorageUsage, error) {
	f.calls++
	return f.u, f.err
}

func TestDataDirIsReadOnceAndSummed(t *testing.T) {
	t.Parallel()
	f := &diskDataFake{u: housekeeping.StorageUsage{DiskTotal: 1000, DiskFree: 300, Parts: []housekeeping.StoragePart{{ID: "db", Bytes: 7}, {ID: "logs", Bytes: 3}, {ID: "odd", Bytes: -5}}}}
	d, err := dataDir(f)(t.Context())
	if err != nil || d != (diskuse.DataDir{Total: 1000, Free: 300, Bytes: 10}) || f.calls != 1 {
		t.Fatalf("%+v %v %d", d, err, f.calls)
	}
	f.err = errors.New("boom")
	if _, err := dataDir(f)(t.Context()); err == nil {
		t.Fatal("error lost")
	}
}
