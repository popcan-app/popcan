package scripthost

import "testing"

func TestWhatStandsBesideAlternativesIsCompared(t *testing.T) {
	t.Parallel()
	const was = `{"type":"object","properties":{"q":{"type":"string"},"n":{"type":"string"}},"required":["q"],"additionalProperties":false}`
	for next, same := range map[string]bool{
		was: true,
		`{"anyOf":[` + was + `,{"type":"null"}]}`: true,
		`{"type":"object","properties":{"q":{"type":"string"},"n":{"type":"string"}},"required":["q","n"],"anyOf":[` + was + `]}`: false,
	} {
		a, err := ParseSchema([]byte(was))
		if err != nil {
			t.Fatal(err)
		}
		b, err := ParseSchema([]byte(next))
		if err != nil {
			t.Fatal(err)
		}
		if out := a.Narrowed(b, ""); (len(out) == 0) != same {
			t.Errorf("%s: %v", next, out)
		}
	}
}
