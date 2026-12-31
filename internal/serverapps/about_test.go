package serverapps_test

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestWhatAnAppMayReachComesFromItsPlan(t *testing.T) {
	t.Parallel()
	p := spec.Plan{
		Services: []spec.Service{
			{Name: "web", Image: spec.Image{Tag: "2.1"}, Mounts: []spec.Mount{{Kind: spec.FromShared, Name: "Media", ReadOnly: true}}},
			{Name: "work", Image: spec.Image{Tag: "9"}, Mounts: []spec.Mount{{Kind: spec.FromShared, Name: "Media"}}},
		},
		Connect: []spec.Connection{{From: "web", App: "mail", Service: "smtp"}, {From: "web", App: "mail", Service: "imap"}},
		Network: spec.Network{Exit: spec.NoExit}, Web: &spec.Web{Service: "web", Outside: true},
	}
	facts := shelf.Facts{Maker: "Somebody", Site: "https://theirs.example", Code: "https://code.example", Licence: "MIT", LicenceAt: "https://code.example", LicenceRead: "2026-12-30"}
	a := serverapps.About("Notes", p, shelf.About{Reach: map[string]string{"app:mail": "It sends mail."}}, facts)
	if want := []serverapps.ServerAppReach{
		{Kind: serverapps.ReachShared, Subject: "Media", Write: true}, {Kind: serverapps.ReachApp, Subject: "mail", Write: true, Text: "It sends mail."}, {Kind: serverapps.ReachOutside},
	}; a.Version != "2.1" || !slices.Equal(a.Reach, want) {
		t.Errorf("%+v", a)
	}
	if want := (serverapps.ServerAppMadeBy{Name: "Notes", Site: "https://theirs.example", Code: "https://code.example", Maker: "Somebody", Licence: "MIT"}); len(a.MadeBy) != 1 || a.MadeBy[0] != want || a.LicenceRead != "2026-12-30" {
		t.Errorf("%+v", a)
	}
	ours := []packfile.MadeBy{{Name: "Web", Maker: "One", Licence: "GPL-3.0"}, {Name: "Helper", Service: "work", Maker: "Two", Licence: "MIT"}, {Name: "Elsewhere", Maker: "Three"}}
	if a := serverapps.About("Notes", p, shelf.About{MadeBy: ours}, facts); len(a.MadeBy) != 3 || a.MadeBy[0].Service != "web" || a.MadeBy[1].Service != "work" || a.MadeBy[2].Service != "" || a.LicenceAt != "" || a.LicenceRead != "" {
		t.Errorf("%+v", a)
	}
	if a := serverapps.About("Notes", p, shelf.About{}, shelf.Facts{}); a.MadeBy == nil || len(a.MadeBy) != 0 {
		t.Errorf("%+v", a)
	}
}

func TestEveryCheckedAppSaysWhatItDoesWithWhatItReaches(t *testing.T) {
	t.Parallel()
	for _, k := range realPacks(t) {
		app := k.App
		p, _ := compose.Read(compose.Files{Compose: []byte(app.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
		a, said := serverapps.About(app.Title, p, app.About, shelf.Facts{}), 0
		if len(a.Does) == 0 || a.Version == "" || len(a.MadeBy) == 0 || a.MadeBy[0].Code == "" || a.MadeBy[0].Licence == "" {
			t.Errorf("%s: %+v", app.Name, a)
		}
		for _, r := range a.Reach {
			if r.Text != "" {
				said++
			} else if r.Kind != serverapps.ReachInternet {
				t.Errorf("%s says nothing about %s %s", app.Name, r.Kind, r.Subject)
			}
		}
		if said != len(app.About.Reach) {
			t.Errorf("%s speaks of something it cannot reach", app.Name)
		}
	}
}
