package devicesapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestAppSettings(t *testing.T) {
	e := newEnv(t)
	withFeatures(e, deviceapi.FeatureAppPermissions, deviceapi.FeatureAppEnabled, deviceapi.FeatureAppSizes, deviceapi.FeatureAppAccess)
	id := e.running()
	e.connected(id)
	base := "/api/v1/devices/" + id + "/apps/com.example.notes"
	var p deviceapi.AppPermissions
	e.json(http.MethodGet, base+"/permissions", "", http.StatusOK, &p)
	if len(p.Permissions) != 3 {
		t.Fatalf("permissions %+v", p)
	}
	e.json(http.MethodPut, base+"/permissions/camera", `{"level":"deny"}`, http.StatusOK, &p)
	if p.Permissions[0].Level != "deny" {
		t.Fatalf("after set %+v", p)
	}
	e.json(http.MethodPut, base+"/permissions/notifications", `{"level":"use"}`, http.StatusBadRequest, nil)
	e.json(http.MethodPut, base+"/permissions/location", `{"level":"deny"}`, http.StatusConflict, nil)
	e.json(http.MethodPut, base+"/permissions/body", `{"level":"deny"}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPut, base+"/permissions/camera", `{"level":"root"}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPut, base+"/enabled", `{"enabled":false}`, http.StatusNoContent, nil)
	e.json(http.MethodPut, "/api/v1/devices/"+id+"/apps/app.popcan.system/enabled", `{"enabled":false}`, http.StatusConflict, nil)
	var sz deviceapi.AppSize
	e.json(http.MethodGet, base+"/size", "", http.StatusOK, &sz)
	if sz.App == 0 {
		t.Fatalf("size %+v", sz)
	}
	e.json(http.MethodGet, "/api/v1/devices/"+id+"/apps/com.example.missing/size", "", http.StatusNotFound, nil)
	var a deviceapi.AppAccess
	e.json(http.MethodGet, base+"/access", "", http.StatusOK, &a)
	e.json(http.MethodPatch, base+"/access", `{"battery":"restricted","backgroundData":false}`, http.StatusOK, &a)
	if a.Battery != "restricted" || a.BackgroundData {
		t.Fatalf("access %+v", a)
	}
	e.json(http.MethodPatch, base+"/access", `{"installUnknown":true}`, http.StatusConflict, nil)
	e.json(http.MethodPatch, base+"/access", `{}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPatch, base+"/access", `{"battery":"turbo"}`, http.StatusUnprocessableEntity, nil)
}

func TestAppSettingsWithoutFeatures(t *testing.T) {
	e := newEnv(t)
	id := e.running()
	e.connected(id)
	e.json(http.MethodGet, "/api/v1/devices/"+id+"/apps/com.example.notes/permissions", "", http.StatusBadRequest, nil)
}

func TestAppSettingsScopes(t *testing.T) {
	e := newEnv(t)
	id := e.running()
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "reader", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	base := "/api/v1/devices/" + id + "/apps/com.example.notes"
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/permissions/camera", `{"level":"deny"}`},
		{http.MethodPut, "/enabled", `{"enabled":false}`},
		{http.MethodPatch, "/access", `{"battery":"restricted"}`},
	} {
		if code, _ := e.Do(c.method, base+c.path, c.body); code != http.StatusForbidden {
			t.Fatalf("%s %s: %d", c.method, c.path, code)
		}
	}
}

type fakePermissions struct {
	mu      sync.Mutex
	choices []string
	kicks   []string
}

func (f *fakePermissions) Choose(_ context.Context, device, pkg, group, level string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.choices = append(f.choices, pkg+"/"+group+"="+level)
	return nil
}

func (f *fakePermissions) Kick(device string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kicks = append(f.kicks, device)
}

func TestPermissionChoices(t *testing.T) {
	for _, tc := range []struct {
		name    string
		policy  bool
		group   string
		body    string
		code    int
		choices string
	}{
		{"deny recorded", true, "camera", `{"level":"deny"}`, http.StatusOK, "com.example.notes/camera=deny"},
		{"default recorded", true, "camera", `{"level":"default"}`, http.StatusOK, "com.example.notes/camera=default"},
		{"default without policy", false, "camera", `{"level":"default"}`, http.StatusNotImplemented, ""},
		{"deny without policy", false, "camera", `{"level":"deny"}`, http.StatusOK, "com.example.notes/camera=deny"},
		{"rejected by device", true, "notifications", `{"level":"use"}`, http.StatusBadRequest, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			perms := &fakePermissions{}
			e := newEnvWith(t, Options{MaxStreams: 1, Permissions: perms})
			features := []string{deviceapi.FeatureAppPermissions}
			if tc.policy {
				features = append(features, deviceapi.FeaturePermissionPolicy)
			}
			withFeatures(e, features...)
			id := e.running()
			e.connected(id)
			var p deviceapi.AppPermissions
			e.json(http.MethodPut, "/api/v1/devices/"+id+"/apps/com.example.notes/permissions/"+tc.group, tc.body, tc.code, &p)
			if got := strings.Join(perms.choices, ","); got != tc.choices {
				t.Fatalf("choices %q", got)
			}
			if tc.code == http.StatusOK && tc.policy && p.Permissions[0].Origin == "" {
				t.Fatalf("no origin %+v", p)
			}
		})
	}
}

func TestGrantPermissionsPref(t *testing.T) {
	perms := &fakePermissions{}
	e := newEnvWith(t, Options{MaxStreams: 1, Permissions: perms})
	id := e.running()
	var p Prefs
	e.json(http.MethodGet, "/api/v1/devices/"+id+"/prefs", "", http.StatusOK, &p)
	if p.GrantPermissions != "default" {
		t.Fatalf("default %+v", p)
	}
	e.json(http.MethodPatch, "/api/v1/devices/"+id+"/prefs", `{"grantPermissions":"off"}`, http.StatusOK, &p)
	if p.GrantPermissions != "off" || len(perms.kicks) != 1 || perms.kicks[0] != id {
		t.Fatalf("after %+v %v", p, perms.kicks)
	}
	e.json(http.MethodPatch, "/api/v1/devices/"+id+"/prefs", `{"grantPermissions":"some"}`, http.StatusUnprocessableEntity, nil)
}
