package skills_test

import (
	"encoding/json"
	"testing"

	"github.com/popcan-app/popcan/internal/skills"
)

func FuzzParseFixture(f *testing.F) {
	for _, s := range []string{
		`{}`, `null`, `{"config":{"a":1}}`, `{"sql":["insert into t values (1)"]}`,
		`{"sources":{"forecast":{"data":{"temp":3}}}}`, `{"clock":{"now":1,"hour":3}}`,
		`{"params":{"all":{"order":"old"}}}`, `{"config":[1]}`, `{"sql":"x"}`, `{"params":{"a":{"b":1}}}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		fx, err := skills.ParseFixture(json.RawMessage(raw))
		if err != nil {
			return
		}
		if len(raw) > skills.MaxFixtureBytes {
			t.Fatalf("%d bytes were taken", len(raw))
		}
		if len(fx.SQL) > 50 || len(fx.Params) > 4 {
			t.Fatalf("%d statements, %d pages", len(fx.SQL), len(fx.Params))
		}
		for _, p := range fx.Params {
			if len(p) > 8 {
				t.Fatalf("%d params", len(p))
			}
			for k, v := range p {
				if k == "" || len(k) > 64 || len(v) > 64 {
					t.Fatalf("%q=%q", k, v)
				}
			}
		}
		if len(fx.Config) > 0 && string(fx.Config) != "null" {
			var c map[string]json.RawMessage
			if json.Unmarshal(fx.Config, &c) != nil {
				t.Fatalf("config %s", fx.Config)
			}
		}
	})
}
