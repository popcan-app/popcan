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
		"no app":          func(s *Slot) { s.Plan.App = "" },
		"no placement":    func(s *Slot) { s.Placement = 0 },
		"no service":      func(s *Slot) { s.Plan.Services = nil },
		"no digest":       func(s *Slot) { s.Plan.Services[0].Image.Digest = "" },
		"no secret":       func(s *Slot) { s.Secrets = nil },
		"empty secret":    func(s *Slot) { s.Secrets["stash:demo/KEY"] = "" },
		"another secret":  func(s *Slot) { s.Secrets = map[string]string{"stash:other/KEY": "value"} },
		"one too many":    func(s *Slot) { s.Secrets["stash:other/KEY"] = "value" },
		"named elsewhere": func(s *Slot) { s.Plan.Secrets[0].Ref = "stash:other/KEY" },
	} {
		s := good()
		change(&s)
		if err := s.Check(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
