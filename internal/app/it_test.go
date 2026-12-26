//go:build it

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/appdataapi"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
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

func (s *itServer) start(t *testing.T, out *fleet.Device) {
	t.Helper()
	if err := s.a.Fleet.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if out != nil {
		s.ok(t, http.MethodGet, "/api/v1/device", "", out)
	}
}

func eventually(t *testing.T, what string, limit time.Duration, f func() bool) {
	t.Helper()
	for wait, end := 100*time.Millisecond, time.Now().Add(limit); time.Now().Before(end); wait = min(2*wait, 2*time.Second) {
		if f() {
			return
		}
		time.Sleep(wait)
	}
	t.Fatalf("timed out: %s", what)
}

func (s *itServer) awake(t *testing.T) {
	t.Helper()
	eventually(t, "device ready", 10*time.Minute, func() bool {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		ready := false
		_ = s.a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
			st, err := c.State(ctx)
			ready = err == nil && (st.Ready == nil || *st.Ready)
			return err
		})
		return ready
	})
	from := time.Now()
	eventually(t, "the phone's shared storage", time.Minute, func() bool {
		code, _ := s.do(t, http.MethodPut, "/api/v1/files/content?path=%2FDownload%2Fpopcan-it&overwrite=true", []byte("x"), nil)
		return code == http.StatusOK
	})
	s.ok(t, http.MethodDelete, "/api/v1/files?path=%2FDownload%2Fpopcan-it", "", nil)
	t.Log("shared storage answered after", time.Since(from).Round(time.Second))
}

// leaveNoPhone removes the phone after the test: the next server has another token for its sidecar.
func leaveNoPhone(t *testing.T, a *App) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		_ = a.Fleet.Stop(ctx)
		p := docker.New(func(context.Context) docker.Config {
			return docker.Config{Socket: os.Getenv("POPCAN_IT_DOCKER_SOCKET")}
		}, nil)
		if err := p.Delete(ctx, fleet.PhoneID); err != nil && !errors.Is(err, devices.ErrNotFound) {
			t.Error("the phone stays for the next test", err)
		}
	})
}

// itBackups runs restic as root, as this test is too. Docker, the engine of these tests alone, gives the rights of a
// container to no other user, so there restic as the user Podman runs it as cannot read the phone.
func itBackups(t *testing.T, image string) engine.Engine {
	t.Helper()
	if os.Getuid() != 0 {
		t.Fatal("the backups of this test belong to root; run scripts/it-phone.sh")
	}
	sock := strings.TrimPrefix(os.Getenv("POPCAN_IT_DOCKER_SOCKET"), "unix://")
	proxy := httptest.NewServer(&httputil.ReverseProxy{
		FlushInterval: -1,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}},
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host = "http", "docker"
			if !strings.HasSuffix(p.In.URL.Path, "/containers/create") {
				return
			}
			var c map[string]any
			if err := json.NewDecoder(p.In.Body).Decode(&c); err != nil {
				t.Error(err)
				return
			}
			host := c["HostConfig"].(map[string]any)
			caps, _ := host["CapAdd"].([]any)
			c["User"], host["CapAdd"] = "0:0", append(caps, "DAC_OVERRIDE")
			b, _ := json.Marshal(c)
			p.Out.Body, p.Out.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
		},
	})
	t.Cleanup(proxy.Close)
	return restic.New(docker.NewBackups("it-phone", func(context.Context) docker.Config {
		return docker.Config{Socket: proxy.URL, SidecarImage: image, Log: slog.Default()}
	}))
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
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger(), WithScripts(runnertest.New(t)), WithBackupEngine(itBackups(t, sidecarImage)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	waitSkills(t, a)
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
		"docker.socket":         os.Getenv("POPCAN_IT_DOCKER_SOCKET"),
	} {
		if v != "" {
			s.ok(t, http.MethodPut, "/api/v1/settings/"+k, `{"value":`+strconv.Quote(v)+`}`, nil)
		}
	}
	var d fleet.Device
	leaveNoPhone(t, a)
	s.start(t, &d)
	dev := "/api/v1/device"
	s.awake(t)

	t.Run("files", func(t *testing.T) {
		var pic bytes.Buffer
		_ = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 600, 300)))
		base := "/api/v1/files"
		if code, b := s.do(t, http.MethodPut, base+"/content?path=%2FPictures%2Fwide.png", pic.Bytes(), nil); code != http.StatusOK {
			t.Fatalf("upload: %d %s", code, b)
		}
		if code, b := s.do(t, http.MethodGet, base+"/thumbnail?path=%2FPictures%2Fwide.png", nil, nil); code != http.StatusOK || !strings.HasPrefix(b, "\xff\xd8") {
			t.Fatalf("thumbnail: %d", code)
		}
		if code, b := s.do(t, http.MethodGet, base+"/archive?path=%2FPictures", nil, nil); code != http.StatusOK || !strings.HasPrefix(b, "PK") {
			t.Fatalf("archive: %d", code)
		}
		var u filesapi.Usage
		s.ok(t, http.MethodGet, base+"/usage", "", &u)
		if !u.Known || u.Used <= 0 || u.Total <= u.Used {
			t.Fatalf("usage %+v", u)
		}
		var r filesapi.TransferResult
		s.ok(t, http.MethodPost, base+"/transfer", `{"mode":"copy","paths":["/Pictures"],"toFolder":"/Download"}`, &r)
		if len(r.Done) != 1 || len(r.Failed) != 0 {
			t.Fatalf("files transfer %+v", r)
		}
	})

	t.Run("install", func(t *testing.T) {
		if code, b := s.do(t, http.MethodPut, "/api/v1/files/content?path=%2Fprobe.apk", apk, nil); code != http.StatusOK {
			t.Fatalf("upload: %d %s", code, b)
		}
		s.installFrom(t, "/probe.apk", probe)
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
			eventually(t, "camera is "+want+", also after the phone applied the policy", 30*time.Second, func() bool {
				s.ok(t, http.MethodGet, app+"/permissions", "", &p)
				return level(p, "camera") == want
			})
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
		if err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
			_, err := c.Launch(ctx, deviceapi.LaunchRequest{Package: probe, Activity: probe + ".WebActivity"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the app wrote a database", 2*time.Minute, func() bool {
			var dbs []deviceapi.AppDatabase
			_ = a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
				var err error
				dbs, err = c.AppDatabasesUser(ctx, probe, 0)
				return err
			})
			return len(dbs) > 0
		})
		var got appdataapi.PhoneData
		s.ok(t, http.MethodGet, "/api/v1/apps-data", "", &got)
		if !slices.ContainsFunc(got.Apps, func(app appdataapi.App) bool { return app.Package == probe && len(app.Databases) > 0 }) {
			t.Fatalf("live apps-data %+v", got)
		}
	})

	t.Run("calendar", func(t *testing.T) {
		start := time.Now().Add(24 * time.Hour).Truncate(time.Hour)
		if err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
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
		var phone calendar.PhoneCalendars
		s.ok(t, http.MethodGet, "/api/v1/calendar-phone", "", &phone)
		if phone.Gap != "" || !slices.ContainsFunc(phone.Calendars, func(c calendar.PhoneCalendar) bool { return c.Name == "IT" && c.Gap == "" }) {
			t.Fatalf("%+v", phone)
		}
		var rg calendar.CalendarRange
		q := url.Values{"from": {strconv.FormatInt(start.Add(-time.Hour).Unix(), 10)}, "to": {strconv.FormatInt(start.Add(2*time.Hour).Unix(), 10)}}
		s.ok(t, http.MethodGet, "/api/v1/calendar?"+q.Encode(), "", &rg)
		i := slices.IndexFunc(rg.Events, func(e calendar.CalendarEventItem) bool { return e.Title == "Dentist" })
		if i < 0 || rg.Events[i].Start != start.Unix() || !rg.Events[i].OnDevice {
			t.Fatalf("sync %+v range %+v", sync, rg)
		}
		s.ok(t, http.MethodPost, "/api/v1/calendar/"+rg.Events[i].EventID+"/open", "", nil)
	})

	t.Run("backup and restore", func(t *testing.T) {
		marker := "/api/v1/files/content?path=%2FDownload%2Fmarker.txt"
		if code, b := s.do(t, http.MethodPut, marker, []byte("before"), nil); code != http.StatusOK {
			t.Fatalf("marker: %d %s", code, b)
		}
		s.ok(t, http.MethodGet, "/api/v1/files?path=%2FDownload", "", nil)
		if err := s.a.Surfaces.Own.EnsureKey(t.Context()); err != nil {
			t.Fatal(err)
		}
		b, err := s.a.Surfaces.Own.CreateWeekly(t.Context())
		if err != nil || b.Status != "done" {
			t.Fatalf("copy %+v %v", b, err)
		}
		if err := s.a.Fleet.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		var l filesapi.Listing
		s.ok(t, http.MethodGet, "/api/v1/files?path=%2FDownload", "", &l)
		if !l.Cached {
			t.Errorf("a stopped device's listing is not marked cached: %+v", l)
		}
		s.start(t, nil)
		s.awake(t)
		s.ok(t, http.MethodDelete, "/api/v1/files?path=%2FDownload%2Fmarker.txt", "", nil)
		if _, err := s.a.Surfaces.Own.RestorePhone(t.Context(), b.ID, ""); err != nil {
			t.Fatal(err)
		}
		var st backup.BackupStatus
		eventually(t, "restore finished", 10*time.Minute, func() bool {
			st = backup.BackupStatus{}
			s.ok(t, http.MethodGet, "/api/v1/backups-status", "", &st)
			return st.Restoring == nil && st.LastRestore != nil
		})
		if st.LastRestore.Error != "" {
			t.Fatalf("restore %+v", st.LastRestore)
		}
		s.awake(t)
		if code, body := s.do(t, http.MethodGet, marker, nil, nil); code != http.StatusOK || body != "before" {
			t.Fatalf("marker after the restore: %d %q", code, body)
		}
	})
}
