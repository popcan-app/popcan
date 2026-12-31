package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
)

func TestPeopleAreToldOfTheMainPageAlone(t *testing.T) {
	t.Parallel()
	page := func(service string, up bool) serverapps.ServerAppPage {
		return serverapps.ServerAppPage{Path: serverapps.OpenPath("films", service), Up: up}
	}
	for name, x := range map[string]struct {
		pages []serverapps.ServerAppPage
		want  bool
	}{
		"one page":         {nil, true},
		"another is down":  {[]serverapps.ServerAppPage{page("series", false), page("", true)}, true},
		"the main is down": {[]serverapps.ServerAppPage{page("series", true), page("", false)}, false},
	} {
		if got := mainUp(serverapps.ServerApp{ID: "films", Pages: x.pages}); got != x.want {
			t.Error(name, got)
		}
	}
}
