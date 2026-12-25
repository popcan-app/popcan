package devicesapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
)

func copiedNotes(s *deviceapitest.State) {
	for i := range s.Packages {
		s.Packages[i].Users = []int{0, 10}
	}
	s.Notifications = []deviceapi.Notification{
		{Key: "0n", Package: "com.example.notes", Title: "Main", Clearable: true},
		{Key: "10n", Package: "com.example.notes", User: 10, Title: "Copy", Clearable: true, Actions: []deviceapi.NotificationAction{{Title: "Done"}}},
		{Key: "10m", Package: "com.example.notes", User: 10, Title: "Other", Clearable: true},
	}
}

func TestSettingsOfACopyStayWithIt(t *testing.T) {
	t.Parallel()
	settings := []string{deviceapi.FeatureAppPermissions, deviceapi.FeatureAppSizes, deviceapi.FeatureAppAccess, deviceapi.FeaturePermissionPolicy}
	for name, told := range map[string]bool{"a phone with settings per copy": true, "a phone without": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			perms := &fakePermissions{}
			e := newEnvWith(t, Options{MaxStreams: 1, Permissions: perms})
			features, code, choices := settings, http.StatusNotImplemented, ""
			if told {
				features, code = append([]string{deviceapi.FeatureAppUsers}, settings...), http.StatusOK
				choices = "com.example.notes@10/camera=deny,com.example.notes@10/access battery=restricted"
			}
			withFeatures(e, features...)
			e.running()
			e.connected()
			dev := e.p.Device(fleet.PhoneID)
			dev.Update(copiedNotes)
			base := "/api/v1/device/apps/com.example.notes"
			e.json(http.MethodPut, base+"/permissions/camera?user=10", `{"level":"deny"}`, code, nil)
			e.json(http.MethodPatch, base+"/access?user=10", `{"battery":"restricted"}`, code, nil)
			var size deviceapi.AppSize
			e.json(http.MethodGet, base+"/size?user=10", "", code, &size)
			if got := strings.Join(perms.choices, ","); got != choices {
				t.Fatalf("choices %q", got)
			}
			var p deviceapi.AppPermissions
			e.json(http.MethodGet, base+"/permissions", "", http.StatusOK, &p)
			var a deviceapi.AppAccess
			e.json(http.MethodGet, base+"/access", "", http.StatusOK, &a)
			if p.Permissions[0].Level != "ask" || a.Battery != "optimized" {
				t.Fatalf("the main app changed: %+v %+v", p, a)
			}
			if !told {
				return
			}
			e.json(http.MethodGet, base+"/permissions?user=10", "", http.StatusOK, &p)
			if p.Permissions[0].Level != "deny" || size.Data == 3<<20 {
				t.Fatalf("%+v %+v", p, size)
			}
		})
	}
}

func TestNotificationsOfACopyOverTheAPI(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withFeatures(e, deviceapi.FeatureNotificationUsers)
	e.running()
	e.connected()
	dev := e.p.Device(fleet.PhoneID)
	dev.Update(copiedNotes)
	base := "/api/v1/device/notifications"
	var l []deviceapi.Notification
	e.json(http.MethodGet, base, "", http.StatusOK, &l)
	if len(l) != 3 || l[0].User != 0 || l[1].User != 10 {
		t.Fatalf("%+v", l)
	}
	e.json(http.MethodPost, base+"/10n/action", `{"index":0}`, http.StatusNotFound, nil)
	e.json(http.MethodPost, base+"/10n/action?user=10", `{"index":0}`, http.StatusNoContent, nil)
	e.json(http.MethodDelete, base+"/10n?user=10", "", http.StatusNoContent, nil)
	if l := dev.State().Notifications; len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	e.json(http.MethodDelete, base, "", http.StatusNoContent, nil)
	if l := dev.State().Notifications; len(l) != 0 {
		t.Fatalf("still there: %+v", l)
	}
	var main, copied AppPolicy
	e.json(http.MethodPatch, "/api/v1/device/apps/com.example.notes/policy", `{"forward":false}`, http.StatusOK, &main)
	e.json(http.MethodGet, "/api/v1/device/apps/com.example.notes@10/policy", "", http.StatusOK, &copied)
	if main.Forward || !copied.Forward {
		t.Fatalf("a mute of the main app reached its copy: %+v %+v", main, copied)
	}
}
