package app

import (
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestARemovedProfileTakesItsRulesAlong(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t)
	ctx, a := t.Context(), e.a
	owner := auth.Principal{Kind: "owner"}
	rule := func(id, app string) routing.Rule {
		return routing.Rule{ID: id, Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: app}, {Kind: "net", Value: "local"}}, Exit: routing.ExitBlock}
	}
	kept := map[string]bool{}
	for _, app := range []string{shopApp, shopCopy, shopApp + "@110"} {
		if err := a.Apps.Set(ctx, app, apppolicy.Rules{asks.Open: asks.Never}); err != nil {
			t.Fatal(err)
		}
		if err := a.Network.SetAppExit(ctx, app, routing.ExitBlock); err != nil {
			t.Fatal(err)
		}
		if err := a.Network.SetPolicy(ctx, traffic.AppPolicy{Package: app, Mode: traffic.Never}); err != nil {
			t.Fatal(err)
		}
		task, err := a.Agents.Tasks.Create(ctx, owner, tasks.Input{Name: app, Kind: tasks.KindAgent, Enabled: true, Prompt: "Read it", Hook: &hooks.Filter{On: hooks.Notification, App: app}})
		if err != nil {
			t.Fatal(err)
		}
		kept[task.ID] = app != shopCopy
	}
	there, err := a.Agents.Tasks.Create(ctx, owner, tasks.Input{Name: "There", Kind: tasks.KindAgent, Enabled: true, Prompt: "Read it", Cron: "0 7 * * *", Profile: 10})
	if err != nil {
		t.Fatal(err)
	}
	old, err := a.Network.Rules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old.Rules.Rules = []routing.Rule{rule("main", shopApp), rule("copy", shopCopy), rule("other", shopApp+"@110")}
	if _, err := a.Network.SetRules(ctx, old.Rules, old.Version); err != nil {
		t.Fatal(err)
	}
	if code, body := e.send(e.owner, http.MethodDelete, "/api/v1/device/profiles/10", ""); code != http.StatusNoContent {
		t.Fatalf("%d %s", code, body)
	}
	guarded, err := a.Apps.Guarded(ctx)
	if err != nil || len(guarded) != 2 || guarded[shopCopy] {
		t.Errorf("agent rules %v %v", guarded, err)
	}
	exits, err := a.Network.AppExits(ctx)
	if err != nil || len(exits) != 2 || exits[shopCopy] != "" {
		t.Errorf("exits %v %v", exits, err)
	}
	for app, inherits := range map[string]bool{shopApp: false, shopCopy: true, shopApp + "@110": false} {
		if p := a.Network.Pol.Get(app); p.Default != inherits {
			t.Errorf("traffic %+v", p)
		}
	}
	now, err := a.Network.Rules(ctx)
	if err != nil || len(now.Rules.Rules) != 2 || now.Rules.Rules[0].ID != "main" || now.Rules.Rules[1].ID != "other" || now.Version != old.Version+2 {
		t.Errorf("rules %+v %v", now, err)
	}
	for id, want := range kept {
		if _, err := a.Agents.Tasks.Get(ctx, id); (err == nil) != want {
			t.Errorf("hook: %v, want kept %v", err, want)
		}
	}
	if got, err := a.Agents.Tasks.Get(ctx, there.ID); err != nil || got.Enabled {
		t.Errorf("a task in the profile still runs: %v %v", got.Enabled, err)
	}
}
