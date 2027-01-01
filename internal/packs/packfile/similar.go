package packfile

import (
	"maps"
	"slices"
)

// maxAlternatives counts those of both sides, so that nobody fills the page of an app by naming it.
const maxAlternatives = 6

// Alternative is a pack that does the same job as another. Text is what that other one wrote, empty when it wrote nothing.
type Alternative struct{ ID, Text string }

// Alternatives are the packs h names, then those of all that name h, in their order. What all does not have is left out.
func Alternatives(h Header, all []Header) []Alternative {
	var out []Alternative
	for _, id := range slices.Sorted(maps.Keys(h.Similar)) {
		if id != h.ID && slices.ContainsFunc(all, func(o Header) bool { return o.ID == id }) {
			out = append(out, Alternative{id, h.Similar[id]})
		}
	}
	for _, o := range all {
		_, named := o.Similar[h.ID]
		if named && o.ID != h.ID && !slices.ContainsFunc(out, func(a Alternative) bool { return a.ID == o.ID }) {
			out = append(out, Alternative{ID: o.ID})
		}
	}
	return out[:min(len(out), maxAlternatives)]
}
