package remote

import (
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

func TestEveryReasonOfAnAppIsHeard(t *testing.T) {
	t.Parallel()
	for _, why := range []run.Why{"", run.WhyDisk, run.WhyRoom, run.WhyEnded, run.WhyPlan} {
		if !validApps([]run.AppState{{App: "notes", State: run.Failing, Why: why}}) {
			t.Errorf("an app that is off for %q takes the whole machine away", why)
		}
	}
	for _, a := range []run.AppState{{App: "notes", State: run.Failing, Why: "x"}, {App: "notes", State: run.Healthy, Memory: -1}} {
		if validApps([]run.AppState{a}) {
			t.Errorf("%+v", a)
		}
	}
}
