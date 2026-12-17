package deviceapi_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestServicesAgainstFake(t *testing.T) {
	st := deviceapitest.Default()
	st.Features = append(st.Features, deviceapi.FeatureServices, deviceapi.FeatureGoogleAccounts)
	st.Services.Accounts = []string{"ann@example.com"}
	srv := deviceapitest.New(st)
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, yes := t.Context(), true
	if s, err := c.ServicesState(ctx); err != nil || s.MicroG || s.Store || s.Push != "off" || len(s.Versions) != 3 {
		t.Fatal(s, err)
	}
	if _, err := c.ConfigureServices(ctx, deviceapi.ServicesConfigure{}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := c.GoogleAccounts(ctx); deviceapi.Code(err) != "rejected" {
		t.Fatal(err)
	}
	if s, err := c.ConfigureServices(ctx, deviceapi.ServicesConfigure{MicroG: &yes}); err != nil || !s.MicroG || s.Store {
		t.Fatal(s, err)
	}
	if s, err := deviceapi.DecodeServicesState(waitEvent(t, c, deviceapi.EventServicesChanged).Data); err != nil || !s.MicroG {
		t.Fatal(s, err)
	}
	for _, d := range []int{0, -1, deviceapi.MaxDisplayID + 1} {
		if _, err := c.AddGoogleAccount(ctx, d); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Fatal(d, err)
		}
	}
	d, err := c.CreateDisplay(ctx, deviceapi.DisplaySpec{Width: 720, Height: 1600, DPI: 280})
	if err != nil {
		t.Fatal(err)
	}
	if in, err := c.AddGoogleAccount(ctx, d.ID); err != nil || in.Component != deviceapitest.SignInComponent {
		t.Fatal(in, err)
	}
	if l, err := c.GoogleAccounts(ctx); err != nil || !slices.Equal(l, []string{"ann@example.com"}) {
		t.Fatal(l, err)
	}
	if l, err := c.RemoveGoogleAccount(ctx, "ANN@example.com"); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	if _, err := c.RemoveGoogleAccount(ctx, "ann"); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestServicesOfAnOldImage(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	on := true
	if _, err := c.ConfigureServices(t.Context(), deviceapi.ServicesConfigure{Store: &on}); deviceapi.Code(err) != "unsupported" {
		t.Fatal(err)
	}
	if _, err := c.GoogleAccounts(t.Context()); deviceapi.Code(err) != "unsupported" {
		t.Fatal(err)
	}
	if slices.Contains(srv.Calls(), "services.configure") {
		t.Fatal("sent")
	}
}

func TestDecodeServicesState(t *testing.T) {
	for in, ok := range map[string]bool{
		`{"microg":false,"store":true,"push":"real","versions":{"app.popcan.store":"1.0","evil":"2"}}`: true,
		`{"microg":false}`: false, `{"store":true}`: false, `{}`: false, `[]`: false, `{"microg":1,"store":0}`: false,
	} {
		s, err := deviceapi.DecodeServicesState([]byte(in))
		if (err == nil) != ok || ok && (!s.Store || len(s.Versions) != 1) {
			t.Fatal(in, s, err)
		}
	}
	s, err := deviceapi.DecodeServicesState([]byte(`{"microg":true,"store":true,"push":"<b>","versions":{"app.popcan.store":"1\u202e"}}`))
	if err != nil || s.Push != "" || len(s.Versions) != 0 {
		t.Fatal("untrusted words kept", s, err)
	}
}

func TestDecodeGoogleAccounts(t *testing.T) {
	l, err := deviceapi.DecodeGoogleAccounts([]byte(`{"accounts":[{"email":"b@example.com"},{"email":"a@example.com"},{"email":"a@example.com"},{"email":"x\u202e@example.com"},{"email":"plain"},{"email":"a b@example.com"},{}]}`))
	if err != nil || !slices.Equal(l, []string{"a@example.com", "b@example.com"}) {
		t.Fatal(l, err)
	}
	many := `{"accounts":[` + strings.Repeat(`{"email":"a@example.com"},`, 5000) + `{}]}`
	if _, err := deviceapi.DecodeGoogleAccounts([]byte(many)); err == nil {
		t.Fatal("no limit")
	}
}

func FuzzDecodeServices(f *testing.F) {
	f.Add([]byte(`{"microg":true,"store":false,"push":"real","versions":{"app.popcan.store":"1"}}`))
	f.Add([]byte(`{"accounts":[{"email":"a@example.com"}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		if s, err := deviceapi.DecodeServicesState(b); err == nil && len(s.Versions) > 3 {
			t.Fatal(s)
		}
		l, _ := deviceapi.DecodeGoogleAccounts(b)
		if len(l) > deviceapi.MaxGoogle || slices.ContainsFunc(l, func(s string) bool { return !deviceapi.ValidEmail(s) }) {
			t.Fatal(l)
		}
	})
}
