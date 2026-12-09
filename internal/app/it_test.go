//go:build it

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/appdataapi"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

const probe = "app.popcan.probe"

type itServer struct {
	a   *App
	url string
	tok string
}

func (s *itServer) do(t *testing.T, method, path string, body []byte, out any) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.url+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+s.tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil && res.StatusCode < 300 {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return res.StatusCode, string(b)
}

func (s *itServer) ok(t *testing.T, method, path, body string, out any) {
	t.Helper()
	var b []byte
	if body != "" {
		b = []byte(body)
	}
	if code, res := s.do(t, method, path, b, out); code >= 300 {
		t.Fatalf("%s %s: %d %s", method, path, code, res)
	}
}

func eventually(t *testing.T, what string, limit time.Duration, f func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(2 * time.Second) {
		if f() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

func (s *itServer) awake(t *testing.T, id string) {
	t.Helper()
	eventually(t, "device ready", 10*time.Minute, func() bool {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		ready := false
		_ = s.a.Fleet.Do(ctx, id, func(c *deviceapi.Client) error {
			st, err := c.State(ctx)
			ready = err == nil && (st.Ready == nil || *st.Ready)
			return err
		})
		return ready
	})
}

func TestITDeviceScreens(t *testing.T) {
	sidecarImage, apkPath := os.Getenv("POPCAN_IT_SIDECAR_IMAGE"), os.Getenv("POPCAN_IT_PROBE_APK")
	if sidecarImage == "" || apkPath == "" {
		t.Skip("POPCAN_IT_SIDECAR_IMAGE and POPCAN_IT_PROBE_APK (the device repository's probe app) are needed")
	}
	apk, err := os.ReadFile(apkPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	setup, err := a.Auth.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := a.Auth.Setup(ctx, setup, "Owner", "correct horse battery", "")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	s := &itServer{a: a, url: srv.URL, tok: tok}
	for k, v := range map[string]string{
		"devices.sidecarImage":  sidecarImage,
		"devices.image":         os.Getenv("POPCAN_IT_DEVICE_IMAGE"),
		"devices.network":       "popcan-it",
		"devices.uplinkNetwork": "popcan-it-uplink",
	} {
		if v != "" {
			s.ok(t, http.MethodPut, "/api/v1/settings/"+k, `{"value":`+strconv.Quote(v)+`}`, nil)
		}
	}
	var d fleet.Device
	s.ok(t, http.MethodPost, "/api/v1/devices", `{"name":"IT screens","kind":"phone","start":true}`, &d)
	dev := "/api/v1/devices/" + d.ID
	t.Cleanup(func() { _ = a.Fleet.Delete(context.Background(), d.ID) })
	s.awake(t, d.ID)

	t.Run("files", func(t *testing.T) {
		var pic bytes.Buffer
		_ = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 600, 300)))
		for _, vol := range []string{"shared", d.ID} {
			base := "/api/v1/devices/" + vol + "/files"
			if code, b := s.do(t, http.MethodPut, base+"/content?path=%2FPictures%2Fwide.png", pic.Bytes(), nil); code != http.StatusOK {
				t.Fatalf("%s upload: %d %s", vol, code, b)
			}
			if code, b := s.do(t, http.MethodGet, base+"/thumbnail?path=%2FPictures%2Fwide.png", nil, nil); code != http.StatusOK || !strings.HasPrefix(b, "\xff\xd8") {
				t.Fatalf("%s thumbnail: %d", vol, code)
			}
			if code, b := s.do(t, http.MethodGet, base+"/archive?path=%2FPictures", nil, nil); code != http.StatusOK || !strings.HasPrefix(b, "PK") {
				t.Fatalf("%s archive: %d", vol, code)
			}
			var u filesapi.Usage
			s.ok(t, http.MethodGet, base+"/usage", "", &u)
			if !u.Known || u.Used <= 0 || u.Total <= u.Used {
				t.Fatalf("%s usage %+v", vol, u)
			}
		}
		var r filesapi.TransferResult
		s.ok(t, http.MethodPost, "/api/v1/devices/shared/files/transfer", `{"mode":"copy","paths":["/Pictures"],"toDevice":"`+d.ID+`","toFolder":"/Download"}`, &r)
		if len(r.Done) != 1 || len(r.Failed) != 0 {
			t.Fatalf("shared to device %+v", r)
		}
	})

	t.Run("install", func(t *testing.T) {
		if code, b := s.do(t, http.MethodPut, "/api/v1/devices/shared/files/content?path=%2Fprobe.apk", apk, nil); code != http.StatusOK {
			t.Fatalf("upload: %d %s", code, b)
		}
		var up filesapi.InstallUpload
		s.ok(t, http.MethodPost, "/api/v1/devices/shared/files/install", `{"path":"/probe.apk","toDevice":"`+d.ID+`"}`, &up)
		var r devicesapi.InstallResult
		s.ok(t, http.MethodPost, dev+"/packages", `{"uploads":["`+up.Upload+`"]}`, &r)
		if !r.Installed || r.Package != probe {
			t.Fatalf("%+v", r)
		}
	})

	app := dev + "/apps/" + probe
	t.Run("app settings", func(t *testing.T) {
		level := func(p deviceapi.AppPermissions, group string) string {
			i := slices.IndexFunc(p.Permissions, func(l deviceapi.PermissionLevel) bool { return l.Group == group })
			if i < 0 {
				t.Fatalf("no %s group in %+v", group, p)
			}
			return p.Permissions[i].Level
		}
		var p deviceapi.AppPermissions
		for _, want := range []string{"deny", "use"} {
			s.ok(t, http.MethodPut, app+"/permissions/camera", `{"level":"`+want+`"}`, nil)
			s.ok(t, http.MethodGet, app+"/permissions", "", &p)
			if got := level(p, "camera"); got != want {
				t.Errorf("camera is %s, want %s", got, want)
			}
		}
		var size deviceapi.AppSize
		s.ok(t, http.MethodGet, app+"/size", "", &size)
		if size.App <= 0 {
			t.Errorf("size %+v", size)
		}
		var acc deviceapi.AppAccess
		s.ok(t, http.MethodPatch, app+"/access", `{"battery":"restricted","backgroundData":false,"overlay":true,"installUnknown":true}`, nil)
		s.ok(t, http.MethodGet, app+"/access", "", &acc)
		if acc.Battery != "restricted" || acc.BackgroundData || !acc.Overlay || !acc.InstallUnknown {
			t.Errorf("access %+v", acc)
		}
		enabled := func() bool {
			var pkgs []deviceapi.Package
			s.ok(t, http.MethodGet, dev+"/packages", "", &pkgs)
			i := slices.IndexFunc(pkgs, func(p deviceapi.Package) bool { return p.Package == probe })
			return i >= 0 && pkgs[i].Enabled
		}
		for _, want := range []bool{false, true} {
			s.ok(t, http.MethodPut, app+"/enabled", `{"enabled":`+strconv.FormatBool(want)+`}`, nil)
			if enabled() != want {
				t.Errorf("enabled is %v", !want)
			}
		}
	})

	t.Run("app data", func(t *testing.T) {
		if err := a.Fleet.Do(ctx, d.ID, func(c *deviceapi.Client) error {
			_, err := c.Launch(ctx, deviceapi.LaunchRequest{Package: probe, Activity: probe + ".WebActivity"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the app wrote a database", 2*time.Minute, func() bool {
			var dbs []deviceapi.AppDatabase
			_ = a.Fleet.Do(ctx, d.ID, func(c *deviceapi.Client) error {
				var err error
				dbs, err = c.AppDatabases(ctx, probe)
				return err
			})
			return len(dbs) > 0
		})
		var got appdataapi.App
		s.ok(t, http.MethodPost, "/api/v1/apps-data/"+d.ID+"/"+probe+"/copy", "", &got)
		if len(got.Databases) == 0 {
			t.Fatalf("copy %+v", got)
		}
	})

	t.Run("calendar", func(t *testing.T) {
		start := time.Now().Add(24 * time.Hour).Truncate(time.Hour)
		if err := a.Fleet.Do(ctx, d.ID, func(c *deviceapi.Client) error {
			if err := c.Call(ctx, "calendar.pushCalendars", map[string]any{"calendars": []any{map[string]any{"id": "it", "name": "IT", "color": "#336699"}}}, nil); err != nil {
				return err
			}
			return c.Call(ctx, "calendar.push", map[string]any{"events": []any{map[string]any{
				"id": "e1", "version": "1", "calendar": "it", "title": "Dentist", "start": start.UnixMilli(), "end": start.Add(time.Hour).UnixMilli(), "timezone": "UTC",
			}}}, nil)
		}); err != nil {
			t.Fatal(err)
		}
		var sync calendar.CalendarSyncResult
		s.ok(t, http.MethodPost, "/api/v1/calendar-sync", "", &sync)
		var rg calendar.CalendarRange
		q := url.Values{"from": {strconv.FormatInt(start.Add(-time.Hour).Unix(), 10)}, "to": {strconv.FormatInt(start.Add(2*time.Hour).Unix(), 10)}}
		s.ok(t, http.MethodGet, "/api/v1/calendar?"+q.Encode(), "", &rg)
		i := slices.IndexFunc(rg.Events, func(e calendar.CalendarEventItem) bool { return e.Title == "Dentist" })
		if i < 0 || rg.Events[i].Start != start.Unix() || rg.Events[i].Device != d.ID || !rg.Events[i].OnDevice {
			t.Fatalf("sync %+v range %+v", sync, rg)
		}
		open := "/api/v1/calendar/" + rg.Events[i].EventID + "/open"
		if os.Getenv("POPCAN_IT_CALENDAR") != "" {
			s.ok(t, http.MethodPost, open, "", nil)
		} else if code, b := s.do(t, http.MethodPost, open, nil, nil); code != http.StatusNotImplemented {
			t.Fatalf("open without a calendar app: %d %s", code, b)
		}
	})

	t.Run("backup and restore", func(t *testing.T) {
		marker := dev + "/files/content?path=%2FDownload%2Fmarker.txt"
		if code, b := s.do(t, http.MethodPut, marker, []byte("before"), nil); code != http.StatusOK {
			t.Fatalf("marker: %d %s", code, b)
		}
		s.ok(t, http.MethodGet, dev+"/files?path=%2FDownload", "", nil)
		s.ok(t, http.MethodPost, dev+"/stop", "", nil)
		var l filesapi.Listing
		s.ok(t, http.MethodGet, dev+"/files?path=%2FDownload", "", &l)
		if !l.Cached {
			t.Errorf("a stopped device's listing is not marked cached: %+v", l)
		}
		var b backup.BackupItem
		s.ok(t, http.MethodPost, "/api/v1/backups", "", &b)
		eventually(t, "backup done", 10*time.Minute, func() bool {
			s.ok(t, http.MethodGet, "/api/v1/backups/"+b.ID, "", &b)
			return b.Status != "running"
		})
		if b.Status != "done" || len(b.Devices) != 1 || b.Devices[0].Device != d.ID {
			t.Fatalf("backup %+v", b)
		}
		s.ok(t, http.MethodPost, dev+"/start", "", nil)
		s.awake(t, d.ID)
		s.ok(t, http.MethodDelete, dev+"/files?path=%2FDownload%2Fmarker.txt", "", nil)
		s.ok(t, http.MethodPost, "/api/v1/backups/"+b.ID+"/restore", `{"device":"`+d.ID+`"}`, nil)
		var st backup.BackupStatus
		eventually(t, "restore finished", 10*time.Minute, func() bool {
			st = backup.BackupStatus{}
			s.ok(t, http.MethodGet, "/api/v1/backups-status", "", &st)
			return st.Restoring == nil && st.LastRestore != nil
		})
		if st.LastRestore.Error != "" || st.LastRestore.Device != d.ID {
			t.Fatalf("restore %+v", st.LastRestore)
		}
		s.awake(t, d.ID)
		if code, body := s.do(t, http.MethodGet, marker, nil, nil); code != http.StatusOK || body != "before" {
			t.Fatalf("marker after the restore: %d %q", code, body)
		}
	})
}
