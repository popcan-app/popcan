package devicesapi

import (
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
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
	e.Token = tok
	for _, path := range [][2]string{
		{http.MethodPost, "/image/update"},
		{http.MethodPost, "/start"},
	} {
		if code, body := e.Do(path[0], "/api/v1/device"+path[1], ""); code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", path[0], path[1], code, body)
		}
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
}
