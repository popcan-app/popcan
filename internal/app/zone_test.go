package app

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
)

func TestThePhoneGetsTheServersTimeZone(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.until("the phone is ready", e.a.Fleet.Ready)
	zone := func() string { return e.a.fakePhone.Device("phone").State().Device.Timezone }
	set := func(v string) {
		t.Helper()
		if err := e.a.Settings.Set(ctx, "server.timeZone", v); err != nil {
			t.Fatal(err)
		}
	}
	set("Asia/Tokyo")
	e.until("the phone has the zone of the server", func() bool { return zone() == "Asia/Tokyo" })
	noted := func(v string) func() bool {
		return func() bool { d, err := e.a.Store.Q.GetDevice(ctx, "phone"); return err == nil && d.Zone == v }
	}
	e.until("the zone is noted", noted("Asia/Tokyo"))

	if err := e.a.Fleet.Do(ctx, func(c *deviceapi.Client) error { return c.SetTime(ctx, "America/Lima", nil) }); err != nil {
		t.Fatal(err)
	}
	e.a.giveZone(ctx)
	if zone() != "America/Lima" {
		t.Fatal("a zone set on purpose did not stay")
	}

	if err := e.a.Fleet.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	set("Europe/Berlin")
	if err := errors.Join(e.a.Fleet.Start(ctx), e.a.Fleet.WaitReady(ctx, 0)); err != nil {
		t.Fatal(err)
	}
	e.a.fakePhone.Device("phone").Update(func(s *deviceapitest.State) { s.Device.Timezone = "GMT" })
	e.until("a phone that was off gets the new one on connecting", func() bool {
		e.a.watchNotifications(context.WithoutCancel(ctx), fleet.Device{})
		return noted("Europe/Berlin")()
	})
}
