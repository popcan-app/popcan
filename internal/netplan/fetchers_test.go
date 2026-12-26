package netplan

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/routing"
)

const (
	downloads = "com.android.providers.downloads"
	statusBar = "com.android.systemui"
)

func fetching(t *testing.T, change func(*Input)) (Plan, *Index) {
	t.Helper()
	in := input()
	in.Features.PendingChoices = true
	in.Rules = routing.Rules{Default: routing.ExitDirect}
	in.AppExits = map[string]string{}
	in.Exits = []Exit{{ID: "home", Enabled: true}, {ID: "work", Enabled: true}}
	in.UIDs = append(in.UIDs,
		UID{UID: 10023, Packages: []string{"com.android.providers.media", downloads}},
		UID{UID: 10050, Packages: []string{statusBar}},
		UID{UID: 1010023, Packages: []string{downloads}},
		UID{UID: 1010110, Packages: []string{"com.example.shop"}})
	change(&in)
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	return p, NewIndex(&p.Sidecar)
}

func site(host, exit string) routing.Rule {
	return routing.Rule{ID: "site", Enabled: true, Conditions: []routing.Condition{{Kind: "domain", Value: host}}, Exit: exit}
}

func TestAppsThatFetchForOthersFollowTheStrictestRule(t *testing.T) {
	app := func(pkg, exit string) routing.Rule {
		return routing.Rule{ID: "app", Enabled: true, Conditions: []routing.Condition{{Kind: "app", Value: pkg}}, Exit: exit}
	}
	for _, tc := range []struct {
		name   string
		change func(*Input)
		want   map[string]string
	}{
		{"a site rule alone", func(in *Input) {
			in.Rules.Rules = []routing.Rule{site("site.example", "home")}
		}, map[string]string{"site.example": "home", "other.example": routing.ExitDirect}},
		{"a blocked app beside a site rule", func(in *Input) {
			in.Rules.Rules = []routing.Rule{site("site.example", "home")}
			in.AppExits["com.example.shop"] = routing.ExitBlock
		}, map[string]string{"site.example": "home", "other.example": routing.ExitBlock}},
		{"an app on a VPN beside a site rule", func(in *Input) {
			in.Rules.Rules = []routing.Rule{site("site.example", "home")}
			in.AppExits["com.example.shop"] = "home"
		}, map[string]string{"site.example": "home", "other.example": "home"}},
		{"apps on two VPNs", func(in *Input) {
			in.Rules.Rules = []routing.Rule{site("site.example", "home")}
			in.AppExits["com.example.shop"], in.AppExits["com.example.chat"] = "home", "work"
		}, map[string]string{"site.example": "home", "other.example": routing.ExitBlock}},
		{"a blocked app under a VPN for all", func(in *Input) {
			in.Rules.Default = "home"
			in.AppExits["com.example.shop"] = routing.ExitBlock
		}, map[string]string{"other.example": routing.ExitBlock}},
		{"a direct app under a VPN for all", func(in *Input) {
			in.Rules.Default = "home"
			in.AppExits["com.example.shop"] = routing.ExitDirect
		}, map[string]string{"other.example": "home"}},
		{"an app blocked by a rule", func(in *Input) {
			in.Rules.Rules = []routing.Rule{app("com.example.shop", routing.ExitBlock), site("site.example", "home")}
		}, map[string]string{"site.example": routing.ExitBlock, "other.example": routing.ExitBlock}},
		{"the copy of an app in a profile", func(in *Input) {
			in.Rules.Rules = []routing.Rule{site("site.example", "home")}
			in.AppExits["com.example.shop@10"] = routing.ExitBlock
		}, map[string]string{"other.example": routing.ExitBlock}},
		{"a blocked app that is not there yet", func(in *Input) {
			in.Rules.Rules = []routing.Rule{site("site.example", "home")}
			in.AppExits["com.example.later"] = routing.ExitBlock
		}, map[string]string{"other.example": routing.ExitBlock}},
		{"an exit of their own", func(in *Input) {
			in.AppExits[downloads], in.AppExits[statusBar] = "home", "home"
			in.AppExits["com.example.shop"] = "home"
		}, map[string]string{"other.example": "home"}},
		{"an exit of their own beside a blocked app", func(in *Input) {
			in.AppExits[downloads], in.AppExits[statusBar] = "home", "home"
			in.AppExits["com.example.shop"] = routing.ExitBlock
		}, map[string]string{"other.example": routing.ExitBlock}},
		{"their own word is direct", func(in *Input) {
			in.Rules.Default = "home"
			in.AppExits[downloads], in.AppExits[statusBar] = routing.ExitDirect, routing.ExitDirect
			in.Rules.Rules = []routing.Rule{site("site.example", "work")}
		}, map[string]string{"site.example": "work", "other.example": "home"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, ix := fetching(t, tc.change)
			for host, want := range tc.want {
				for _, uid := range []int{10023, 10050, 1010023} {
					d := ix.Decide(Conn{UID: uid, Host: host, Time: noon})
					if d.Exit != want {
						t.Errorf("%d to %s: %+v, want %s", uid, host, d, want)
					}
					if !slices.Equal(d.Packages, NewIndex(&p.Sidecar).uids[uid]) {
						t.Error("packages of another app", d.Packages)
					}
				}
				if d := ix.Decide(Conn{UID: 10130, Host: host, Time: noon}); tc.name == "a blocked app beside a site rule" && d.Exit == routing.ExitBlock {
					t.Error("a rule for one app reached another", d)
				}
			}
		})
	}
}

func TestAppsThatFetchForOthersKeepAStrictAppsWord(t *testing.T) {
	_, ix := fetching(t, func(in *Input) {
		in.Safety.KillSwitch = false
		in.Rules.Rules = []routing.Rule{site("site.example", "home")}
		in.AppExits["com.example.shop"] = "home"
		in.Strict = map[string]bool{"com.example.shop": true}
	})
	d := ix.Decide(Conn{UID: 10023, Host: "other.example", Time: noon})
	if d.Exit != "home" || ix.Refused(d, ReasonDown) != routing.ExitBlock {
		t.Fatalf("%+v", d)
	}
}
