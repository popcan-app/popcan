//go:build it

package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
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
		return Config{Socket: sock, Image: img, SidecarImage: sc, Network: "popcan-it", Uplink: "popcan-it-uplink"}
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
	d, _ := p.Get(ctx, "itboot")
	sc, _ := sidecar.NewClient(d.Endpoint, tok, nil)
	side := sc
	if uid := dc.Hello().UID; uid != nil {
		side = sc.WithPeer(*uid)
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
	if !dc.Hello().IsReady() {
		for ready := false; !ready; {
			select {
			case ev := <-dc.Events():
				ready = ev.Name == deviceapi.EventDeviceReady
			case <-ctx.Done():
				t.Fatal("no device.ready")
			}
		}
	}
	apps, err := dc.Apps(ctx, true)
	if err != nil || len(apps) == 0 {
		t.Fatalf("apps after ready: %d %v", len(apps), err)
	}
	t.Logf("apps: %d", len(apps))
	if _, err := dc.Launch(ctx, deviceapi.LaunchRequest{Display: disp.ID, Package: "org.chromium.chrome", URL: "about:blank"}); err != nil {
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
		t.Fatalf("tap with wait on a Popcan display: %s", deviceapi.Code(err))
	}
	if _, err := dc.Tree(ctx, &disp.ID, true); err != nil {
		t.Fatal(err)
	}
	itScreen(ctx, t, side, dc, disp.ID)
	itFiles(ctx, t, side, dc)
	if ns, err := dc.NetState(ctx); err != nil {
		t.Errorf("net.state: %v", err)
	} else {
		t.Logf("net: %d routes, mitm %v, %d apps", len(ns.Routes), ns.Mitm != nil, len(ns.Apps))
	}
	if err := dc.RemoveDisplay(ctx, disp.ID); err != nil {
		t.Fatal(err)
	}
	_ = dc.Close()
	if err := p.Stop(ctx, "itboot"); err != nil {
		t.Fatal(err)
	}
	snap, err := p.CreateSnapshot(ctx, "itboot", "after first boot", nil)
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

func TestITStartAfterTheBinderMajorMoved(t *testing.T) {
	p := itProvider(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	proc := filepath.Join(t.TempDir(), "devices")
	if err := os.WriteFile(proc, []byte("Character devices:\n3999 binder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	earlier := New(func(ctx context.Context) Config {
		c := p.cfg(ctx)
		c.ProcDevices = proc
		return c
	}, nil)
	tok := strings.Repeat("b", 43)
	if _, err := earlier.Create(ctx, devices.Spec{ID: "itbinder", Name: "IT binder", Kind: devices.Phone, SidecarToken: tok}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Delete(context.Background(), "itbinder") })
	if err := earlier.Start(ctx, "itbinder"); err != nil {
		t.Fatal(err)
	}
	if stale, err := p.Stale(ctx, "itbinder"); err != nil || !stale {
		t.Fatal("a phone that runs with a wrong binder number", stale, err)
	}
	if err := p.Stop(ctx, "itbinder"); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "itbinder"); err != nil {
		t.Fatal(err)
	}
	if stale, err := p.Stale(ctx, "itbinder"); err != nil || stale {
		t.Fatal("the phone was not made again", stale, err)
	}
	for {
		if d, err := p.Get(ctx, "itbinder"); err == nil && d.Endpoint != "" {
			c, err := sidecar.NewClient(d.Endpoint, tok, nil)
			if err != nil {
				t.Fatal(err)
			}
			if h, err := c.Health(ctx); err == nil && h.Device {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("device never answered on @popcan.device")
		case <-time.After(2 * time.Second):
		}
	}
}

func itScreen(ctx context.Context, t *testing.T, sc *sidecar.Client, dc *deviceapi.Client, display int) {
	t.Helper()
	if !slices.Contains(dc.Hello().Features, "screen") {
		t.Log("no screen feature")
		return
	}
	conn, err := sc.Socket(ctx, "screen")
	if err != nil {
		t.Fatalf("screen socket: %v", err)
	}
	scr, err := deviceapi.OpenScreen(ctx, conn, deviceapi.ScreenRequest{Display: display, MaxSize: 720, MaxFPS: 30}, deviceapi.ScreenOptions{})
	if err != nil {
		t.Fatalf("open screen: %v", err)
	}
	defer scr.Close()
	_ = dc.Swipe(ctx, deviceapi.Swipe{Display: display, X1: 360, Y1: 1000, X2: 360, Y2: 300, MS: 300})
	fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	frames, keys := 0, 0
	for frames < 10 {
		au, err := scr.Next(fctx)
		if err != nil {
			break
		}
		frames++
		if au.Keyframe {
			keys++
		}
	}
	t.Logf("screen: header %+v, %d access units, %d keyframes", scr.Header(), frames, keys)
	if frames == 0 || keys == 0 {
		t.Errorf("screen stream gave %d access units, %d keyframes", frames, keys)
	}
}

func itFiles(ctx context.Context, t *testing.T, sc *sidecar.Client, dc *deviceapi.Client) {
	t.Helper()
	if !slices.Contains(dc.Hello().Features, "files") {
		t.Log("no files feature")
		return
	}
	body := make([]byte, 300<<10)
	_, _ = rand.Read(body)
	conn, err := sc.Socket(ctx, "files")
	if err != nil {
		t.Fatalf("files socket: %v", err)
	}
	w, err := deviceapi.WriteFile(ctx, conn, deviceapi.FileWrite{Path: "/Download/popcan-it/blob.bin", Size: int64(len(body))}, bytes.NewReader(body))
	_ = conn.Close()
	if err != nil || w.Size != int64(len(body)) {
		t.Fatalf("write %+v: %v", w, err)
	}
	l, err := dc.Files(ctx, "/Download/popcan-it", 0, 100)
	if err != nil || len(l.Entries) != 1 || l.Entries[0].Size != int64(len(body)) {
		t.Fatalf("list %+v: %v", l, err)
	}
	conn, err = sc.Socket(ctx, "files")
	if err != nil {
		t.Fatal(err)
	}
	_, r, err := deviceapi.ReadFile(ctx, conn, deviceapi.FileRead{Path: "/Download/popcan-it/blob.bin", Size: int64(len(body))})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	got, err := io.ReadAll(r)
	_ = conn.Close()
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("read back %d bytes: %v", len(got), err)
	}
	if _, err := dc.DeleteFile(ctx, "/Download/popcan-it", true); err != nil {
		t.Errorf("delete: %v", err)
	}
	if _, err := dc.Files(ctx, "/Android/data", 0, 10); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Errorf("Android/data listing: %v", err)
	}
	t.Logf("files: wrote, listed, read back and deleted %d bytes", len(body))
}
