package devicesapi

import (
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

func TestOnlyTheOwnerTakesThePhoneAway(t *testing.T) {
	e := newEnv(t)
	e.running()
	owner := e.Token
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.json(http.MethodPost, "/api/v1/device/stop", "", http.StatusOK, nil)
	e.json(http.MethodPost, "/api/v1/device/snapshots", `{"name":"clean"}`, http.StatusOK, nil)
	e.worked(fleet.WorkCopy)
	var snaps []Snapshot
	e.json(http.MethodGet, "/api/v1/device/snapshots", "", http.StatusOK, &snaps)
	snap := snaps[0]
	e.Token = tok
	for _, path := range [][2]string{
		{http.MethodPost, "/snapshots/" + snap.ID + "/restore"},
		{http.MethodDelete, "/snapshots/" + snap.ID},
		{http.MethodPost, "/image/update"},
		{http.MethodPost, "/start"},
	} {
		if code, body := e.Do(path[0], "/api/v1/device"+path[1], ""); code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", path[0], path[1], code, body)
		}
	}
	if code, body := e.Do(http.MethodPost, "/api/v1/device/snapshots", `{"name":"mine"}`); code != http.StatusForbidden {
		t.Errorf("copy: %d %s", code, body)
	}
	if code, body := e.Do(http.MethodPost, "/api/v1/device/restart", ""); code != http.StatusConflict {
		t.Errorf("a restart turns on what the owner turned off: %d %s", code, body)
	}
	e.Token = owner
	e.json(http.MethodPost, "/api/v1/device/start", "", http.StatusOK, nil)
	e.Token = tok
	if code, body := e.Do(http.MethodPost, "/api/v1/device/stop", ""); code != http.StatusForbidden {
		t.Errorf("stop: %d %s", code, body)
	}
	e.json(http.MethodPost, "/api/v1/device/restart", "", http.StatusOK, nil)
	var d DeviceBody
	e.json(http.MethodGet, "/api/v1/device", "", http.StatusOK, &d.Body)
	if d.Body.State != devices.Running {
		t.Fatalf("%+v", d.Body)
	}
	e.Token = owner
	var left []Snapshot
	e.json(http.MethodGet, "/api/v1/device/snapshots", "", http.StatusOK, &left)
	if len(left) != 1 || left[0].ID != snap.ID {
		t.Fatalf("%+v", left)
	}
}
