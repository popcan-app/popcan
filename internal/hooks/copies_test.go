package hooks

import (
	"strings"
	"testing"
)

func TestARuleOfAnAppIsNotItsCopys(t *testing.T) {
	t.Parallel()
	const app = "com.example.shop"
	for _, c := range []struct {
		filter, event string
		want          bool
	}{{app, app, true}, {app, app + "@10", false}, {app + "@10", app + "@10", true}, {app + "@10", app, false}, {app + "@10", app + "@11", false}} {
		f, err := Filter{On: Notification, App: c.filter}.Valid()
		if err != nil {
			t.Fatal(err)
		}
		if got := f.Match(Event{Kind: Notification, App: c.event}); got != c.want {
			t.Errorf("%s for %s: %v", c.filter, c.event, got)
		}
	}
	if got := (Filter{On: Notification, App: app + "@10"}).Text(); !strings.Contains(got, app+" in the Android profile 10") {
		t.Error(got)
	}
	for _, f := range []Filter{{On: AppUpdated, App: app + "@10"}, {On: Notification, App: app + "@0"}, {On: Notification, App: app + "@"}, {On: Notification, App: app + "@1000"}} {
		if _, err := f.Valid(); err == nil {
			t.Errorf("%+v is taken", f)
		}
	}
}
