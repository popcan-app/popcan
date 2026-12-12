package devicesapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/fleet"
)

type fakeExtras struct {
	checked [][]string
	planned map[string][]string
	refuse  error
	failing error
}

func (f *fakeExtras) CheckCreate(_ context.Context, names []string, _ map[string]int) error {
	f.checked = append(f.checked, names)
	return f.refuse
}

func (f *fakeExtras) Plan(_ context.Context, device string, names []string, _ map[string]int) error {
	f.planned[device] = names
	return f.failing
}

func TestCreateWithExtras(t *testing.T) {
	x := &fakeExtras{planned: map[string][]string{}}
	e := newEnvWith(t, Options{MaxStreams: 1, Extras: x})
	var d fleet.Device
	e.json(http.MethodPost, "/api/v1/devices", `{"name":"Pixel","kind":"phone","extras":["microg","aurora"],"consent":{"microg":1,"aurora":1}}`, http.StatusOK, &d)
	if !slices.Equal(x.planned[d.ID], []string{"microg", "aurora"}) {
		t.Fatal(x.planned)
	}
	e.json(http.MethodPost, "/api/v1/devices", `{"name":"Pixel","kind":"phone","extras":["playstore"]}`, http.StatusUnprocessableEntity, nil)
	x.refuse = huma.Error400BadRequest("consent to the current warning is required")
	e.json(http.MethodPost, "/api/v1/devices", `{"name":"Pixel","kind":"phone","extras":["microg"]}`, http.StatusBadRequest, nil)
	var list []fleet.Device
	e.json(http.MethodGet, "/api/v1/devices", "", http.StatusOK, &list)
	if len(list) != 1 || len(x.planned) != 1 {
		t.Fatal("a refused create makes no device", list, x.planned)
	}
	e.json(http.MethodPost, "/api/v1/devices", `{"name":"Plain","kind":"phone"}`, http.StatusOK, &d)
	if len(x.checked) != 2 {
		t.Fatal("no extras, no check", x.checked)
	}
	x.refuse, x.failing = nil, errors.New("database is locked")
	e.json(http.MethodPost, "/api/v1/devices", `{"name":"Later","kind":"phone","extras":["aurora"],"consent":{"aurora":1}}`, http.StatusOK, &d)
	if !slices.Equal(x.planned[d.ID], []string{"aurora"}) {
		t.Fatal("a device that was created is answered as created", x.planned)
	}
}

func TestCreateWithExtrasUnwired(t *testing.T) {
	e := newEnv(t)
	e.json(http.MethodPost, "/api/v1/devices", `{"name":"Pixel","kind":"phone","extras":["aurora"],"consent":{"aurora":1}}`, http.StatusNotImplemented, nil)
}
