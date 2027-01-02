package serverapps_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
)

// TestWhichCheckedAppsNeedNoAgent is the table in the README of this package. A new app has to be put into it.
func TestWhichCheckedAppsNeedNoAgent(t *testing.T) {
	t.Parallel()
	type way struct {
		signsIn, replaces, secure, databases bool
	}
	usual := way{signsIn: true, databases: true}
	want := map[string]way{
		"audiobookshelf": usual, "freshrss": usual, "immich": usual, "jellyfin": usual, "karakeep": usual, "memos": usual,
		"navidrome": usual, "nextcloud": usual, "paperless": usual, "papra": usual,
		"films-and-series": {databases: true},
		"filebrowser":      {signsIn: true},
		"mealie":           {signsIn: true, replaces: true, databases: true},
		"vaultwarden":      {secure: true, databases: true},
	}
	packs := realPacks(t)
	names := []string{}
	for _, k := range packs {
		a := k.App
		names = append(names, a.Name)
		t.Run(a.Name, func(t *testing.T) {
			t.Parallel()
			r, c := newRig(t), &chats{state: serverapps.ChatState{State: serverapps.SetupNone}, none: serverapps.WhyAgent}
			r.chats, r.packs = c, packs
			r.server()
			r.serve()
			before := did[serverapps.ServerAppSetup](t)(r.m.Setup(t.Context(), a.Name))
			r.secure = true
			if whole := shelftest.Whole(a); a.Name == "films-and-series" {
				if _, err := r.m.BeginSetup(t.Context(), a.Name, serverapps.ServerAppSetupStart{}); !errors.Is(err, serverapps.ErrParts) {
					t.Errorf("nothing that fetches was chosen, and it began: %v", err)
				}
				f := did[serverapps.ServerAppOffered](t)(r.m.Offered(t.Context(), a.Name)).Files
				f.Wish = map[string]bool{}
				for _, x := range whole.Parts {
					f.Wish[x.ID] = true
				}
				did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), a.Name, f, owner))
			}
			is := did[serverapps.ServerAppSetup](t)(r.m.BeginSetup(t.Context(), a.Name, serverapps.ServerAppSetupStart{}))
			if !is.Own || is.State != serverapps.SetupWaits || is.Plan == "" || !slices.Equal(c.noted(), []serverapps.SetupWord{serverapps.SayPlan}) || len(c.words()) != 0 {
				t.Fatalf("%+v %v %v", is, c.noted(), c.words())
			}
			enter := k.Test.Enter
			plan := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), a.Name))
			got := way{signsIn: enter != nil, replaces: enter != nil && enter.Old != "", secure: before.Cannot == serverapps.WhySecure, databases: databasesOf(a) > 0}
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
	r.shelf, r.packs = did[*shelf.Shelf](t)(shelf.Embedded()), realPacks(t)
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

func databasesOf(a shelf.App) int { return len(shelftest.Whole(a).Copies.Databases) }
