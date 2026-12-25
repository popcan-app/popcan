package fake_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/traffic"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/devicestest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/sidecar"
)

func TestConformance(t *testing.T) {
	devicestest.Run(t, func(t *testing.T) devices.Provider {
		p := fake.New(nil)
		t.Cleanup(func() { _ = p.Close() })
		return p
	})
}

func TestImagesAndUsage(t *testing.T) {
	p := fake.New(nil)
	defer p.Close()
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dev1", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("z", 40)}); err != nil {
		t.Fatal(err)
	}
	p.PublishImage(fake.DefaultImage, "sha256:fake0002", false)
	for _, tc := range []struct {
		name      string
		ref       string
		wantTo    string
		changed   bool
		startFail bool
	}{
		{"broken new image", "", "sha256:fake0002", true, true},
		{"roll back by id", fake.DefaultImageID, fake.DefaultImageID, true, false},
		{"unknown ref", "nosuch", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch, err := p.UpdateImage(ctx, "dev1", tc.ref)
			if tc.wantTo == "" {
				if err == nil {
					t.Fatal("unknown ref accepted")
				}
				return
			}
			if err != nil || ch.To != tc.wantTo || ch.Changed != tc.changed {
				t.Fatalf("%+v %v", ch, err)
			}
			err = p.Start(ctx, "dev1")
			if (err != nil) != tc.startFail {
				t.Fatalf("start: %v", err)
			}
			_ = p.Stop(ctx, "dev1")
		})
	}
	p.SetDataUsage("dev1", 42)
	if n, err := p.DataUsage(ctx, "dev1"); n != 42 || err != nil {
		t.Fatal(n, err)
	}
}

func TestDevicesTrustTheirCAFromTheNextStart(t *testing.T) {
	p := fake.New(nil)
	defer p.Close()
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dev1", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("z", 40)}); err != nil {
		t.Fatal(err)
	}
	cert, _, err := traffic.NewCA("Popcan device dev1", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	p.SetCA(func(context.Context, string) []byte { return cert })
	for range 2 {
		if err := p.Start(ctx, "dev1"); err != nil {
			t.Fatal(err)
		}
		cas := p.Device("dev1").State().CAs
		want, _ := deviceapitest.BootCA(cert)
		if len(cas) != 1 || cas[0] != want {
			t.Fatalf("%+v", cas)
		}
		_ = p.Stop(ctx, "dev1")
	}
}

func TestSidecarServesTheFakeDevice(t *testing.T) {
	p := fake.New(nil)
	defer p.Close()
	tok := strings.Repeat("z", 40)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "dev1", Name: "Phone", Kind: devices.Tablet, SidecarToken: tok}); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "dev1"); err != nil {
		t.Fatal(err)
	}
	d, _ := p.Get(ctx, "dev1")
	c, err := sidecar.NewClient(d.Endpoint, tok, nil)
	if err != nil {
		t.Fatal(err)
	}
	dc, err := c.Dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := dc.Displays(ctx)
	if err != nil || ds[0].Width != 1600 {
		t.Fatal(ds, err)
	}
	if err := dc.Uninstall(ctx, "com.example.notes", false); err != nil {
		t.Fatal(err)
	}
	_ = dc.Close()
	if err := p.Stop(ctx, "dev1"); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "dev1"); err != nil {
		t.Fatal(err)
	}
	if pk := p.Device("dev1").State().Packages; len(pk) != 0 {
		t.Fatal("state not kept across restarts", pk)
	}
}

func TestDiskUsage(t *testing.T) {
	p := fake.New(nil)
	t.Cleanup(func() { _ = p.Close() })
	ctx := t.Context()
	for _, id := range []string{"devb", "deva"} {
		if _, err := p.Create(ctx, devices.Spec{ID: id, Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("z", 40)}); err != nil {
			t.Fatal(err)
		}
	}
	p.SetDataUsage("deva", 100)
	if _, err := p.CreateSnapshot(ctx, "deva", "one", nil); err != nil {
		t.Fatal(err)
	}
	p.SetImageUsage([]devices.ImageDisk{{Role: devices.ImageDevice, Bytes: 7}})
	u, err := p.DiskUsage(ctx, "devb")
	if err != nil || !u.Valid() {
		t.Fatalf("%+v %v", u, err)
	}
	if len(u.Devices) != 2 || u.Devices[0] != (devices.DeviceDisk{ID: "deva", Data: 100, Snapshots: 100}) || u.Devices[1].ID != "devb" || u.ImageBytes() != 7 {
		t.Fatalf("%+v", u)
	}
}

func TestDiskUsageListsTheAskedDevice(t *testing.T) {
	p := fake.New(nil)
	t.Cleanup(func() { _ = p.Close() })
	ctx := t.Context()
	for i := range devices.MaxDiskDevices {
		id := fmt.Sprintf("d%03d", i)
		if _, err := p.Create(ctx, devices.Spec{ID: id, Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("z", 40)}); err != nil {
			t.Fatal(err)
		}
	}
	keep := fmt.Sprintf("d%03d", devices.MaxDiskDevices-1)
	u, err := p.DiskUsage(ctx, keep)
	if err != nil || !u.Valid() || u.MoreDevices != 0 || len(u.Devices) != devices.MaxDiskDevices || u.Devices[len(u.Devices)-1].ID != keep {
		t.Fatalf("%d %d %v %v", len(u.Devices), u.MoreDevices, u.Valid(), err)
	}
}
