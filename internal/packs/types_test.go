package packs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/takes"
)

func TestOnePrefixKeepsTheSchemasOfPacksApart(t *testing.T) {
	t.Parallel()
	s := api.New(nil)
	for _, of := range []reflect.Type{reflect.TypeFor[View](), reflect.TypeFor[packfile.Header](), reflect.TypeFor[sources.Source](), reflect.TypeFor[takes.Find]()} {
		s.PrefixSchemas(of.PkgPath(), "Pack")
	}
	s.PrefixSchemas(reflect.TypeFor[spec.Wish]().PkgPath(), "ServerApp")
	all := s.API.OpenAPI().Components.Schemas
	for _, of := range []reflect.Type{
		reflect.TypeFor[[]Row](), reflect.TypeFor[View](), reflect.TypeFor[Yes](), reflect.TypeFor[Share](), reflect.TypeFor[ShareEdit](),
		reflect.TypeFor[[]sources.Source](), reflect.TypeFor[sources.Add](), reflect.TypeFor[sources.Fork](),
	} {
		all.Schema(of, true, "")
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "api", "openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	names := all.Map()
	for _, want := range []string{"PackView", "PackHeader", "PackSource", "PackFind", "SkillSetting"} {
		if names[want] == nil {
			t.Errorf("no schema %s", want)
		}
	}
	for name := range names {
		known := []string{"ServerAppWish", "SkillSetting", "PackOrigin"}
		if _, taken := doc.Components.Schemas[name]; taken && !slices.Contains(known, name) {
			t.Errorf("%s is another schema already", name)
		}
	}
}
