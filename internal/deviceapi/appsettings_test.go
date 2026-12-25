package deviceapi_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func settingsClient(t *testing.T) (*deviceapi.Client, *deviceapitest.Server) {
	t.Helper()
	st := deviceapitest.Default()
	st.Features = append(st.Features, deviceapi.FeatureAppPermissions, deviceapi.FeatureAppEnabled, deviceapi.FeatureAppSizes, deviceapi.FeatureAppAccess)
	srv := deviceapitest.New(st)
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, srv
}

func TestAppSettingsAgainstFake(t *testing.T) {
	c, srv := settingsClient(t)
	ctx := t.Context()
	const pkg = "com.example.notes"
	p, err := c.AppPermissions(ctx, pkg, 0)
	if err != nil || len(p.Permissions) != 3 || p.Permissions[0].Group != "camera" {
		t.Fatal(p, err)
	}
	if p, err = c.SetAppPermission(ctx, pkg, 0, "camera", "deny"); err != nil || p.Permissions[0].Level != "deny" {
		t.Fatal(p, err)
	}
	if _, err := c.SetAppPermission(ctx, pkg, 0, "notifications", "use"); deviceapi.Code(err) != "bad_params" {
		t.Fatal("level outside levels", err)
	}
	if _, err := c.SetAppPermission(ctx, pkg, 0, "location", "deny"); deviceapi.Code(err) != "rejected" {
		t.Fatal("fixed group", err)
	}
	if _, err := c.SetAppPermission(ctx, deviceapitest.SystemApp, 0, "camera", "deny"); deviceapi.Code(err) != "rejected" {
		t.Fatal("system app", err)
	}
	for _, bad := range [][3]string{{"../x", "camera", "deny"}, {pkg, "body", "deny"}, {pkg, "camera", "always"}} {
		if _, err := c.SetAppPermission(ctx, bad[0], 0, bad[1], bad[2]); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
	if err := c.SetAppEnabled(ctx, pkg, false); err != nil || srv.State().Packages[0].Enabled {
		t.Fatal(err)
	}
	if err := c.SetAppEnabled(ctx, deviceapitest.SystemApp, false); deviceapi.Code(err) != "rejected" {
		t.Fatal(err)
	}
	sz, err := c.AppSize(ctx, pkg, 0)
	if err != nil || sz.App == 0 {
		t.Fatal(sz, err)
	}
	if _, err := c.AppSize(ctx, "com.example.missing", 0); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
	a, err := c.AppAccess(ctx, pkg, 0)
	if err != nil || a.Battery != "optimized" || len(a.VerifiedDomains) != 1 {
		t.Fatal(a, err)
	}
	on := true
	if a, err = c.SetAppAccess(ctx, pkg, 0, deviceapi.AppAccessSet{Battery: "restricted", Overlay: &on}); err != nil || a.Battery != "restricted" || !a.Overlay {
		t.Fatal(a, err)
	}
	if _, err := c.SetAppAccess(ctx, pkg, 0, deviceapi.AppAccessSet{InstallUnknown: &on}); deviceapi.Code(err) != "rejected" {
		t.Fatal("not requested", err)
	}
	if _, err := c.SetAppAccess(ctx, pkg, 0, deviceapi.AppAccessSet{}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal("empty change", err)
	}
	if _, err := c.SetAppAccess(ctx, pkg, 0, deviceapi.AppAccessSet{Battery: "turbo"}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestCleanPermissionsHostile(t *testing.T) {
	var p deviceapi.AppPermissions
	_ = json.Unmarshal([]byte(`{"package":"com.example.a","permissions":[
		{"group":"camera","level":"allow","levels":["deny","allow","root"]},
		{"group":"camera","level":"deny","levels":["deny"]},
		{"group":"body","level":"allow","levels":["allow"]},
		{"group":"sms","level":"sudo","levels":["allow"]},
		{"group":"contacts","level":"ask","levels":["ask"]}],
		"notRequested":["mic","camera","\u202e","mic"]}`), &p)
	out, err := deviceapi.CleanPermissions(p, "com.example.a")
	if err != nil || len(out.Permissions) != 2 || out.Permissions[0].Group != "contacts" || out.Permissions[1].Group != "camera" {
		t.Fatal(out, err)
	}
	if strings.Join(out.Permissions[1].Levels, ",") != "allow,deny" || strings.Join(out.NotRequested, ",") != "mic" {
		t.Fatal(out)
	}
	if _, err := deviceapi.CleanPermissions(p, "com.example.b"); !errors.Is(err, deviceapi.ErrProtocol) {
		t.Fatal("other package", err)
	}
}

func TestCleanAccessHostile(t *testing.T) {
	a := deviceapi.AppAccess{Package: "com.example.a", Battery: "optimized", VerifiedDomains: []string{"ok.example.com", "<script>", "\u202eevil.example", strings.Repeat("a", 300)}}
	for range 100 {
		a.VerifiedDomains = append(a.VerifiedDomains, "x.example.com")
	}
	out, err := deviceapi.CleanAccess(a, "com.example.a")
	if err != nil || out.VerifiedDomains[0] != "ok.example.com" || len(out.VerifiedDomains) > 64 {
		t.Fatal(len(out.VerifiedDomains), err)
	}
	for _, bad := range []deviceapi.AppAccess{{Package: "com.example.a", Battery: "max"}, {Package: "com.example.b", Battery: "optimized"}} {
		if _, err := deviceapi.CleanAccess(bad, "com.example.a"); !errors.Is(err, deviceapi.ErrProtocol) {
			t.Fatal(bad, err)
		}
	}
}

func FuzzCleanAppSettings(f *testing.F) {
	f.Add([]byte(`{"package":"com.example.a","permissions":[{"group":"camera","level":"allow","levels":["allow"]}],"battery":"optimized","verifiedDomains":["a.example"]}`))
	f.Add([]byte(`{`))
	f.Fuzz(func(t *testing.T, b []byte) {
		var p deviceapi.AppPermissions
		if json.Unmarshal(b, &p) == nil {
			if out, err := deviceapi.CleanPermissions(p, "com.example.a"); err == nil && len(out.Permissions) > len(deviceapi.PermissionGroups) {
				t.Fatal(len(out.Permissions))
			}
		}
		var a deviceapi.AppAccess
		if json.Unmarshal(b, &a) == nil {
			_, _ = deviceapi.CleanAccess(a, "com.example.a")
		}
	})
}

func TestPermissionPolicyAgainstFake(t *testing.T) {
	c, srv := settingsClient(t)
	ctx := t.Context()
	if _, err := c.PermissionPolicyVersion(ctx); deviceapi.Code(err) != "unknown_method" {
		t.Fatal("without feature", err)
	}
	if _, err := c.SetAppPermission(ctx, "com.example.notes", 0, "camera", "default"); deviceapi.Code(err) != "bad_params" {
		t.Fatal("default without feature", err)
	}
	srv.Update(func(st *deviceapitest.State) { st.Features = append(st.Features, deviceapi.FeaturePermissionPolicy) })
	if v, err := c.PermissionPolicyVersion(ctx); err != nil || v != "" {
		t.Fatal(v, err)
	}
	no := false
	p := deviceapi.PermissionPolicy{
		Version: "v1", Mode: deviceapi.PolicyAll, Special: []string{"battery"}, Apps: map[string]map[string]string{"com.example.notes": {"camera": "deny"}},
		Access: map[string]deviceapi.AccessChoice{"com.example.notes": {ExactAlarm: &no, Battery: "restricted"}},
	}
	if v, err := c.SetPermissionPolicy(ctx, p); err != nil || v != "v1" || srv.State().Policy.Apps["com.example.notes"]["camera"] != "deny" || srv.State().Policy.Access["com.example.notes"].Battery != "restricted" {
		t.Fatal(v, err)
	}
	if v, err := c.PermissionPolicyVersion(ctx); err != nil || v != "v1" {
		t.Fatal(v, err)
	}
	if out, err := c.SetAppPermission(ctx, "com.example.notes", 0, "camera", "default"); err != nil || out.Permissions[0].Origin != "popcan" {
		t.Fatal(out, err)
	}
	for _, bad := range []deviceapi.PermissionPolicy{
		{Version: "v", Mode: "some"},
		{Version: strings.Repeat("v", 300), Mode: "all"},
		{Version: "v", Mode: "all", Special: []string{"overlay"}},
		{Version: "v", Mode: "all", Exclude: []string{"body"}},
		{Version: "v", Mode: "all", Apps: map[string]map[string]string{"../x": {"camera": "deny"}}},
		{Version: "v", Mode: "all", Apps: map[string]map[string]string{"com.example.a": {"camera": "default"}}},
		{Version: "v", Mode: "all", Access: map[string]deviceapi.AccessChoice{"com.example.a": {Battery: "always"}}},
		{Version: "v", Mode: "all", Access: map[string]deviceapi.AccessChoice{"../x": {}}},
		{Version: "v", Mode: "none"},
	} {
		if _, err := c.SetPermissionPolicy(ctx, bad); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Fatal(bad.Mode, err)
		}
	}
}

func TestCleanPermissionsOrigin(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		refused  bool
	}{{"popcan", "popcan", false}, {"owner", "owner", true}, {"app", "app", false}, {"root", "", true}, {"", "", false}} {
		p := deviceapi.AppPermissions{Package: "com.example.a", Permissions: []deviceapi.PermissionLevel{{Group: "sensors", Level: "allow", Levels: []string{"allow", "deny"}, Origin: tc.in, Refused: tc.refused}}}
		out, err := deviceapi.CleanPermissions(p, "com.example.a")
		if err != nil || len(out.Permissions) != 1 || out.Permissions[0].Origin != tc.want || out.Permissions[0].Refused != tc.refused {
			t.Fatal(tc, out, err)
		}
	}
}
