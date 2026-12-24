package netplan

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/traffic"
)

func TestOddPinsNeverSpoilThePlan(t *testing.T) {
	t.Parallel()
	const pkg = "com.example.shop"
	in := input()
	in.Pins = []traffic.Pin{
		{Package: pkg, Host: ""},
		{Package: pkg, Host: "a/b"},
		{Package: pkg, Host: "\x00"},
		{Package: "", Host: "pay.example"},
		{Package: "../bad", Host: "pay.example"},
		{Package: pkg, Host: "Pay.Example."},
		{Package: pkg, Host: "pay.example"},
		{Package: pkg, Host: "2001:DB8::7"},
		{Package: pkg, Host: "192.0.2.7"},
	}
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []Pin{{Package: pkg, Host: "192.0.2.7"}, {Package: pkg, Host: "2001:db8::7"}, {Package: pkg, Host: "pay.example"}}
	if !slices.Equal(p.Sidecar.Mitm.Pins, want) {
		t.Fatalf("%+v", p.Sidecar.Mitm.Pins)
	}
	b, err := Encode(p.Sidecar)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(b); err != nil {
		t.Fatal(err)
	}
}

func TestTooManyPinsKeepTheNewest(t *testing.T) {
	t.Parallel()
	in := input()
	in.Pins = nil
	for i := range MaxPins + 5 {
		in.Pins = append(in.Pins, traffic.Pin{Package: "com.example.shop", Host: fmt.Sprintf("h%d.example", i), Since: noon.Add(time.Duration(i) * time.Second)})
	}
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	has := func(h string) bool {
		return slices.ContainsFunc(p.Sidecar.Mitm.Pins, func(x Pin) bool { return x.Host == h })
	}
	if len(p.Sidecar.Mitm.Pins) != MaxPins || has("h4.example") || !has("h5.example") {
		t.Fatal(len(p.Sidecar.Mitm.Pins), has("h4.example"), has("h5.example"))
	}
}

func TestOddWindowsNeverSpoilThePlan(t *testing.T) {
	t.Parallel()
	in := input()
	in.Capture = true
	in.Policies = append(in.Policies, traffic.AppPolicy{Package: "not an app", Mode: traffic.Always, Consent: true})
	in.Windows = []traffic.Window{{Package: "not an app", Until: noon.Add(time.Minute)}}
	for i := range MaxWindows + 3 {
		in.Windows = append(in.Windows, traffic.Window{Package: fmt.Sprintf("com.example.w%d", i), Until: noon.Add(time.Duration(i+1) * time.Second)})
	}
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	w := p.Sidecar.Mitm.Windows
	if len(w) != MaxWindows || slices.ContainsFunc(w, func(x Window) bool { return x.Package == "not an app" || x.Package == "com.example.w2" }) {
		t.Fatalf("%d %+v", len(w), w)
	}
}

func TestWindowsThatChangeNothingTakeNoPlace(t *testing.T) {
	t.Parallel()
	const pkg = "com.example.own"
	in := input()
	in.Capture = false
	in.Policies = []traffic.AppPolicy{{Package: pkg, Mode: traffic.Task, Consent: true}}
	in.Windows = []traffic.Window{{Package: pkg, Until: noon.Add(time.Minute)}}
	for i := range MaxWindows {
		in.Windows = append(in.Windows, traffic.Window{Package: fmt.Sprintf("com.example.w%d", i), Until: noon.Add(time.Hour)})
	}
	p, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if w := p.Sidecar.Mitm.Windows; len(w) != 1 || w[0].Package != pkg {
		t.Fatalf("%+v", w)
	}
}
