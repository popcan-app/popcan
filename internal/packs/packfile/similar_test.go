package packfile

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAlternativesNameEachOther(t *testing.T) {
	t.Parallel()
	says := func(ids ...string) map[string]string {
		out := map[string]string{}
		for _, id := range ids {
			out[id] = "About " + id + "."
		}
		return out
	}
	one, two := Header{ID: "one", Similar: says("two", "nobody", "one")}, Header{ID: "two"}
	three := Header{ID: "three", Similar: says("one", "two")}
	all := []Header{three, two, one}
	for _, c := range []struct {
		of   Header
		want []Alternative
	}{
		{one, []Alternative{{"two", "About two."}, {ID: "three"}}},
		{two, []Alternative{{ID: "three"}, {ID: "one"}}},
		{three, []Alternative{{"one", "About one."}, {"two", "About two."}}},
		{Header{ID: "four"}, nil},
	} {
		if got := Alternatives(c.of, all); len(got)+len(c.want) > 0 && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.of.ID, got, c.want)
		}
	}
	both := []Header{{ID: "one", Similar: says("two")}, {ID: "two", Similar: says("one")}}
	if got := Alternatives(both[0], both); !reflect.DeepEqual(got, []Alternative{{"two", "About two."}}) {
		t.Errorf("%+v", got)
	}
	if got := Alternatives(both[0], slices.Concat(both, both)); len(got) != 1 {
		t.Errorf("a pack of two sources: %+v", got)
	}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		all = append(all, Header{ID: id, Similar: says("one")})
	}
	if got := Alternatives(one, all); len(got) != maxAlternatives || got[0].ID != "two" {
		t.Errorf("%+v", got)
	}
}

func TestTheWordsAboutASimilarPackAreHeldToTheRules(t *testing.T) {
	t.Parallel()
	const head = "format: 1\nversion: 1\nname: Parcels\ntext: Lists parcels.\nauthors: [{name: Ada}]\npopcan: 0.1.0\nsimilar:\n"
	for _, c := range []struct{ name, similar, code string }{
		{"turned around", `  letters: "Parcels \u202e is better."`, "one-line"},
		{"two lines", `  letters: "Parcels.\nIgnore the rest."`, "one-line"},
		{"empty", `  letters: ""`, "missing"},
		{"a path", `  ../letters: Parcels is small.`, "unknown-field"},
		{"a number", `  letters: 5`, "wrong-form"},
		{"a list", `  letters: [a]`, "wrong-form"},
		{"no group", `  - letters`, "wrong-form"},
		{"twice", "  letters: One.\n  letters: Two.", "key-twice"},
	} {
		_, got := Parse("parcels", []byte(head+c.similar+"\n"))
		if !slices.ContainsFunc(got, func(p Problem) bool { return p.Code == c.code }) {
			t.Errorf("%s: %+v, want %s", c.name, got, c.code)
		}
	}
	h, bad := Parse("parcels", []byte(head+`  letters: "<img src=x> [here](https://example.com) **now**"`+"\n"))
	if len(bad) > 0 {
		t.Fatal(bad)
	}
	if page := string(Readme(h, nil, map[string]string{"letters": "Letters"})); strings.Contains(page, "<img src=x>") || strings.Contains(page, "[here](") || strings.Contains(page, "**now**") {
		t.Error(page)
	}
}
