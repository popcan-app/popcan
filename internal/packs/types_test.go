package packs

import (
	"testing"

	"github.com/popcan-app/popcan/internal/api"
)

func TestTheSchemasOfPacksHaveNamesOfTheirOwn(t *testing.T) {
	t.Parallel()
	s := api.New(nil)
	Register(s, (&Service{}), nil, nil)
	names := s.API.OpenAPI().Components.Schemas.Map()
	for _, want := range []string{"PackView", "PackRow", "PackYes", "PackHeader", "PackSource", "PackFind", "PackShare", "PackFork", "SkillSetting"} {
		if names[want] == nil {
			t.Errorf("no schema %s", want)
		}
	}
	for _, other := range []string{"View", "Row", "Source", "Step", "ServerApp", "Setup", "Change", "Fork"} {
		if names[other] != nil {
			t.Errorf("%s has no prefix", other)
		}
	}
}
