package serverapps_test

import (
	"slices"
	"testing"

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
	a := serverapps.About(p, shelf.About{Reach: map[string]string{"app:mail": "It sends mail."}, Site: "https://ours.example"}, shelf.Facts{Maker: "Somebody", Site: "https://theirs.example", Code: "https://code.example", Licence: "MIT", LicenceAt: "https://code.example", LicenceRead: "2026-12-30"})
	if want := []serverapps.ServerAppReach{
		{Kind: serverapps.ReachShared, Subject: "Media", Write: true}, {Kind: serverapps.ReachApp, Subject: "mail", Write: true, Text: "It sends mail."}, {Kind: serverapps.ReachOutside},
	}; a.Version != "2.1" || !slices.Equal(a.Reach, want) {
		t.Errorf("%+v", a)
	}
	if a.Maker != "Somebody" || a.Site != "https://ours.example" || a.Code != "https://code.example" || a.LicenceRead != "2026-12-30" {
		t.Errorf("%+v", a)
	}
	if a := serverapps.About(p, shelf.About{Licence: "GPL-3.0"}, shelf.Facts{Licence: "MIT", LicenceAt: "https://code.example", LicenceRead: "2026-12-30"}); a.Licence != "GPL-3.0" || a.LicenceAt != "" || a.LicenceRead != "" {
		t.Errorf("%+v", a)
	}
}

func TestEveryCheckedAppSaysWhatItDoesWithWhatItReaches(t *testing.T) {
	t.Parallel()
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range s.Apps() {
		p, _ := compose.Read(compose.Files{Compose: []byte(app.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
		a, said := serverapps.About(p, app.About, s.Facts(app.Name)), 0
		if len(a.Does) == 0 || a.Version == "" || a.Code == "" || a.Licence == "" {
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
