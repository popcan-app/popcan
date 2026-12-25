package app

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/work"
)

func TestAnAppRunsUnderALeaseAndForTheOwner(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.dev.Update(func(s *deviceapitest.State) { s.Features = append(s.Features, deviceapi.FeatureAppFreeze) })
	if err := e.a.Fleet.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.until("the phone can freeze apps", func() bool {
		d, err := e.a.Fleet.Get(t.Context())
		return err == nil && d.Ready && slices.Contains(d.Features, deviceapi.FeatureAppFreeze)
	})
	e.dev = e.a.fakePhone.Device(fleet.PhoneID)
	frozen := func() bool {
		var is bool
		e.dev.Update(func(s *deviceapitest.State) { is = s.Frozen[ruledApp] })
		return is
	}
	e.dev.Update(func(s *deviceapitest.State) {
		s.Tasks = []deviceapi.Task{{TaskID: 1, Package: "app.popcan.device", Top: "app.popcan.device/.HomeActivity"}}
	})
	e.a.Slots.SetBudget(slots.DefaultProfile(0, 0))
	w, err := e.a.Works.Begin(work.KindMCP, "token:x", "Desk client", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := work.With(t.Context(), w)
	dev, _ := e.a.Agents.Devices.(agentDevices)
	if err := e.a.Works.Acquire(ctx, w, work.Need{Apps: []string{ruledApp}}, time.Second); err != nil {
		t.Fatal(err)
	}
	display, ok := e.a.Works.DisplayOf(w)
	if !ok || display == 0 {
		t.Fatalf("no display of its own: %v", display)
	}
	if err := dev.LaunchApp(ctx, display, ruledApp, 0); err != nil {
		t.Fatal(err)
	}
	if err := dev.Text(ctx, display, "hello"); err != nil {
		t.Fatal(err)
	}
	if frozen() {
		t.Fatal("the app is frozen after the work asked for the keyboard")
	}
	e.a.Works.End(w)
	if !frozen() {
		t.Fatal("the app runs without a lease")
	}
	if code, body := e.send(e.owner, http.MethodPost, "/api/v1/device/apps/"+ruledApp+"/launch", `{"display":0}`); code != http.StatusOK {
		t.Fatal(code, body)
	}
	if frozen() {
		t.Fatal("the app the owner opened is frozen")
	}
}
