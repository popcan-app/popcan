package app

import (
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/vault"
)

func TestAProfileRemovedOutsidePopcanLeavesTheLogins(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t)
	ctx := t.Context()
	login := func(app string) string {
		x, err := e.a.Surfaces.Stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: app, Username: "kim", Value: new("x1"), Apps: []string{app}}, vault.StashActor{Kind: "you"})
		if err != nil {
			t.Fatal(err)
		}
		return x.ID
	}
	copied, planned := login(shopCopy), login(shopApp+"@12")
	look := func(answers bool) {
		t.Helper()
		if err := e.a.Workspaces.Refresh(ctx); (err == nil) != answers {
			t.Fatalf("answers %v: %v", answers, err)
		}
	}
	apps := func(id string) []string {
		x, err := e.a.Surfaces.Stash.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return x.Apps
	}
	look(true)
	list := e.dev.Handler("profiles.list")
	for name, answer := range map[string]func(*deviceapitest.Call) (any, error){
		"no answer":    func(*deviceapitest.Call) (any, error) { return nil, errors.New("busy") },
		"empty answer": func(*deviceapitest.Call) (any, error) { return map[string]any{"profiles": []any{}}, nil },
	} {
		e.dev.Handle("profiles.list", answer)
		look(true)
		if got := apps(copied); !slices.Equal(got, []string{shopCopy}) {
			t.Fatalf("%s: %v", name, got)
		}
	}
	e.dev.Handle("profiles.list", list)
	e.dev.Update(func(s *deviceapitest.State) {
		s.Profiles = slices.DeleteFunc(s.Profiles, func(p deviceapi.AndroidProfile) bool { return p.User == 10 })
	})
	look(true)
	if got := apps(copied); len(got) != 0 {
		t.Errorf("the login is still for %v", got)
	}
	if got := apps(planned); len(got) != 1 {
		t.Errorf("a login of a profile that was never there lost it: %v", got)
	}
	if seen, err := e.a.Store.Q.PhoneProfiles(ctx); err != nil || len(seen) != 0 {
		t.Errorf("still noted %v %v", seen, err)
	}
}
