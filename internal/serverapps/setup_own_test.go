package serverapps_test

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

// TestWhichCheckedAppsNeedNoAgent is the table in the README of the shelf. A new app has to be put into it.
func TestWhichCheckedAppsNeedNoAgent(t *testing.T) {
	t.Parallel()
	type way struct {
		signsIn, replaces, secure, databases bool
	}
	usual := way{signsIn: true, databases: true}
	want := map[string]way{
		"audiobookshelf": usual, "freshrss": usual, "immich": usual, "jellyfin": usual, "karakeep": usual, "memos": usual,
		"navidrome": usual, "nextcloud": usual, "paperless": usual,
		"filebrowser": {signsIn: true},
		"mealie":      {signsIn: true, replaces: true, databases: true},
		"vaultwarden": {secure: true, databases: true},
	}
	s := did[*shelf.Shelf](t)(shelf.Embedded())
	names := []string{}
	for _, a := range s.Apps() {
		names = append(names, a.Name)
		t.Run(a.Name, func(t *testing.T) {
			t.Parallel()
			r, c := newRig(t), &chats{state: serverapps.ChatState{State: serverapps.SetupNone}, none: serverapps.WhyAgent}
			r.chats, r.shelf = c, s
			r.server()
			r.serve()
			before := did[serverapps.ServerAppSetup](t)(r.m.Setup(t.Context(), a.Name))
			r.secure = true
			is := did[serverapps.ServerAppSetup](t)(r.m.BeginSetup(t.Context(), a.Name, serverapps.ServerAppSetupStart{}))
			if !is.Own || is.State != serverapps.SetupWaits || is.Plan == "" || !slices.Equal(c.noted(), []serverapps.SetupWord{serverapps.SayPlan}) || len(c.words()) != 0 {
				t.Fatalf("%+v %v %v", is, c.noted(), c.words())
			}
			enter := s.Test(a.Name).Enter
			plan := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), a.Name))
			got := way{signsIn: enter != nil, replaces: enter != nil && enter.Old != "", secure: before.Cannot == serverapps.WhySecure, databases: databasesOf(t, s, a.Name) > 0}
			if got != want[a.Name] || plan.Draft == nil {
				t.Errorf("%+v, want %+v", got, want[a.Name])
			}
		})
	}
	if len(names) != len(want) {
		t.Errorf("%d apps, %d in the table", len(names), len(want))
	}
}

func TestAWishOrAnAppNobodyCheckedNeedsAnAgent(t *testing.T) {
	t.Parallel()
	r, c := withChats(t)
	r.shelf = did[*shelf.Shelf](t)(shelf.Embedded())
	r.server()
	r.serve()
	c.none = serverapps.WhyAgent
	if _, err := r.m.BeginSetup(t.Context(), "memos", serverapps.ServerAppSetupStart{Wish: "For two"}); err == nil {
		t.Error("nobody can take a wish")
	}
	is := did[serverapps.ServerAppSetup](t)(r.m.Setup(t.Context(), "gitea"))
	if is.Own || is.Can || is.Cannot != serverapps.WhyAgent {
		t.Errorf("%+v", is)
	}
}

func databasesOf(t *testing.T, s *shelf.Shelf, name string) int {
	t.Helper()
	a, ok := s.App(name)
	if !ok {
		t.Fatal(name)
	}
	plan, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{App: name, TZ: "UTC", PUID: "1000", PGID: "1000"})
	return len(plan.Copies.Databases)
}
