//go:build it

package appdata_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appdata"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/sidecar"
)

func TestITInstallLaunchCopy(t *testing.T) {
	sc := os.Getenv("POPCAN_IT_SIDECAR_IMAGE")
	apk := os.Getenv("POPCAN_IT_APK")
	if sc == "" || apk == "" {
		t.Skip("POPCAN_IT_SIDECAR_IMAGE and POPCAN_IT_APK are needed (an APK that keeps an SQLite database)")
	}
	img := os.Getenv("POPCAN_IT_DEVICE_IMAGE")
	if img == "" {
		img = "ghcr.io/popcan-app/device:16"
	}
	sock := os.Getenv("POPCAN_IT_DOCKER_SOCKET")
	p := docker.New(func(context.Context) docker.Config {
		return docker.Config{Socket: sock, Image: img, SidecarImage: sc, Network: "popcan-it", Uplink: "popcan-it-uplink"}
	}, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	tok := strings.Repeat("a", 43)
	if _, err := p.Create(ctx, devices.Spec{ID: "itdata", Name: "IT data", Kind: devices.Phone, SidecarToken: tok}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Delete(context.Background(), "itdata") })
	if err := p.Start(ctx, "itdata"); err != nil {
		t.Fatal(err)
	}
	side, dc := dial(ctx, t, p, tok)
	defer dc.Close()

	f, err := os.Open(apk)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := side.Upload(ctx, deviceapi.UploadHeader{ID: "itapk", Name: filepath.Base(apk), Size: st.Size()}, f); err != nil {
		t.Fatal(err)
	}
	job, err := dc.Install(ctx, deviceapi.InstallRequest{Uploads: []string{"itapk"}})
	if err != nil {
		t.Fatal(err)
	}
	if job == "" {
		job = "itapk"
	}
	pkg := waitInstalled(ctx, t, dc, job)

	if _, err := dc.Launch(ctx, deviceapi.LaunchRequest{Package: pkg}); err != nil {
		t.Fatal(err)
	}
	var dbs []deviceapi.AppDatabase
	for len(dbs) == 0 {
		if dbs, err = dc.AppDatabases(ctx, pkg); err != nil {
			t.Fatal(err)
		}
		if len(dbs) > 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("the app never wrote a database")
		case <-time.After(2 * time.Second):
		}
	}

	conn, err := side.Socket(ctx, "appdata")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	r, err := deviceapi.ExportAppData(ctx, conn, deviceapi.AppDataExport{Package: pkg, Parts: []string{"data", "user_de"}})
	if err != nil {
		t.Fatal(err)
	}
	store := appdata.New(appdata.Options{Dir: t.TempDir()})
	m, err := store.Refresh(ctx, "itdata", pkg, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Databases) == 0 || m.Bytes == 0 {
		t.Fatalf("copy has %d databases and %d bytes", len(m.Databases), m.Bytes)
	}
	t.Logf("copied %d databases, %d bytes, %d skipped", len(m.Databases), m.Bytes, m.Skipped)
}

func dial(ctx context.Context, t *testing.T, p *docker.Provider, tok string) (*sidecar.Client, *deviceapi.Client) {
	t.Helper()
	for {
		d, err := p.Get(ctx, "itdata")
		if err == nil && d.Endpoint != "" {
			c, err := sidecar.NewClient(d.Endpoint, tok, nil)
			if err != nil {
				t.Fatal(err)
			}
			if h, err := c.Health(ctx); err == nil && h.Device {
				dc, err := c.Dial(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if err := waitReady(ctx, dc); err == nil {
					return c, dc
				}
				dc.Close()
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("device never became ready")
		case <-time.After(2 * time.Second):
		}
	}
}

func waitReady(ctx context.Context, dc *deviceapi.Client) error {
	for {
		s, err := dc.State(ctx)
		if err != nil {
			return err
		}
		if s.Ready == nil || *s.Ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func waitInstalled(ctx context.Context, t *testing.T, dc *deviceapi.Client, job string) string {
	t.Helper()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("install did not finish")
		case ev, ok := <-dc.Events():
			if !ok {
				t.Fatal("events closed during install")
			}
			if ev.Name != "packages.installed" && ev.Name != "packages.failed" {
				continue
			}
			o, err := deviceapi.DecodePackageOutcome(ev.Data)
			if err != nil || o.ID != job {
				continue
			}
			if ev.Name == "packages.failed" {
				t.Fatalf("install failed: %s", o.Code)
			}
			return o.Package
		}
	}
}
