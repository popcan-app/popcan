package app

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/serverapps"
)

func TestAMemberSeesEachPageAndWhichIsDown(t *testing.T) {
	t.Parallel()
	page := func(service string, up bool) serverapps.ServerAppPage {
		return serverapps.ServerAppPage{Service: service, Title: "The " + service, Program: "P", Path: serverapps.OpenPath("films", service), Up: up}
	}
	for name, x := range map[string]struct {
		pages []serverapps.ServerAppPage
		works bool
		want  bool
		up    []bool
	}{
		"one page":           {works: true, want: true},
		"one page, off":      {},
		"one of two is down": {[]serverapps.ServerAppPage{page("series", true), page("find", false)}, true, true, []bool{true, false}},
		"both are down":      {[]serverapps.ServerAppPage{page("series", false), page("find", false)}, true, false, []bool{false, false}},
		"the door is shut":   {[]serverapps.ServerAppPage{page("series", true), page("find", true)}, false, false, []bool{false, false}},
	} {
		got, up := myApp(serverapps.ServerApp{ID: "films", Pages: x.pages}, x.works), []bool(nil)
		for i, p := range got.Pages {
			up = append(up, p.Up)
			if p != (people.MyAppPage{Service: x.pages[i].Service, Title: x.pages[i].Title, Program: "P", Path: x.pages[i].Path, Up: p.Up}) {
				t.Errorf("%s: %+v", name, p)
			}
		}
		if got.Works != x.want || !slices.Equal(up, x.up) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
