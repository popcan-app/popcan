//go:build it

package docker

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/devicestest"
	"github.com/popcan-app/popcan/internal/sidecar"
)

func itProvider(t *testing.T) *Provider {
	t.Helper()
	sc := os.Getenv("POPCAN_IT_SIDECAR_IMAGE")
	if sc == "" {
		t.Skip("POPCAN_IT_SIDECAR_IMAGE is not set (build images/popcan/Dockerfile first)")
	}
	img := os.Getenv("POPCAN_IT_DEVICE_IMAGE")
	if img == "" {
		img = "ghcr.io/popcan-app/device:16"
	}
	sock := os.Getenv("POPCAN_IT_DOCKER_SOCKET")
	return New(func(context.Context) Config {
		return Config{Socket: sock, Image: img, SidecarImage: sc, Network: "popcan-it"}
	}, nil)
}

func TestITConformance(t *testing.T) {
	p := itProvider(t)
	devicestest.RunWith(t, func(*testing.T) devices.Provider { return p }, devicestest.Options{Timeout: 10 * time.Minute, Prefix: "it"})
}

func TestITBootAndDrive(t *testing.T) {
	p := itProvider(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	tok := strings.Repeat("i", 43)
	if _, err := p.Create(ctx, devices.Spec{ID: "itboot", Name: "IT boot", Kind: devices.Phone, SidecarToken: tok, Identity: map[string]string{"model": "IT Phone"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Delete(context.Background(), "itboot") })
	if err := p.Start(ctx, "itboot"); err != nil {
		t.Fatal(err)
	}
	var dc *deviceapi.Client
	for dc == nil {
		d, err := p.Get(ctx, "itboot")
		if err == nil && d.Endpoint != "" {
			c, err := sidecar.NewClient(d.Endpoint, tok, nil)
			if err != nil {
				t.Fatal(err)
			}
			if h, err := c.Health(ctx); err == nil && h.Device {
				if dc, err = c.Dial(ctx); err != nil {
					t.Fatal(err)
				}
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("device never answered on @popcan.device")
		case <-time.After(2 * time.Second):
		}
	}
	defer dc.Close()
	t.Logf("features: %v", dc.Hello().Features)
	if uid := dc.Hello().UID; uid != nil {
		d, _ := p.Get(ctx, "itboot")
		sc, _ := sidecar.NewClient(d.Endpoint, tok, nil)
		h, err := sc.Health(ctx)
		if err != nil || h.PeerUID == nil || *h.PeerUID != *uid {
			t.Fatalf("peer uid %v, hello uid %d: %v", h.PeerUID, *uid, err)
		}
		pinned, err := sc.WithPeer(*uid).Dial(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_ = pinned.Close()
		if _, err := sc.WithPeer(*uid + 1).Dial(ctx); !errors.Is(err, sidecar.ErrPeer) {
			t.Fatalf("wrong pin: %v", err)
		}
		u, _ := url.Parse(d.Endpoint)
		port, _ := strconv.Atoi(u.Port())
		iso, err := dc.IsolationSet(ctx, []int{port}, nil)
		if err != nil || !iso.Applied || !slices.Contains(iso.Ports, port) {
			t.Fatalf("isolation %+v: %v", iso, err)
		}
		t.Logf("pinned uid %d, isolated port %d", *uid, port)
	}
	disp, err := dc.CreateDisplay(ctx, deviceapi.DisplaySpec{Width: 720, Height: 1280, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	var apps []deviceapi.App
	for {
		apps, err = dc.Apps(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(apps) > 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("no apps after boot")
		case <-time.After(3 * time.Second):
		}
	}
	launch := ""
	for _, a := range apps {
		if a.Activity != "" && (launch == "" || a.Package == "com.android.settings") {
			launch = a.Package
		}
	}
	t.Logf("apps: %d, launching %q", len(apps), launch)
	if launch == "" {
		launch = "com.android.settings"
	}
	if _, err := dc.Launch(ctx, deviceapi.LaunchRequest{Display: disp.ID, Package: launch}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	f, err := dc.Screenshot(ctx, disp.ID, 640)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := deviceapi.ToJPEG(f.PNG, 70); err != nil {
		t.Fatal(err)
	}
	if _, err := dc.Screenshot(ctx, 0, 640); err != nil {
		t.Logf("display 0 screenshot: %s (D-11)", deviceapi.Code(err))
	}
	if err := dc.Tap(ctx, disp.ID, 360, 640, true); err != nil {
		t.Logf("tap with wait on a Popcan display: %s", deviceapi.Code(err))
		if err := dc.Tap(ctx, disp.ID, 360, 640, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := dc.Tree(ctx, &disp.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := dc.RemoveDisplay(ctx, disp.ID); err != nil {
		t.Fatal(err)
	}
	_ = dc.Close()
	if err := p.Stop(ctx, "itboot"); err != nil {
		t.Fatal(err)
	}
	snap, err := p.CreateSnapshot(ctx, "itboot", "after first boot")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.RestoreSnapshot(ctx, "itboot", snap.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "itboot"); err != nil {
		t.Fatal(err)
	}
}
