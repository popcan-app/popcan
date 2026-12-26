package netplan

import (
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/routing"
)

func TestThePhonesOwnAppIsPlannedDirect(t *testing.T) {
	in := input()
	in.Capture = true
	in.Rules.Default = "wg-home"
	in.UIDs = append(in.UIDs, UID{UID: 10999, Packages: []string{deviceapi.SystemApp}}, UID{UID: 1010999, Packages: []string{deviceapi.SystemApp}})
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	own := 0
	for _, a := range p.Apps {
		switch {
		case a.Package == deviceapi.SystemApp:
			own++
			if *a.Route != routing.ExitDirect || *a.Mitm {
				t.Fatalf("%+v", a)
			}
		case *a.Route != RouteID:
			t.Fatalf("%+v", a)
		}
	}
	if own != 2 || p.Default != RouteID {
		t.Fatal(own, p.Default)
	}
}
