package devicesapi

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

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

func TestARestartOfAProfileHoldsUpNobodyAndEndsWithoutItsCaller(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withFeatures(e, deviceapi.FeatureProfiles)
	id := e.running()
	e.connected()
	phone := e.p.Device(id)
	base := "/api/v1/device/profiles"
	var made deviceapi.AndroidProfile
	e.json(http.MethodPost, base, `{"name":"Work"}`, http.StatusOK, &made)
	began, goOn := make(chan struct{}, 1), make(chan struct{})
	running := phone.Handler("apps.running")
	phone.Handle("apps.running", func(c *deviceapitest.Call) (any, error) {
		select {
		case began <- struct{}{}:
		default:
		}
		<-goOn
		return running(c)
	})
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	left := make(chan struct{})
	go func() {
		defer close(left)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, e.Server.URL+base+"/"+strconv.Itoa(made.User)+"/restart", nil)
		req.Header.Set("Authorization", "Bearer "+e.Token)
		if res, err := e.Server.Client().Do(req); err == nil {
			_ = res.Body.Close()
		}
	}()
	<-began
	up := func() bool {
		var list []deviceapi.AndroidProfile
		e.json(http.MethodGet, base, "", http.StatusOK, &list)
		return slices.ContainsFunc(list, func(p deviceapi.AndroidProfile) bool { return p.User == made.User && p.Running })
	}
	if up() {
		t.Error("the profile was not stopped")
	}
	leave()
	<-left
	close(goOn)
	for end := time.Now().Add(10 * time.Second); !up(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the profile stayed stopped")
		}
	}
}
