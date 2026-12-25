package devicesapi

import (
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestAProfileWithoutStorageSaysSoAndStartsAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withFeatures(e, deviceapi.FeatureProfiles)
	id := e.running()
	e.connected()
	phone := e.p.Device(id)
	phone.Update(func(st *deviceapitest.State) { st.StorageFails = 2 })
	base := "/api/v1/device/profiles"
	var made, again deviceapi.AndroidProfile
	e.json(http.MethodPost, base, `{"name":"Work"}`, http.StatusOK, &made)
	if made.Storage == nil || *made.Storage || !made.Running {
		t.Fatalf("%+v", made)
	}
	restart := base + "/" + strconv.Itoa(made.User) + "/restart"
	for _, want := range []bool{false, true} {
		e.json(http.MethodPost, restart, "", http.StatusOK, &again)
		if again.Storage == nil || *again.Storage != want || !again.Running || again.User != made.User {
			t.Fatalf("%+v, want storage %v", again, want)
		}
	}
	var list []deviceapi.AndroidProfile
	e.json(http.MethodGet, base, "", http.StatusOK, &list)
	if !slices.ContainsFunc(list, func(p deviceapi.AndroidProfile) bool { return p.User == made.User && p.Storage != nil && *p.Storage }) {
		t.Fatalf("%+v", list)
	}
	e.json(http.MethodPost, base+"/0/restart", "", http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPost, base+"/77/restart", "", http.StatusNotFound, nil)
}
