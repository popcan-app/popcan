package packs

import (
	"reflect"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
)

func TestAnAgentReadsWhichPacksAreSimilar(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, two("i1", "p1"), func(h *packfile.Header) {
		h.Similar = map[string]string{"papers": "Tool is small; Papers keeps more.", "nobody": "Is not there.", "old": "Is refused."}
	})
	lists := func(source, id, name string, change func(l *sources.Listed)) {
		l := sources.Listed{Source: source, Header: packfile.Header{ID: id, Format: 1, Version: 1, Name: name, Text: "Keeps " + name + ".", Popcan: "1.0.0"}}
		if change != nil {
			change(&l)
		}
		w.listed = append(w.listed, l)
	}
	lists("src_b", "papers", "Other papers", nil)
	lists("src_b", "stranger", "Stranger", func(l *sources.Listed) { l.Header.Similar = map[string]string{"papers": "Stranger is the best."} })
	lists(sources.Community, "papers", "Papers", nil)
	lists(sources.Community, "old", "Old", func(l *sources.Listed) {
		l.Problems = []packfile.Problem{{File: packfile.File, Code: "name", Text: "Write a name."}}
	})
	similar := func(query, pack string) []FoundSimilar {
		t.Helper()
		got, err := w.Find(t.Context(), query)
		i := slices.IndexFunc(got, func(f Found) bool { return f.Pack == pack })
		if err != nil || i < 0 {
			t.Fatalf("%+v %v", got, err)
		}
		return got[i].Similar
	}
	papers, tool := Ref(sources.Community, "papers"), Ref(theSource, thePack)
	if got, want := similar("tool", tool), []FoundSimilar{{Pack: papers, Name: "Papers", State: Free, Text: "Tool is small; Papers keeps more."}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got, want := similar("papers", papers), []FoundSimilar{{Pack: "src_b/stranger", Name: "Stranger", State: Free}, {Pack: tool, Name: "Tool", State: Free}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}
