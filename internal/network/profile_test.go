package network

import (
	"testing"

	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestARemovedProfileLeavesNothingToPlan(t *testing.T) {
	s, _ := newService(t)
	ctx := t.Context()
	for _, app := range []string{"com.example.tv", "com.example.tv@10", "com.example.tv@110"} {
		if err := s.SetAppExit(ctx, app, routing.ExitBlock); err != nil {
			t.Fatal(err)
		}
		if err := s.SetPolicy(ctx, traffic.AppPolicy{Package: app, Mode: traffic.Always, Consent: true}); err != nil {
			t.Fatal(err)
		}
		s.Pins.Closed(app, "api.example.com")
		s.Pins.Closed(app, "api.example.com")
	}
	if err := s.ForgetProfile(ctx, 10); err != nil {
		t.Fatal(err)
	}
	exits, err := s.AppExits(ctx)
	if err != nil {
		t.Fatal(err)
	}
	left := map[string]int{}
	for app := range exits {
		left[app]++
	}
	for _, p := range s.Pol.List() {
		left[p.Package]++
	}
	for _, p := range s.Pins.List() {
		left[p.Package]++
	}
	if left["com.example.tv"] != 3 || left["com.example.tv@110"] != 3 || left["com.example.tv@10"] != 0 {
		t.Fatal(left)
	}
}
