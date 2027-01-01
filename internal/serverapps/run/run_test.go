package run

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestASlotHasWhatItsPlanNames(t *testing.T) {
	t.Parallel()
	good := func() Slot {
		return Slot{
			Placement: 1, Secrets: map[string]string{"stash:demo/KEY": "value"},
			Plan: spec.Plan{
				App: "demo", Secrets: []spec.Secret{{Name: "KEY", Ref: "stash:demo/KEY"}},
				Services: []spec.Service{{Name: "web", Image: spec.Image{Source: "docker.io/example/web", Digest: "sha256:00"}}},
			},
		}
	}
	if err := good().Check(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Slot){
		"no app":           func(s *Slot) { s.Plan.App = "" },
		"no placement":     func(s *Slot) { s.Placement = 0 },
		"no service":       func(s *Slot) { s.Plan.Services = nil },
		"no digest":        func(s *Slot) { s.Plan.Services[0].Image.Digest = "" },
		"no secret":        func(s *Slot) { s.Secrets = nil },
		"empty secret":     func(s *Slot) { s.Secrets["stash:demo/KEY"] = "" },
		"another secret":   func(s *Slot) { s.Secrets = map[string]string{"stash:other/KEY": "value"} },
		"one too many":     func(s *Slot) { s.Secrets["stash:other/KEY"] = "value" },
		"a path as a disk": func(s *Slot) { s.Seat = "../etc" },
		"named elsewhere":  func(s *Slot) { s.Plan.Secrets[0].Ref = "stash:other/KEY" },
	} {
		s := good()
		change(&s)
		if err := s.Check(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestASlotFillsInTheAddress(t *testing.T) {
	t.Parallel()
	s := Slot{Secrets: map[string]string{"stash:demo/KEY": "value"}, Address: "http://192.0.2.1:8101"}
	text := spec.Text{{Address: spec.AddressWhole}, {Text: "/ "}, {Address: spec.AddressHost}, {Text: " "}, {Secret: "stash:demo/KEY"}}
	if got := s.Fill(text); got != "http://192.0.2.1:8101/ 192.0.2.1 value" {
		t.Error(got)
	}
	plain := spec.Service{Name: "web", Image: spec.Image{Source: "docker.io/example/web", Digest: "sha256:00"}}
	asks := plain
	asks.Env = []spec.Var{{Name: "URL", Value: text[:1]}}
	for _, c := range []struct {
		address string
		service spec.Service
		ok      bool
	}{
		{"", plain, true},
		{"", asks, false},
		{"https://notes.apps.example.org", asks, true},
		{"http://[2001:db8::1]:8101", asks, true},
		{"http://192.0.2.1:8101/", plain, false},
		{"notes.example.org", plain, false},
		{"ftp://notes.example.org", plain, false},
		{"http://me@notes.example.org", plain, false},
	} {
		s := Slot{Placement: 1, Address: c.address, Plan: spec.Plan{App: "demo", Services: []spec.Service{c.service}}}
		if err := s.Check(); (err == nil) != c.ok {
			t.Errorf("%q: %v", c.address, err)
		}
	}
}
