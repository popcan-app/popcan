package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/asks"
)

func TestAChangedRuleOfAnAppSettlesItsQuestion(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	by := asks.Caller{Key: "token:1", Label: "Claude"}
	for _, c := range []struct {
		name          string
		before, after asks.Level
		app, want     string
	}{
		{"asked, then never", asks.AskMe, asks.Never, shopApp, asks.StatusDenied},
		{"asked, then as everywhere", asks.AskMe, asks.Default, shopApp, asks.StatusAllowed},
		{"a rule of the app holds for its copy", asks.AskMe, asks.Never, shopApp + "@10", asks.StatusDenied},
		{"nothing new", asks.AskMe, asks.AskMe, shopApp, asks.StatusPending},
	} {
		if err := e.a.Apps.Set(ctx, shopApp, apppolicy.Rules{asks.Delete: c.before}); err != nil {
			t.Fatal(err)
		}
		a, err := e.a.Surfaces.Asks.Request(ctx, by, asks.Request{Kind: asks.KindConfirm, Action: c.name, Title: c.name, Apps: []string{c.app}, Acts: []asks.Act{asks.Delete}, Once: true})
		if err != nil || a.Status != asks.StatusPending {
			t.Fatal(c.name, a, err)
		}
		if err := e.a.Apps.Set(ctx, shopApp, apppolicy.Rules{asks.Delete: c.after}); err != nil {
			t.Fatal(err)
		}
		if a, err = e.a.Surfaces.Asks.Get(ctx, a.ID); err != nil || a.Status != c.want {
			t.Errorf("%s: %s %v, want %s", c.name, a.Status, err, c.want)
		}
	}
}
