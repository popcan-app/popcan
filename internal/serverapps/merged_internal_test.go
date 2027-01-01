package serverapps

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestADocumentIsOverlaid(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ doc, with, want string }{
		{`{"a":"b"}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"b"}`, `{"b":"c"}`, `{"a":"b","b":"c"}`},
		{`{"a":"b","b":"c"}`, `{"a":null}`, `{"b":"c"}`},
		{`{"a":["b"]}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"c"}`, `{"a":["b"]}`, `{"a":["b"]}`},
		{`{"a":{"b":"c"}}`, `{"a":{"b":"d","c":null}}`, `{"a":{"b":"d"}}`},
		{`{"e":null}`, `{"a":1}`, `{"a":1,"e":null}`},
		{`{}`, `{"a":{"bb":{"ccc":null}}}`, `{"a":{"bb":{}}}`},
		{`{"a":1e400,"b":1.10}`, `{}`, `{"a":1e400,"b":1.10}`},
	} {
		if got, err := merged(x.doc, x.with); err != nil || strings.TrimSpace(got) != x.want {
			t.Errorf("%s with %s: %s %v", x.doc, x.with, got, err)
		}
	}
	for _, doc := range []string{"", "null", "[]", `{"a":1}{"b":2}`, `{"a":1`, "<html>"} {
		if got, err := merged(doc, "{}"); err == nil {
			t.Errorf("%q: %s", doc, got)
		}
	}
}

func FuzzMerged(f *testing.F) {
	f.Add(`{"a":{"b":1},"c":[1,{"d":null}]}`, `{"a":{"b":null,"e":"x"}}`)
	f.Add(`{"a":1e999}`, `{"a":{"b":{}}}`)
	f.Fuzz(func(t *testing.T, doc, with string) {
		got, err := merged(doc, with)
		if err != nil {
			return
		}
		again, err := merged(got, with)
		if !json.Valid([]byte(got)) || err != nil || again != got {
			t.Errorf("%s with %s: %s, then %s %v", doc, with, got, again, err)
		}
	})
}
