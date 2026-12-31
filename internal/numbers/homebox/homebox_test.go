package homebox_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
)

type service struct {
	homebox.Service
	err error
}

func (s service) Create(context.Context, homebox.NumbersBoxInput) (homebox.NumbersBox, error) {
	return homebox.NumbersBox{}, s.err
}

func (s service) Update(_ context.Context, id string, _ homebox.NumbersBoxChange) (homebox.NumbersBox, error) {
	return homebox.NumbersBox{ID: id, Steps: []homebox.NumbersBoxStep{}, Numbers: []homebox.NumbersBoxNumber{}}, s.err
}

var routes = []struct{ method, path, body string }{
	{http.MethodPost, "", `{"address":"fritz.box","user":"u","password":"p"}`},
	{http.MethodGet, "/ta_1", ""},
	{http.MethodPut, "/ta_1", `{}`},
	{http.MethodPost, "/ta_1/refresh", ""},
	{http.MethodPost, "/ta_1/phone", `{"number":"+37060000000"}`},
	{http.MethodPost, "/ta_1/phone/stop", ""},
	{http.MethodPut, "/ta_1/confirm", `{"way":"phone"}`},
}

func TestOnlyTheOwnerAndNotBuilt(t *testing.T) {
	e := apitest.New(t)
	homebox.Register(e.API, nil, func(context.Context) error { return nil })
	e.Start()
	owner := e.Owner()
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "Claude", []string{"numbers.*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range routes {
		e.Token = token
		if code, b := e.Do(r.method, "/api/v1/numbers/boxes"+r.path, r.body); code != http.StatusForbidden {
			t.Errorf("%s %s with a token: %d %s", r.method, r.path, code, b)
		}
		e.Token = owner
		if code, b := e.Do(r.method, "/api/v1/numbers/boxes"+r.path, r.body); code != http.StatusNotImplemented || !strings.Contains(b, `"code":"not-built"`) {
			t.Errorf("%s %s: %d %s", r.method, r.path, code, b)
		}
	}
}

func TestACertificateNeedsARecentSignIn(t *testing.T) {
	e, recent := apitest.New(t), errors.New("no")
	homebox.Register(e.API, service{}, func(context.Context) error { return recent })
	e.Start()
	e.Token = e.Owner()
	accept := `{"certificate":"` + strings.Repeat("a", 64) + `"}`
	if code, _ := e.Do(http.MethodPut, "/api/v1/numbers/boxes/ta_1", accept); code < 400 {
		t.Fatal(code)
	}
	if code, b := e.Do(http.MethodPut, "/api/v1/numbers/boxes/ta_1", `{"name":"Hall"}`); code != http.StatusOK {
		t.Fatal(code, b)
	}
	recent = nil
	if code, b := e.Do(http.MethodPut, "/api/v1/numbers/boxes/ta_1", accept); code != http.StatusOK || !strings.Contains(b, `"id":"ta_1"`) {
		t.Fatal(code, b)
	}
}

func TestAFaultIsTheCode(t *testing.T) {
	e := apitest.New(t)
	_, err := fritzbox.CleanAddress("192.0.2.1")
	if !errors.Is(err, telephony.ErrInvalid) {
		t.Fatal(err)
	}
	homebox.Register(e.API, service{err: err}, nil)
	e.Start()
	e.Token = e.Owner()
	if code, b := e.Do(http.MethodPost, "/api/v1/numbers/boxes", routes[0].body); code != http.StatusConflict || !strings.Contains(b, `"code":"address"`) {
		t.Fatal(code, b)
	}
}

func TestEveryFaultHasAPlaceInTheAnswer(t *testing.T) {
	f, _ := reflect.TypeFor[homebox.NumbersBoxStep]().FieldByName("Fault")
	want := []string{homebox.FaultSIP, homebox.FaultSecret, homebox.FaultNumber, homebox.FaultPhoneGone, homebox.FaultOwner}
	for _, x := range fritzbox.Faults() {
		want = append(want, string(x))
	}
	got := strings.Split(f.Tag.Get("enum"), ",")
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatal(got, want)
	}
}
