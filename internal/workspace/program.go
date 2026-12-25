package workspace

import (
	"slices"
	"strings"
)

// MaxPrograms is how many programs of one kind the workspace holds.
const MaxPrograms = 100

// ProgramKind is what a file is that Popcan checks and builds by itself and that is no skill.
type ProgramKind string

// PublicPage is a page for visitors, one React file with server functions.
const PublicPage ProgramKind = "page"

var programFolders = map[string]struct {
	kind  ProgramKind
	entry string
}{
	Public: {PublicPage, "index.tsx"},
}

// Program is one such file, public/<name>/index.tsx. It is no Module: nothing lists, approves or calls it as a skill.
type Program struct {
	Kind ProgramKind
	Name string
	Path string
}

// ProgramAt is the program whose file is at p.
func ProgramAt(p string) (Program, bool) {
	segs := strings.Split(p, "/")
	if len(segs) != 3 || !ValidSlug(segs[1]) {
		return Program{}, false
	}
	f, ok := programFolders[segs[0]]
	if !ok || segs[2] != f.entry {
		return Program{}, false
	}
	return Program{Kind: f.kind, Name: segs[1], Path: p}, true
}

// Programs lists the programs of t by their paths.
func (t Tree) Programs() []Program {
	var out []Program
	for p := range t {
		if pr, ok := ProgramAt(p); ok {
			out = append(out, pr)
		}
	}
	slices.SortFunc(out, func(a, b Program) int { return strings.Compare(a.Path, b.Path) })
	return out
}
