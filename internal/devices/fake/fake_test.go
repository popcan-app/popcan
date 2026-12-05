package fake_test

import (
	"strings"
	"testing"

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
