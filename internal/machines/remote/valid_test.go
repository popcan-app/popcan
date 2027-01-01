package remote

import (
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

func TestEveryReasonOfAnAppIsHeard(t *testing.T) {
	t.Parallel()
	for _, why := range run.Whys {
		if !validApps([]run.AppState{{App: "notes", State: run.Failing, Why: why}}) {
			t.Errorf("an app that is off for %q takes the whole machine away", why)
		}
	}
	for _, a := range []run.AppState{{App: "notes", State: run.Failing, Why: "x"}, {App: "notes", State: run.Healthy, Memory: -1}, {App: "notes", State: run.Healthy, Host: "notes.example.org"}, {App: "notes", State: run.Healthy, Seat: "../other"}} {
		if validApps([]run.AppState{a}) {
			t.Errorf("%+v", a)
		}
	}
}
