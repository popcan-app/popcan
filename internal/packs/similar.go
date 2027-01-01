package packs

import (
	"cmp"
	"slices"

	"github.com/popcan-app/popcan/internal/packs/packfile"
)

// FoundSimilar is a pack that does the same job as the one found.
type FoundSimilar struct {
	Pack  string `json:"pack"`
	Name  string `json:"name"`
	State State  `json:"state"`
	// Text says how the pack found differs from this one, in the words of its authors.
	Text string `json:"text,omitempty"`
}

// alternatives knows each name once, as Apps does: what is here, then Community, then the other sources.
func alternatives(rows []Row) func(Row) []FoundSimilar {
	here := map[string]bool{}
	for _, r := range rows {
		here[r.Header.ID] = here[r.Header.ID] || r.State != Free
	}
	rows = slices.DeleteFunc(slices.Clone(rows), func(r Row) bool { return r.State == Free && (r.Fits != "" || here[r.Header.ID]) })
	slices.SortStableFunc(rows, func(a, b Row) int { return cmp.Compare(foreign(a.Source), foreign(b.Source)) })
	by, all := map[string]Row{}, []packfile.Header{}
	for _, r := range rows {
		if _, ok := by[r.Header.ID]; !ok {
			by[r.Header.ID], all = r, append(all, r.Header)
		}
	}
	return func(r Row) []FoundSimilar {
		var out []FoundSimilar
		for _, x := range packfile.Alternatives(r.Header, all) {
			o := by[x.ID]
			out = append(out, FoundSimilar{Pack: Ref(o.Source, x.ID), Name: o.Header.Name, State: o.State, Text: x.Text})
		}
		return out
	}
}
