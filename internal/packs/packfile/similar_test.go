package packfile

import (
	"reflect"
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
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		all = append(all, Header{ID: id, Similar: says("one")})
	}
	if got := Alternatives(one, all); len(got) != maxAlternatives || got[0].ID != "two" {
		t.Errorf("%+v", got)
	}
}
