package netplan

import (
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestCopiesAreNamedWithTheirUser(t *testing.T) {
	in := input()
	in.Features.PendingChoices = true
	in.Rules.Rules = in.Rules.Rules[:1]
	in.UIDs = append(in.UIDs, UID{UID: 1010130, Packages: []string{"com.example.chat"}}, UID{UID: 1110110, Packages: []string{"com.example.shop"}})
	in.AppExits["com.example.shop@10"] = routing.ExitDirect
	in.AppExits["com.example.tv@11"] = "wg-home"
	in.Policies = append(in.Policies, traffic.AppPolicy{Package: "com.example.chat@10", Mode: traffic.Task, Consent: true})
	in.Windows = append(in.Windows, traffic.Window{Package: "com.example.chat@10", Until: noon.Add(time.Minute)})
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range p.Apps {
		if a.User != a.UID/100000 {
			t.Fatalf("%+v", a)
		}
	}
	got := []string{}
	for _, a := range p.Pending {
		got = append(got, a.Target())
	}
	if !slices.Equal(got, []string{"com.example.bank@10", "com.example.bank@11", "com.example.tv@11"}) || p.Default != routing.ExitDirect {
		t.Fatal(got, p.Default)
	}
	windows := map[string]int64{}
	for _, w := range p.MitmWindows {
		windows[deviceapi.FormatAppTarget(w.Packages[0], w.User)] = w.DurationMs
	}
	if len(windows) != 3 || windows["com.example.shop"] != 300000 || windows["com.example.shop@11"] != 300000 || windows["com.example.chat@10"] != 60000 {
		t.Fatal(windows)
	}
}
