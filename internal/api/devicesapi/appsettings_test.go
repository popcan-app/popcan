package devicesapi

import (
	"net/http"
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
