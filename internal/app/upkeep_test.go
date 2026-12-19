package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/upkeep"
)

func TestServiceTimeDexopt(t *testing.T) {
	e := newSignInEnv(t)
	ctx := t.Context()
	out, err := e.a.upkeepDexopt(ctx)
	if err != nil || out.Status != upkeep.Skipped || out.Code != codeNoSupport || e.dev.State().Dexopts != 0 {
		t.Fatalf("an image without the method: %+v %v", out, err)
	}
	e.dev.Update(func(s *deviceapitest.State) { s.Features = append(s.Features, deviceapi.FeatureDexopt) })
	if err := e.a.Fleet.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if out, err := e.a.upkeepDexopt(ctx); err != nil || out.Code != codePhoneOff {
		t.Fatalf("phone off: %+v %v", out, err)
	}
	if err := e.a.Fleet.StartReady(ctx, 0); err != nil {
		t.Fatal(err)
	}
	dev := e.a.fakePhone.Device(fleet.PhoneID)
	out, err = e.a.upkeepDexopt(ctx)
	if err != nil || out.Status != "" || dev.State().Dexopts != 1 {
		t.Fatalf("%+v %v %d", out, err, dev.State().Dexopts)
	}
}

func TestServiceTimePhoneImage(t *testing.T) {
	e := newSignInEnv(t)
	ctx := t.Context()
	out, err := e.a.upkeepPhoneImage(ctx)
	if err != nil || out.Status != upkeep.Nothing {
		t.Fatalf("no newer image: %+v %v", out, err)
	}
	if err := e.a.Settings.Set(ctx, "upkeep.phoneImage", "false"); err != nil {
		t.Fatal(err)
	}
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	if out, err := e.a.upkeepPhoneImage(ctx); err != nil || out.Status != upkeep.Skipped || out.Code != codeOff {
		t.Fatalf("switched off: %+v %v", out, err)
	}
	if err := e.a.Settings.Set(ctx, "upkeep.phoneImage", "true"); err != nil {
		t.Fatal(err)
	}
	if out, err := e.a.upkeepPhoneImage(ctx); err != nil || out.Status != "" {
		t.Fatalf("update: %+v %v", out, err)
	}
	if d, _ := e.a.Fleet.Get(ctx); d.ImageID != "sha256:fake0042" {
		t.Fatalf("image %s", d.ImageID)
	}
	if e.a.Upkeep.Holding() {
		t.Fatal("automations are still held after the update")
	}
}

func TestServiceTimeWindowFollowsSettings(t *testing.T) {
	e := newSignInEnv(t)
	ctx := t.Context()
	for k, v := range map[string]string{"upkeep.every": "weekly", "upkeep.day": "wed", "upkeep.start": "22:30", "upkeep.hours": "4", "server.timeZone": "Asia/Tokyo"} {
		if err := e.a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(k, err)
		}
	}
	w, loc := e.a.upkeepWindow(ctx)
	if w.Every != upkeep.Weekly || w.Day != 3 || w.Start != 22*60+30 || w.Length.Hours() != 4 || loc.String() != "Asia/Tokyo" {
		t.Fatalf("%+v %v", w, loc)
	}
	if err := e.a.Settings.Set(ctx, "upkeep.start", "25:00"); err == nil {
		t.Fatal("a start that is no time of day was taken")
	}
}
