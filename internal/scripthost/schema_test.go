package scripthost_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestValidate(t *testing.T) {
	obj := `{"type":"object","properties":{"a":{"type":"number","minimum":0},"b":{"type":"string","maxLength":3},"c":{"anyOf":[{"type":"string"},{"type":"null"}]},"d":{"enum":["x","y"]},"e":{"type":"array","items":{"type":"integer"},"maxItems":2}},"required":["a"],"additionalProperties":false}`
	cases := []struct {
		name, schema, value string
		ok                  bool
	}{
		{"empty schema", "", `{"x":1}`, true},
		{"ok", obj, `{"a":1,"b":"abc","c":null,"d":"x","e":[1,2]}`, true},
		{"integer is number", obj, `{"a":3}`, true},
		{"missing", obj, `{}`, false},
		{"extra", obj, `{"a":1,"z":1}`, false},
		{"min", obj, `{"a":-1}`, false},
		{"long", obj, `{"a":1,"b":"abcd"}`, false},
		{"anyOf", obj, `{"a":1,"c":3}`, false},
		{"enum", obj, `{"a":1,"d":"z"}`, false},
		{"items", obj, `{"a":1,"e":[1.5]}`, false},
		{"maxItems", obj, `{"a":1,"e":[1,2,3]}`, false},
		{"type", obj, `[]`, false},
		{"not json", obj, `{`, false},
		{"const", `{"const":"k"}`, `"k"`, true},
		{"const bad", `{"const":"k"}`, `"j"`, false},
		{"record", `{"type":"object","additionalProperties":{"type":"string"}}`, `{"a":"b","c":1}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := scripthost.Validate([]byte(c.schema), []byte(c.value), 1<<20)
			if c.ok != (err == nil) {
				t.Fatalf("err %v", err)
			}
		})
	}
}

func TestValidateLimits(t *testing.T) {
	deep := strings.Repeat("[", 200) + strings.Repeat("]", 200)
	if err := scripthost.Validate(nil, []byte(deep), 0); !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatalf("deep: %v", err)
	}
	if err := scripthost.Validate(nil, []byte(`"`+strings.Repeat("a", 100)+`"`), 10); !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatalf("big: %v", err)
	}
	if err := scripthost.Validate([]byte(`{"type":"object","additionalProperties":false}`), []byte(`{"secret-key":1}`), 0); err == nil || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("error leaks input: %v", err)
	}
}

func TestValidateArgsNamesProperty(t *testing.T) {
	schema := []byte(`{"type":"object","properties":{"card":{"type":"string"},"offers":{"type":"array"}},"additionalProperties":false}`)
	err := scripthost.ValidateArgs(schema, []byte(`{"card":"c","work":"wk_1"}`), 0)
	if err == nil || !strings.Contains(err.Error(), `$ has "work", which is not allowed; allowed: card, offers`) {
		t.Fatalf("got %v", err)
	}
	err = scripthost.ValidateArgs([]byte(`{"type":"object","additionalProperties":false}`), []byte(`{"`+strings.Repeat("é", 100)+`":1}`), 0)
	if err == nil || !strings.Contains(err.Error(), "takes no properties") || len(err.Error()) > 200 {
		t.Fatalf("got %v", err)
	}
}

func TestValidateTypeErrorSaysExpectedAndGot(t *testing.T) {
	offer := `{"type":"object","description":"An offer","properties":{"key":{"type":"string"},"title":{"type":"string"},"note":{"type":"string"}},"required":["key","title"]}`
	schema := []byte(`{"type":"object","properties":{"offers":{"type":"array","items":` + offer + `},"tags":{"type":"array","items":{"type":"string"}},"n":{"type":["integer","null"]},"o":{"type":"object","properties":{"a":{"type":"string"}}},"img":{"type":"object","description":"URL of the image","properties":{"src":{"type":"string"}}}}}`)
	for _, c := range []struct{ value, want string }{
		{`{"offers":[null]}`, "$.offers[0] must be an object (an offer: {key, title, ...}); got null"},
		{`{"offers":{}}`, "$.offers must be an array of objects; got an object"},
		{`{"tags":"a"}`, "$.tags must be an array of strings; got a string"},
		{`{"tags":[1]}`, "$.tags[0] must be a string; got an integer"},
		{`{"n":"1"}`, "$.n must be an integer or null; got a string"},
		{`{"o":[]}`, "$.o must be an object {a}; got an array"},
		{`{"img":1}`, "$.img must be an object (URL of the image: {src}); got an integer"},
	} {
		err := scripthost.ValidateArgs(schema, []byte(c.value), 0)
		if err == nil || !strings.HasSuffix(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.value, err, c.want)
		}
	}
}

func FuzzValidate(f *testing.F) {
	f.Add(`{"type":"object","properties":{"a":{"type":"number"}},"required":["a"]}`, `{"a":1}`)
	f.Add(`{"anyOf":[{"type":"string"}]}`, `"x"`)
	f.Add(`{"additionalProperties":{"items":{"enum":[1]}}}`, `{"a":[1,2]}`)
	f.Fuzz(func(t *testing.T, schema, value string) {
		_ = scripthost.Validate([]byte(schema), []byte(value), 1<<16)
	})
}
